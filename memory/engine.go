package memory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"
)

// Limits of a note, in characters. A note is one thought; what needs more room
// is a document, and the note points to it.
const (
	MaxTitle    = 120
	MaxBody     = 2000
	MaxReason   = 500
	MaxTopics   = 3
	MaxTopic    = 40
	MaxEvidence = 10
	MaxRef      = 500
)

var (
	// ErrInvalid wraps every refusal of what the caller passed in. The text says
	// what to change, so it can go back to the agent.
	ErrInvalid = errors.New("memory: invalid")
	// ErrClosed is returned when changing a note that no longer counts.
	ErrClosed = errors.New("memory: note is closed")
)

// SimilarError is returned by Engine.Add when there may be such a note already.
// Nothing was written. The caller confirms or supersedes one of them, or adds
// the note with Draft.Anyway.
type SimilarError struct {
	Notes []Note // the most similar first
}

func (e *SimilarError) Error() string {
	titles := make([]string, len(e.Notes))
	for i, n := range e.Notes {
		titles[i] = fmt.Sprintf("%s %q", n.ID, n.Title)
	}
	return "memory: similar notes exist: " + strings.Join(titles, ", ")
}

// Options adjusts an Engine. The zero value is meant to be used.
type Options struct {
	Ranker Ranker // nil: by words

	// InterimFor is how long an Interim note holds if it does not say. 0: 30 days.
	InterimFor time.Duration
	// ReviewAfter is how long after the last confirmation a note becomes Stale.
	// 0: 180 days. Negative: never.
	ReviewAfter time.Duration
	// Retention is how long Engine.Purge keeps closed notes. 0: 365 days.
	Retention time.Duration

	// Refuse looks at every text before it is stored, after the built-in check
	// for well-known secret formats: the application knows what its own tokens
	// look like. Its error is returned inside ErrInvalid.
	Refuse func(text string) error

	Now func() time.Time // nil: time.Now
}

const (
	day = 24 * time.Hour
	// From here on two titles are likely about the same thing. Found by trying:
	// reworded titles score about 0.5 to 0.8, different ones on one subject below 0.4.
	similarFrom = 0.45
	maxSimilar  = 5
	retries     = 5
)

// Engine holds the rules for notes. It is safe for concurrent use if its Store is.
type Engine struct {
	store Store
	o     Options
}

// New returns an Engine on the store.
func New(store Store, o Options) *Engine {
	if o.Ranker == nil {
		o.Ranker = words{}
	}
	if o.InterimFor == 0 {
		o.InterimFor = 30 * day
	}
	if o.ReviewAfter == 0 {
		o.ReviewAfter = 180 * day
	}
	if o.Retention == 0 {
		o.Retention = 365 * day
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Engine{store, o}
}

// now is cut to microseconds, because databases do it too and a note should be
// the same before and after storing it.
func (e *Engine) now() time.Time { return e.o.Now().UTC().Truncate(time.Microsecond) }

// Draft is a note to be added.
type Draft struct {
	Scope     string
	Kind      Kind // "": Finding
	Title     string
	Body      string
	Topics    []string
	Evidence  []Evidence
	ExpiresAt time.Time // zero: never, or InterimFor for an Interim note

	// Supersedes are notes this one replaces. They close in the same step.
	Supersedes []string
	// Anyway adds the note although similar ones exist.
	Anyway bool
}

// Add stores a new note, or returns a *SimilarError. That is advice and no
// guarantee: two agents adding the same at the same moment both succeed.
func (e *Engine) Add(ctx context.Context, tenant string, by Author, d Draft) (Note, error) {
	if err := check(tenant, by); err != nil {
		return Note{}, err
	}
	now := e.now()
	n, err := e.note(d, now)
	if err != nil {
		return Note{}, err
	}
	n.Tenant, n.Author, n.StatusBy = tenant, by, by

	if !d.Anyway {
		similar, err := e.similar(ctx, tenant, n, d.Supersedes)
		if err != nil {
			return Note{}, err
		}
		if len(similar) > 0 {
			return Note{}, &SimilarError{similar}
		}
	}
	err = e.retry(func() error {
		old, err := e.replaced(ctx, tenant, n, d.Supersedes, by, now)
		if err != nil {
			return err
		}
		return e.store.Save(ctx, tenant, append([]Note{n}, old...))
	})
	if err != nil {
		return Note{}, err
	}
	n.Version++
	return n, nil
}

// Supersede closes the old notes in favour of one that already exists.
func (e *Engine) Supersede(ctx context.Context, tenant string, by Author, with string, old ...string) error {
	if err := check(tenant, by); err != nil {
		return err
	}
	if len(old) == 0 {
		return invalid("name the notes to supersede")
	}
	return e.retry(func() error {
		now := e.now()
		n, err := e.open(ctx, tenant, with, now)
		if err != nil {
			return err
		}
		notes, err := e.replaced(ctx, tenant, n, old, by, now)
		if err != nil {
			return err
		}
		// The replacement is saved along, unchanged: if somebody closes it at the
		// same moment, the versions clash and the old notes stay open.
		return e.store.Save(ctx, tenant, append([]Note{n}, notes...))
	})
}

func (e *Engine) replaced(ctx context.Context, tenant string, n Note, ids []string, by Author, now time.Time) ([]Note, error) {
	var out []Note
	for i, id := range ids {
		if id == n.ID {
			return nil, invalid("a note cannot supersede itself")
		}
		if slices.Contains(ids[:i], id) {
			continue
		}
		old, err := e.open(ctx, tenant, id, now)
		if err != nil {
			return nil, err
		}
		// Otherwise a note for one scope would take knowledge away from all others.
		if n.Scope != TenantWide && n.Scope != old.Scope {
			return nil, invalid("note %s holds outside scope %q and cannot be superseded from there", id, n.Scope)
		}
		old.Status, old.StatusReason, old.StatusBy, old.StatusAt = Superseded, "", by, now
		old.SupersededBy = n.ID
		out = append(out, old)
	}
	return out, nil
}

// Confirm records that a note is still true and makes it Active again. Settling
// a dispute takes a reason; otherwise it may be empty. An Interim note without a
// date of its own holds for another Options.InterimFor.
func (e *Engine) Confirm(ctx context.Context, tenant string, by Author, id, reason string) (Note, error) {
	return e.change(ctx, tenant, by, id, reason, func(n *Note, reason string, now time.Time) error {
		if n.Status == Disputed && reason == "" {
			return invalid("say why the note is right after all: it is disputed (%s)", n.StatusReason)
		}
		n.Confirmations = slices.DeleteFunc(n.Confirmations, func(c Confirmation) bool { return c.By == by })
		n.Confirmations = append(n.Confirmations, Confirmation{by, now})
		// An interim note that still holds gets its time anew. A date the author gave
		// stays: it says when the thing ends, not when to look again. The two are told
		// apart by the distance, so after a change of InterimFor older notes just expire.
		if n.Kind == Interim && n.ExpiresAt.Equal(n.CheckedAt.Add(e.o.InterimFor)) {
			n.ExpiresAt = now.Add(e.o.InterimFor)
		}
		n.CheckedAt = now
		n.Status = Active
		return nil
	})
}

// Dispute records that somebody holds a note to be wrong, and why.
func (e *Engine) Dispute(ctx context.Context, tenant string, by Author, id, reason string) (Note, error) {
	return e.change(ctx, tenant, by, id, reason, needsReason(func(n *Note) { n.Status = Disputed }))
}

// Flag marks a note as Stale, for an application that noticed its evidence has
// changed. A disputed note stays disputed, which is the stronger statement.
func (e *Engine) Flag(ctx context.Context, tenant string, by Author, id, reason string) (Note, error) {
	return e.change(ctx, tenant, by, id, reason, needsReason(func(n *Note) { n.Status = Stale }), Disputed)
}

// Retire closes a note that is no longer true and has no successor.
func (e *Engine) Retire(ctx context.Context, tenant string, by Author, id, reason string) (Note, error) {
	return e.change(ctx, tenant, by, id, reason, needsReason(func(n *Note) { n.Status = Retired }))
}

func needsReason(f func(*Note)) func(*Note, string, time.Time) error {
	return func(n *Note, reason string, _ time.Time) error {
		if reason == "" {
			return invalid("give a reason")
		}
		f(n)
		return nil
	}
}

// change applies f to an open note, with the reason trimmed. Notes in one of the keep states are returned
// as they are.
func (e *Engine) change(ctx context.Context, tenant string, by Author, id, reason string, f func(n *Note, reason string, now time.Time) error, keep ...Status) (Note, error) {
	if err := check(tenant, by); err != nil {
		return Note{}, err
	}
	reason = strings.TrimSpace(reason)
	if err := e.text("reason", reason, MaxReason); err != nil {
		return Note{}, err
	}
	var n Note
	err := e.retry(func() (err error) {
		now := e.now()
		if n, err = e.open(ctx, tenant, id, now); err != nil || slices.Contains(keep, n.Status) {
			return err
		}
		if err := f(&n, reason, now); err != nil {
			return err
		}
		n.StatusReason, n.StatusBy, n.StatusAt = reason, by, now
		if err := e.store.Save(ctx, tenant, []Note{n}); err != nil {
			return err
		}
		n.Version++
		return nil
	})
	if err != nil {
		return Note{}, err
	}
	return n, nil
}

// Delete removes the text of a note for good, for instance because it held a
// secret. A tombstone without any text remains, so that references to the note
// say what became of it. Copies the application made are its own to remove.
func (e *Engine) Delete(ctx context.Context, tenant string, by Author, id string) error {
	if err := check(tenant, by); err != nil {
		return err
	}
	return e.retry(func() error {
		n, err := e.store.Get(ctx, tenant, id)
		if err != nil || n.Status == Deleted {
			return err
		}
		return e.store.Save(ctx, tenant, []Note{{
			ID: n.ID, Tenant: n.Tenant, Scope: n.Scope, Kind: n.Kind,
			Author: n.Author, CreatedAt: n.CreatedAt, CheckedAt: n.CheckedAt,
			Status: Deleted, StatusBy: by, StatusAt: e.now(),
			SupersededBy: n.SupersededBy, Version: n.Version,
		}})
	})
}

// Purge removes notes, tombstones included, that have been closed for longer
// than Options.Retention, and returns how many. The application calls it now
// and then.
func (e *Engine) Purge(ctx context.Context, tenant string) (int, error) {
	if tenant == "" {
		return 0, invalid("tenant is missing")
	}
	notes, err := e.store.List(ctx, tenant, Everywhere())
	if err != nil {
		return 0, err
	}
	now := e.now()
	var ids []string
	for _, n := range notes {
		n = e.settle(n, now)
		if !n.Status.Open() && now.Sub(n.StatusAt) >= e.o.Retention {
			ids = append(ids, n.ID)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), e.store.Delete(ctx, tenant, ids)
}

// Get returns a note whatever its status.
func (e *Engine) Get(ctx context.Context, tenant, id string) (Note, error) {
	if tenant == "" {
		return Note{}, invalid("tenant is missing")
	}
	n, err := e.store.Get(ctx, tenant, id)
	if err != nil {
		return Note{}, err
	}
	return e.settle(n, e.now()), nil
}

// Query says which notes to find. Empty fields do not narrow.
type Query struct {
	Text   string // "": all, newest first
	Reach  Reach
	Kinds  []Kind
	Topics []string // any of them
	Closed bool     // superseded and retired ones too, but never tombstones
	Limit  int      // 0: 20
}

// Find returns the notes that answer the query, best first. Look at the status
// of each: stale and disputed notes are found as well.
func (e *Engine) Find(ctx context.Context, tenant string, q Query) ([]Hit, error) {
	if tenant == "" {
		return nil, invalid("tenant is missing")
	}
	notes, err := e.list(ctx, tenant, q.Reach)
	if err != nil {
		return nil, err
	}
	topics := make([]string, len(q.Topics))
	for i, t := range q.Topics {
		topics[i] = topic(t)
	}
	notes = slices.DeleteFunc(notes, func(n Note) bool {
		return n.Status == Deleted || !q.Closed && !n.Status.Open() ||
			len(q.Kinds) > 0 && !slices.Contains(q.Kinds, n.Kind) ||
			len(topics) > 0 && !slices.ContainsFunc(topics, func(t string) bool { return slices.Contains(n.Topics, t) })
	})
	hits := make([]Hit, len(notes))
	if strings.TrimSpace(q.Text) != "" {
		if hits, err = e.o.Ranker.Rank(ctx, tenant, q.Text, notes); err != nil {
			return nil, err
		}
	} else {
		for i, n := range notes {
			hits[i].Note = n
		}
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	return hits[:min(limit, len(hits))], nil
}

// TopicCount is a topic and the number of open notes under it.
type TopicCount struct {
	Topic string
	Notes int
}

// Topics lists the topics in use, the most used first. Offering them before a
// new one is invented is what keeps notes sorted.
func (e *Engine) Topics(ctx context.Context, tenant string, reach Reach) ([]TopicCount, error) {
	if tenant == "" {
		return nil, invalid("tenant is missing")
	}
	notes, err := e.list(ctx, tenant, reach)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	for _, n := range notes {
		if n.Status.Open() {
			for _, t := range n.Topics {
				count[t]++
			}
		}
	}
	out := make([]TopicCount, 0, len(count))
	for t, c := range count {
		out = append(out, TopicCount{t, c})
	}
	slices.SortFunc(out, func(a, b TopicCount) int {
		return cmp.Or(cmp.Compare(b.Notes, a.Notes), cmp.Compare(a.Topic, b.Topic))
	})
	return out, nil
}

// list returns the settled notes, newest first.
func (e *Engine) list(ctx context.Context, tenant string, reach Reach) ([]Note, error) {
	notes, err := e.store.List(ctx, tenant, reach)
	if err != nil {
		return nil, err
	}
	now := e.now()
	for i := range notes {
		notes[i] = e.settle(notes[i], now)
	}
	slices.SortFunc(notes, func(a, b Note) int {
		return cmp.Or(b.CreatedAt.Compare(a.CreatedAt), cmp.Compare(b.ID, a.ID))
	})
	return notes, nil
}

// settle applies what time alone does to a note. It happens on reading, so no
// job has to run for an expired note to stop counting.
func (e *Engine) settle(n Note, now time.Time) Note {
	switch {
	case n.Status.Open() && !n.ExpiresAt.IsZero() && !now.Before(n.ExpiresAt):
		n.Status, n.StatusReason, n.StatusBy, n.StatusAt = Retired, "expired", Author{}, n.ExpiresAt
	case n.Status == Active && e.o.ReviewAfter > 0 && now.Sub(n.CheckedAt) >= e.o.ReviewAfter:
		n.Status, n.StatusReason, n.StatusBy, n.StatusAt = Stale, "not confirmed for a long time", Author{}, n.CheckedAt.Add(e.o.ReviewAfter)
	}
	return n
}

// open reads a note that is about to change.
func (e *Engine) open(ctx context.Context, tenant, id string, now time.Time) (Note, error) {
	n, err := e.store.Get(ctx, tenant, id)
	if err != nil {
		return Note{}, fmt.Errorf("%w: %s", err, id)
	}
	if n = e.settle(n, now); !n.Status.Open() {
		return Note{}, fmt.Errorf("%w: %s is %s", ErrClosed, id, n.Status)
	}
	return n, nil
}

// similar looks only where the new note will be seen.
func (e *Engine) similar(ctx context.Context, tenant string, n Note, except []string) ([]Note, error) {
	notes, err := e.list(ctx, tenant, In(n.Scope))
	if err != nil {
		return nil, err
	}
	var hits []Hit
	for _, o := range notes {
		if !o.Status.Open() || slices.Contains(except, o.ID) {
			continue
		}
		s := similarity(n.Title, o.Title)
		if strings.EqualFold(n.Title, o.Title) {
			s = 1 // also for titles without a single letter
		}
		if s >= similarFrom {
			hits = append(hits, Hit{o, s})
		}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int { return cmp.Compare(b.Score, a.Score) })
	out := make([]Note, 0, maxSimilar)
	for _, h := range hits[:min(maxSimilar, len(hits))] {
		out = append(out, h.Note)
	}
	return out, nil
}

// retry runs f again when somebody else was faster. f reads anew, so it decides
// on what is there now.
func (e *Engine) retry(f func() error) error {
	var err error
	for range retries {
		if err = f(); !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return err
}

// note checks a draft and makes a note of it.
func (e *Engine) note(d Draft, now time.Time) (Note, error) {
	n := Note{
		ID: uuid.NewV7().String(), Scope: d.Scope, Kind: d.Kind,
		Title: strings.Join(strings.Fields(d.Title), " "), Body: strings.TrimSpace(d.Body),
		CreatedAt: now, CheckedAt: now, Status: Active, StatusAt: now,
	}
	if n.Kind == "" {
		n.Kind = Finding
	}
	if !n.Kind.valid() {
		return n, invalid("unknown kind %q", d.Kind)
	}
	if n.Title == "" {
		return n, invalid("title is missing")
	}
	if err := errors.Join(e.text("title", n.Title, MaxTitle), e.text("body", n.Body, MaxBody)); err != nil {
		return n, err
	}
	for _, t := range d.Topics {
		t = topic(t)
		if t == "" || slices.Contains(n.Topics, t) {
			continue
		}
		if err := e.text("topic", t, MaxTopic); err != nil {
			return n, err
		}
		n.Topics = append(n.Topics, t)
	}
	if len(n.Topics) > MaxTopics {
		return n, invalid("at most %d topics", MaxTopics)
	}
	if len(d.Evidence) > MaxEvidence {
		return n, invalid("at most %d pieces of evidence", MaxEvidence)
	}
	for _, v := range d.Evidence {
		if v.Kind == "" || v.Ref == "" {
			return n, invalid("evidence needs a kind and a ref")
		}
		for _, s := range []string{v.Kind, v.Ref, v.Revision} {
			if err := e.text("evidence", s, MaxRef); err != nil {
				return n, err
			}
		}
		n.Evidence = append(n.Evidence, v)
	}
	switch {
	case !d.ExpiresAt.IsZero():
		n.ExpiresAt = d.ExpiresAt.UTC().Truncate(time.Microsecond)
		if !n.ExpiresAt.After(now) {
			return n, invalid("the note would already be expired")
		}
	case n.Kind == Interim:
		n.ExpiresAt = now.Add(e.o.InterimFor)
	}
	return n, nil
}

// text checks one text before it is stored. The message never repeats the text:
// it may end up in a log, and the text may be the secret.
func (e *Engine) text(what, s string, limit int) error {
	if c := utf8.RuneCountInString(s); c > limit {
		return invalid("%s has %d characters, at most %d are allowed", what, c, limit)
	}
	// Databases refuse both, and later, with a worse message.
	if !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
		return invalid("%s is not valid text", what)
	}
	if looksSecret(s) {
		return invalid("%s seems to contain a password or key; say where it is kept instead", what)
	}
	if e.o.Refuse != nil {
		if err := e.o.Refuse(s); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrInvalid, what, err)
		}
	}
	return nil
}

func topic(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), "-") }

func check(tenant string, by Author) error {
	if tenant == "" {
		return invalid("tenant is missing")
	}
	if by.ID == "" {
		return invalid("author is missing")
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}
