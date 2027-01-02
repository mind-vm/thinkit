package memory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/memory"
	"github.com/mind-vm/thinkit/memory/memorymem"
)

const tenant = "acme"

var (
	ctx = context.Background()
	ada = memory.Author{ID: "ada", Agent: "claude-1"}
	bob = memory.Author{ID: "bob"}
)

type clock struct{ t time.Time }

func (c *clock) pass(d time.Duration) { c.t = c.t.Add(d) }

const day = 24 * time.Hour

func engine() (*memory.Engine, *clock) {
	c := &clock{time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	return memory.New(memorymem.New(), memory.Options{Now: func() time.Time { return c.t }}), c
}

func add(t *testing.T, e *memory.Engine, d memory.Draft) memory.Note {
	t.Helper()
	d.Anyway = true
	n, err := e.Add(ctx, tenant, ada, d)
	if err != nil {
		t.Fatalf("Add(%q): %v", d.Title, err)
	}
	return n
}

func find(t *testing.T, e *memory.Engine, q memory.Query) []string {
	t.Helper()
	hits, err := e.Find(ctx, tenant, q)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	out := []string{}
	for _, h := range hits {
		out = append(out, h.Note.Title)
	}
	return out
}

func status(t *testing.T, e *memory.Engine, id string) memory.Status {
	t.Helper()
	n, err := e.Get(ctx, tenant, id)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	return n.Status
}

func want(t *testing.T, got []string, titles ...string) {
	t.Helper()
	if !slices.Equal(got, titles) {
		t.Errorf("got %q, want %q", got, titles)
	}
}

func wantErr(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Errorf("err = %v, want %v", err, target)
	}
}

func TestAddNormalisesAndReturnsWhatIsStored(t *testing.T) {
	e, _ := engine()
	n, err := e.Add(ctx, tenant, ada, memory.Draft{
		Scope: "app", Title: "  Tests need\n Postgres 18 ", Body: " uuidv7() is missing in 17 ",
		Topics:   []string{"CI", "ci", " Test Data "},
		Evidence: []memory.Evidence{{Kind: "file", Ref: "Makefile", Revision: "abc"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Tests need Postgres 18" || n.Body != "uuidv7() is missing in 17" || n.Kind != memory.Finding {
		t.Errorf("got %+v", n)
	}
	want(t, n.Topics, "ci", "test-data")
	got, err := e.Get(ctx, tenant, n.ID)
	if err != nil || fmt.Sprint(got) != fmt.Sprint(n) {
		t.Errorf("stored   %+v (%v)\nreturned %+v", got, err, n)
	}
}

func TestAddRefuses(t *testing.T) {
	e, c := engine()
	for name, d := range map[string]memory.Draft{
		"no title":       {Title: " \n"},
		"long title":     {Title: strings.Repeat("ä", memory.MaxTitle+1)},
		"long body":      {Title: "x", Body: strings.Repeat("ä", memory.MaxBody+1)},
		"unknown kind":   {Title: "x", Kind: "rumour"},
		"four topics":    {Title: "x", Topics: []string{"a", "b", "c", "d"}},
		"empty evidence": {Title: "x", Evidence: []memory.Evidence{{Kind: "file"}}},
		"expired":        {Title: "x", ExpiresAt: c.t},
		"zero byte":      {Title: "x", Body: "a\x00b"},
		"broken UTF-8":   {Title: "x", Body: "a\xffb"},
	} {
		if _, err := e.Add(ctx, tenant, ada, d); !errors.Is(err, memory.ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	_, err := e.Add(ctx, "", ada, memory.Draft{Title: "x"})
	wantErr(t, err, memory.ErrInvalid)
	_, err = e.Add(ctx, tenant, memory.Author{Agent: "nobody's"}, memory.Draft{Title: "x"})
	wantErr(t, err, memory.ErrInvalid)
	want(t, find(t, e, memory.Query{Reach: memory.Everywhere()}))

	// The limits count characters, not bytes.
	add(t, e, memory.Draft{Title: strings.Repeat("ä", memory.MaxTitle), Body: strings.Repeat("ä", memory.MaxBody)})
}

func TestSecretsAreRefusedAndNotRepeated(t *testing.T) {
	// Put together here, so that no scanner takes this file for a leak.
	secrets := []string{
		"ghp_" + strings.Repeat("a1", 18),
		"sk-" + "proj-" + strings.Repeat("b2", 15),
		"AKIA" + strings.Repeat("C", 16),
		"-----BEGIN " + "RSA PRIVATE KEY-----",
		"postgres://app:" + "hunter2@db.example.org/app",
		"eyJ" + "hbGciOiJIUzI1" + "." + "eyJ" + "zdWIiOiIxMjM0" + "." + "abcdefghijkl",
	}
	e, _ := engine()
	n := add(t, e, memory.Draft{Title: "Access"})
	for _, s := range secrets {
		_, inBody := e.Add(ctx, tenant, ada, memory.Draft{Title: "x", Body: "use " + s})
		_, inTitle := e.Add(ctx, tenant, ada, memory.Draft{Title: s})
		_, inEvidence := e.Add(ctx, tenant, ada, memory.Draft{Title: "x", Evidence: []memory.Evidence{{Kind: "url", Ref: s}}})
		_, inReason := e.Dispute(ctx, tenant, ada, n.ID, "it is "+s)
		for where, err := range map[string]error{"body": inBody, "title": inTitle, "evidence": inEvidence, "reason": inReason} {
			if !errors.Is(err, memory.ErrInvalid) {
				t.Errorf("%.8s… in the %s: err = %v, want ErrInvalid", s, where, err)
			} else if strings.Contains(err.Error(), s) {
				t.Errorf("the error repeats the secret")
			}
		}
	}
	add(t, e, memory.Draft{Title: "Harmless", Body: "commit 9f86d081884c7d659a2feaa0c55ad015a3bf4f1b, postgres://db.example.org:5432/app, sk-learn, id 019b76c4-7c00-7000-8000-000000000000"})

	own := errors.New("that is one of our tokens")
	e = memory.New(memorymem.New(), memory.Options{Refuse: func(s string) error {
		if strings.Contains(s, "wk_") {
			return own
		}
		return nil
	}})
	_, err := e.Add(ctx, tenant, ada, memory.Draft{Title: "x", Body: "wk_123"})
	wantErr(t, err, own)
	wantErr(t, err, memory.ErrInvalid)
}

func TestSimilarNotesAreShownBeforeAddingAnother(t *testing.T) {
	e, _ := engine()
	old := add(t, e, memory.Draft{Scope: "app", Title: "Integration tests need Postgres 18"})
	add(t, e, memory.Draft{Scope: "app", Title: "Postgres backups run at night"})
	add(t, e, memory.Draft{Scope: "other", Title: "Integration tests need Postgres 18"})

	for _, title := range []string{"integration tests need postgres 18", "The integration test needs Postgres 18", "Postgres 18 is needed for integration tests"} {
		_, err := e.Add(ctx, tenant, bob, memory.Draft{Scope: "app", Title: title})
		var s *memory.SimilarError
		if !errors.As(err, &s) {
			t.Errorf("%q: err = %v, want a SimilarError", title, err)
		} else if len(s.Notes) != 1 || s.Notes[0].ID != old.ID {
			t.Errorf("%q: similar are %v, want only the one in this scope", title, s)
		}
	}
	if _, err := e.Add(ctx, tenant, bob, memory.Draft{Scope: "app", Title: "Integration tests are slow on the runners"}); err != nil {
		t.Errorf("another subject: %v", err)
	}
	if _, err := e.Add(ctx, tenant, bob, memory.Draft{Scope: "app", Title: old.Title, Anyway: true}); err != nil {
		t.Errorf("Anyway: %v", err)
	}
}

func TestSupersede(t *testing.T) {
	e, _ := engine()
	a := add(t, e, memory.Draft{Scope: "app", Title: "Tests need Postgres 17"})
	b := add(t, e, memory.Draft{Scope: "app", Title: "Tests need a database"})
	// Similar to what it replaces, which must not be held against it.
	n, err := e.Add(ctx, tenant, bob, memory.Draft{Scope: "app", Title: "Tests need Postgres 18", Supersedes: []string{a.ID, a.ID, b.ID}})
	if err != nil {
		t.Fatal(err)
	}
	old, _ := e.Get(ctx, tenant, a.ID)
	if old.Status != memory.Superseded || old.SupersededBy != n.ID || old.StatusBy != bob || old.Title == "" {
		t.Errorf("the old note: %+v", old)
	}
	want(t, find(t, e, memory.Query{Reach: memory.In("app")}), "Tests need Postgres 18")
	want(t, find(t, e, memory.Query{Reach: memory.In("app"), Closed: true}), "Tests need Postgres 18", "Tests need a database", "Tests need Postgres 17")

	// A closed note can neither be replaced again nor replace another, so there
	// are no circles.
	wantErr(t, e.Supersede(ctx, tenant, bob, n.ID, a.ID), memory.ErrClosed)
	wantErr(t, e.Supersede(ctx, tenant, bob, a.ID, n.ID), memory.ErrClosed)
	wantErr(t, e.Supersede(ctx, tenant, bob, n.ID, n.ID), memory.ErrInvalid)
	wantErr(t, e.Supersede(ctx, tenant, bob, n.ID), memory.ErrInvalid)
	wantErr(t, e.Supersede(ctx, tenant, bob, n.ID, "unknown"), memory.ErrNotFound)

	c := add(t, e, memory.Draft{Scope: "app", Title: "Third"})
	if err := e.Supersede(ctx, tenant, bob, n.ID, c.ID); err != nil || status(t, e, c.ID) != memory.Superseded {
		t.Errorf("Supersede: %v, %s", err, status(t, e, c.ID))
	}
}

func TestSupersedeIsAllOrNothing(t *testing.T) {
	e, _ := engine()
	a := add(t, e, memory.Draft{Title: "A"})
	_, err := e.Add(ctx, tenant, ada, memory.Draft{Title: "New", Supersedes: []string{a.ID, "unknown"}})
	wantErr(t, err, memory.ErrNotFound)
	if status(t, e, a.ID) != memory.Active {
		t.Error("the old note closed without a successor")
	}
	want(t, find(t, e, memory.Query{}), "A")
}

func TestANarrowNoteCannotReplaceAWiderOne(t *testing.T) {
	e, _ := engine()
	wide := add(t, e, memory.Draft{Title: "Everywhere"})
	app := add(t, e, memory.Draft{Scope: "app", Title: "App"})
	other := add(t, e, memory.Draft{Scope: "other", Title: "Other"})
	wantErr(t, e.Supersede(ctx, tenant, ada, app.ID, wide.ID), memory.ErrInvalid)
	wantErr(t, e.Supersede(ctx, tenant, ada, app.ID, other.ID), memory.ErrInvalid)
	if err := e.Supersede(ctx, tenant, ada, wide.ID, app.ID, other.ID); err != nil {
		t.Errorf("the wider one: %v", err)
	}
}

func TestDisputeConfirmFlagRetire(t *testing.T) {
	e, c := engine()
	n := add(t, e, memory.Draft{Title: "A"})
	_, err := e.Dispute(ctx, tenant, bob, n.ID, "  ")
	wantErr(t, err, memory.ErrInvalid)
	if d, err := e.Dispute(ctx, tenant, bob, n.ID, "not since 2.0"); err != nil || d.Status != memory.Disputed || d.StatusReason != "not since 2.0" || d.StatusBy != bob {
		t.Errorf("Dispute: %+v, %v", d, err)
	}
	if f, err := e.Flag(ctx, tenant, ada, n.ID, "file changed"); err != nil || f.Status != memory.Disputed || f.StatusReason != "not since 2.0" {
		t.Errorf("Flag hid a dispute: %+v, %v", f, err)
	}
	_, err = e.Confirm(ctx, tenant, ada, n.ID, "")
	wantErr(t, err, memory.ErrInvalid)

	c.pass(day)
	for range 2 {
		if _, err := e.Confirm(ctx, tenant, ada, n.ID, "checked with 2.1"); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := e.Get(ctx, tenant, n.ID)
	if got.Status != memory.Active || !got.CheckedAt.Equal(c.t) || len(got.Confirmations) != 1 {
		t.Errorf("after confirming twice: %+v", got)
	}
	if f, _ := e.Flag(ctx, tenant, ada, n.ID, "file changed"); f.Status != memory.Stale {
		t.Errorf("Flag: %s", f.Status)
	}
	if _, err := e.Confirm(ctx, tenant, bob, n.ID, ""); err != nil {
		t.Errorf("a stale note needs no reason: %v", err)
	}
	if _, err := e.Retire(ctx, tenant, bob, n.ID, "module removed"); err != nil {
		t.Fatal(err)
	}
	_, err = e.Confirm(ctx, tenant, ada, n.ID, "but")
	wantErr(t, err, memory.ErrClosed)
	want(t, find(t, e, memory.Query{}))
}

func TestTimeMakesNotesStaleAndExpired(t *testing.T) {
	e, c := engine()
	n := add(t, e, memory.Draft{Title: "Lasting"})
	i := add(t, e, memory.Draft{Title: "Migration is running", Kind: memory.Interim})
	c.pass(30*day - time.Second)
	if s := status(t, e, i.ID); s != memory.Active {
		t.Errorf("before its time: %s", s)
	}
	c.pass(time.Second)
	if s := status(t, e, i.ID); s != memory.Retired {
		t.Errorf("after its time: %s", s)
	}
	_, err := e.Confirm(ctx, tenant, ada, i.ID, "still")
	wantErr(t, err, memory.ErrClosed)
	want(t, find(t, e, memory.Query{}), "Lasting")

	c.pass(150 * day)
	if s := status(t, e, n.ID); s != memory.Stale {
		t.Errorf("unconfirmed for 180 days: %s", s)
	}
	if _, err := e.Confirm(ctx, tenant, ada, n.ID, ""); err != nil {
		t.Fatal(err)
	}
	c.pass(179 * day)
	if s := status(t, e, n.ID); s != memory.Active {
		t.Errorf("confirmed 179 days ago: %s", s)
	}
}

func TestConfirmingAnInterimNoteExtendsIt(t *testing.T) {
	e, c := engine()
	open := add(t, e, memory.Draft{Title: "Migration is running", Kind: memory.Interim})
	dated := add(t, e, memory.Draft{Title: "Freeze until the release", Kind: memory.Interim, ExpiresAt: c.t.Add(40 * day)})
	for range 2 { // the second time from an already extended date
		c.pass(20 * day)
		if c.t.Before(dated.ExpiresAt) {
			if _, err := e.Confirm(ctx, tenant, bob, dated.ID, ""); err != nil {
				t.Fatal(err)
			}
		}
		n, err := e.Confirm(ctx, tenant, bob, open.ID, "")
		if err != nil {
			t.Fatal(err)
		}
		if want := c.t.Add(30 * day); !n.ExpiresAt.Equal(want) {
			t.Errorf("ExpiresAt = %v, want %v", n.ExpiresAt, want)
		}
	}
	if got := status(t, e, dated.ID); got != memory.Retired {
		t.Errorf("a date the author gave was moved: status %s", got)
	}
	c.pass(30 * day)
	if got := status(t, e, open.ID); got != memory.Retired {
		t.Errorf("status %s, want retired once nobody confirms any more", got)
	}
}

func TestDeleteLeavesNoText(t *testing.T) {
	store := memorymem.New()
	e := memory.New(store, memory.Options{})
	n := add(t, e, memory.Draft{Title: "marker", Body: "marker", Topics: []string{"marker"}, Evidence: []memory.Evidence{{Kind: "marker", Ref: "marker"}}})
	if _, err := e.Dispute(ctx, tenant, bob, n.ID, "marker"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.Delete(ctx, tenant, bob, n.ID); err != nil {
			t.Fatal(err)
		}
	}
	got, err := store.Get(ctx, tenant, n.ID)
	if err != nil || got.Status != memory.Deleted || got.StatusBy != bob || got.Author != ada {
		t.Errorf("tombstone: %+v, %v", got, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", got), "marker") {
		t.Errorf("text remains: %+v", got)
	}
	want(t, find(t, e, memory.Query{Closed: true}))
	wantErr(t, e.Delete(ctx, tenant, bob, "unknown"), memory.ErrNotFound)
}

func TestPurge(t *testing.T) {
	e, c := engine()
	keep := add(t, e, memory.Draft{Title: "Open"})
	gone := add(t, e, memory.Draft{Title: "Deleted"})
	expired := add(t, e, memory.Draft{Title: "Interim", Kind: memory.Interim})
	if err := e.Delete(ctx, tenant, ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	c.pass(365*day - time.Second)
	if n, err := e.Purge(ctx, tenant); n != 0 || err != nil {
		t.Errorf("too early: %d, %v", n, err)
	}
	c.pass(time.Second)
	if n, err := e.Purge(ctx, tenant); n != 1 || err != nil {
		t.Errorf("after a year: %d, %v", n, err)
	}
	c.pass(30 * day) // the interim note closed 30 days after the other
	if n, err := e.Purge(ctx, tenant); n != 1 || err != nil {
		t.Errorf("a month later: %d, %v", n, err)
	}
	for _, id := range []string{gone.ID, expired.ID} {
		_, err := e.Get(ctx, tenant, id)
		wantErr(t, err, memory.ErrNotFound)
	}
	if s := status(t, e, keep.ID); !s.Open() {
		t.Errorf("an open note is %s", s)
	}
}

func TestFindKeepsToReachAndTenant(t *testing.T) {
	e, c := engine()
	for _, d := range []memory.Draft{
		{Title: "Wide"},
		{Scope: "app", Title: "App", Kind: memory.Pitfall, Topics: []string{"ci"}},
		{Scope: "other", Title: "Other", Topics: []string{"ci", "login"}},
	} {
		add(t, e, d)
		c.pass(time.Minute)
	}
	if _, err := e.Add(ctx, "rival", bob, memory.Draft{Title: "Rival"}); err != nil {
		t.Fatal(err)
	}
	all := memory.Everywhere()
	want(t, find(t, e, memory.Query{}), "Wide")
	want(t, find(t, e, memory.Query{Reach: memory.In("app")}), "App", "Wide")
	want(t, find(t, e, memory.Query{Reach: all}), "Other", "App", "Wide")
	want(t, find(t, e, memory.Query{Reach: all, Text: "rival"}))
	want(t, find(t, e, memory.Query{Reach: all, Limit: 1}), "Other")
	want(t, find(t, e, memory.Query{Reach: all, Kinds: []memory.Kind{memory.Pitfall}}), "App")
	want(t, find(t, e, memory.Query{Reach: all, Topics: []string{"Login"}}), "Other")
	_, err := e.Find(ctx, "", memory.Query{Reach: all})
	wantErr(t, err, memory.ErrInvalid)

	topics, err := e.Topics(ctx, tenant, all)
	if err != nil || fmt.Sprint(topics) != "[{ci 2} {login 1}]" {
		t.Errorf("Topics = %v, %v", topics, err)
	}
}

func TestFindRanks(t *testing.T) {
	e, _ := engine()
	for _, d := range []memory.Draft{
		{Title: "Runners are slow", Body: "The tests take twice as long there, and the database starts late."},
		{Title: "Die Testdatenbank braucht Postgres 18", Body: "uuidv7() fehlt in 17."},
		{Title: "Schlüssel liegen im Tresor", Evidence: []memory.Evidence{{Kind: "file", Ref: "deploy/vault.hcl"}}},
		{Title: "Deploy goes through Dokploy", Topics: []string{"deploy"}},
	} {
		add(t, e, d)
	}
	for text, titles := range map[string][]string{
		"uuidv7":           {"Die Testdatenbank braucht Postgres 18"},
		"Datenbank":        {"Die Testdatenbank braucht Postgres 18"},
		"SCHLUESSEL":       {"Schlüssel liegen im Tresor"},
		"deploy":           {"Deploy goes through Dokploy", "Schlüssel liegen im Tresor"},
		"database startup": {"Runners are slow"},
		"kubernetes":       {},
		"?!":               {},
	} {
		if got := find(t, e, memory.Query{Text: text}); !slices.Equal(got, titles) {
			t.Errorf("%q finds %q, want %q", text, got, titles)
		}
	}
}

func TestFindSeesThroughWordEndings(t *testing.T) {
	e, _ := engine()
	for _, title := range []string{"Rechnung immer netto", "Der Vertrag liegt in der Ablage", "Deploy by hand", "Use uuidv7", "Content is cached"} {
		add(t, e, memory.Draft{Title: title})
	}
	for text, titles := range map[string][]string{
		"Rechnungen": {"Rechnung immer netto"},
		"Verträge":   {"Der Vertrag liegt in der Ablage"},
		"deploying":  {"Deploy by hand"},
		"uuidv4":     {}, // another number is another thing
		"contact":    {},
	} {
		if got := find(t, e, memory.Query{Text: text}); !slices.Equal(got, titles) {
			t.Errorf("%q finds %q, want %q", text, got, titles)
		}
	}
	add(t, e, memory.Draft{Title: "Rechnungen gehen an Anna"})
	want(t, find(t, e, memory.Query{Text: "Rechnungen"}), "Rechnungen gehen an Anna", "Rechnung immer netto")
}

type ranker func([]memory.Note) []memory.Hit

func (r ranker) Rank(_ context.Context, _, _ string, n []memory.Note) ([]memory.Hit, error) {
	return r(n), nil
}

func TestARankerGetsOnlyWhatWasAskedFor(t *testing.T) {
	var got []string
	e := memory.New(memorymem.New(), memory.Options{Ranker: ranker(func(notes []memory.Note) []memory.Hit {
		for _, n := range notes {
			got = append(got, n.Title)
		}
		return nil
	})})
	add(t, e, memory.Draft{Scope: "app", Title: "App"})
	add(t, e, memory.Draft{Scope: "other", Title: "Other"})
	gone := add(t, e, memory.Draft{Scope: "app", Title: "Gone"})
	if err := e.Delete(ctx, tenant, ada, gone.ID); err != nil {
		t.Fatal(err)
	}
	want(t, find(t, e, memory.Query{Text: "anything", Reach: memory.In("app"), Closed: true}))
	want(t, got, "App")
}

// racing lets somebody else save between reading and writing.
type racing struct {
	memory.Store
	once   sync.Once
	before func()
}

func (r *racing) Save(ctx context.Context, tenant string, notes []memory.Note) error {
	r.once.Do(r.before)
	return r.Store.Save(ctx, tenant, notes)
}

func TestAChangeDecidesOnWhatIsThereNow(t *testing.T) {
	store := memorymem.New()
	other := memory.New(store, memory.Options{})
	a, b := add(t, other, memory.Draft{Title: "A"}), add(t, other, memory.Draft{Title: "B"})

	e := memory.New(&racing{Store: store, before: func() {
		if _, err := other.Retire(ctx, tenant, bob, a.ID, "gone"); err != nil {
			t.Error(err)
		}
	}}, memory.Options{})
	_, err := e.Confirm(ctx, tenant, ada, a.ID, "")
	wantErr(t, err, memory.ErrClosed)

	// The replacement closes just before the old note does: it must stay open.
	c := add(t, other, memory.Draft{Title: "C"})
	e = memory.New(&racing{Store: store, before: func() {
		if _, err := other.Retire(ctx, tenant, bob, c.ID, "gone"); err != nil {
			t.Error(err)
		}
	}}, memory.Options{})
	wantErr(t, e.Supersede(ctx, tenant, ada, c.ID, b.ID), memory.ErrClosed)
	if s := status(t, other, b.ID); s != memory.Active {
		t.Errorf("B is %s and has no successor", s)
	}
}

func TestConcurrentConfirmationsAllCount(t *testing.T) {
	e, _ := engine()
	n := add(t, e, memory.Draft{Title: "A"})
	var wg sync.WaitGroup
	const people = 4 // fewer than the engine's tries, so none may fail
	for i := range people {
		wg.Go(func() {
			if _, err := e.Confirm(ctx, tenant, memory.Author{ID: fmt.Sprint(i)}, n.ID, ""); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got, _ := e.Get(ctx, tenant, n.ID); len(got.Confirmations) != people {
		t.Errorf("%d confirmations, want %d", len(got.Confirmations), people)
	}
}
