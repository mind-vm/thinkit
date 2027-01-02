// Package memorytest holds an implementation of memory.Store to its contract.
//
// It imports "testing" because it is consumed only from tests.
package memorytest

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/memory"
)

// IDs and scopes are UUIDs, so that the contract also runs on a schema with
// columns of that type.
const (
	tenantA = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	tenantB = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
	scope1  = "11111111-1111-4111-8111-111111111111"
	scope2  = "22222222-2222-4222-8222-222222222222"
)

func id(i int) string { return fmt.Sprintf("00000000-0000-7000-8000-%012d", i) }

func note(tenant, scope string, i int) memory.Note {
	at := time.Date(2026, 1, 2, 3, 4, 5, 678000, time.UTC)
	return memory.Note{
		ID: id(i), Tenant: tenant, Scope: scope, Kind: memory.Finding, Title: fmt.Sprintf("Note %d", i),
		Author: memory.Author{ID: "ada"}, CreatedAt: at, CheckedAt: at,
		Status: memory.Active, StatusBy: memory.Author{ID: "ada"}, StatusAt: at,
	}
}

// StoreContract runs the contract. fresh returns an empty store for each part.
//
//	func TestContract(t *testing.T) {
//		memorytest.StoreContract(t, func(t *testing.T) memory.Store { return emptyStore(t) })
//	}
func StoreContract(t *testing.T, fresh func(t *testing.T) memory.Store) {
	ctx := context.Background()
	save := func(t *testing.T, s memory.Store, tenant string, notes ...memory.Note) {
		t.Helper()
		if err := s.Save(ctx, tenant, notes); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	get := func(t *testing.T, s memory.Store, tenant string, i int) memory.Note {
		t.Helper()
		n, err := s.Get(ctx, tenant, id(i))
		if err != nil {
			t.Fatalf("Get %d: %v", i, err)
		}
		return n
	}
	listed := func(t *testing.T, s memory.Store, tenant string, r memory.Reach) []string {
		t.Helper()
		notes, err := s.List(ctx, tenant, r)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		titles := []string{}
		for _, n := range notes {
			titles = append(titles, n.Title)
		}
		slices.Sort(titles)
		return titles
	}
	wantList := func(t *testing.T, got []string, want ...string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("List = %q, want %q", got, want)
		}
	}

	t.Run("every field survives", func(t *testing.T) {
		s := fresh(t)
		n := note(tenantA, scope1, 1)
		at := n.CreatedAt
		n.Kind, n.Body = memory.Interim, "Line one\n\n\"quoted\" 'text' ü 🙂 \\ %"
		n.Topics = []string{"z-first", "a-second"} // the order is the author's
		n.Evidence = []memory.Evidence{{Kind: "file", Ref: "a/b.go", Revision: "abc"}, {Kind: "url", Ref: "https://example.org"}}
		n.Author.Agent = "claude-1"
		n.Status, n.StatusReason = memory.Superseded, "reason"
		n.StatusBy = memory.Author{ID: "bob", Agent: "codex"}
		n.StatusAt, n.CheckedAt, n.ExpiresAt = at.Add(time.Hour), at.Add(2*time.Hour), at.Add(3*time.Hour)
		n.SupersededBy = id(9) // may point to a note that is gone by now
		n.Confirmations = []memory.Confirmation{{By: memory.Author{ID: "bob"}, At: at.Add(2 * time.Hour)}}
		save(t, s, tenantA, n)
		n.Version = 1
		if got := get(t, s, tenantA, 1); !reflect.DeepEqual(normal(got), normal(n)) {
			t.Errorf("got  %+v\nwant %+v", got, n)
		}
		all, err := s.List(ctx, tenantA, memory.Everywhere())
		if err != nil || len(all) != 1 || !reflect.DeepEqual(normal(all[0]), normal(n)) {
			t.Errorf("List = %+v, %v\nwant %+v", all, err, n)
		}
	})

	t.Run("empty fields stay empty", func(t *testing.T) {
		s := fresh(t)
		n := note(tenantA, memory.TenantWide, 1)
		n.Title, n.StatusBy = "", memory.Author{} // a tombstone has no title
		save(t, s, tenantA, n)
		n.Version = 1
		got := get(t, s, tenantA, 1)
		if !reflect.DeepEqual(normal(got), normal(n)) {
			t.Errorf("got  %+v\nwant %+v", got, n)
		}
		if !got.ExpiresAt.IsZero() {
			t.Errorf("ExpiresAt = %v, want the zero time: anything else expires the note", got.ExpiresAt)
		}
	})

	t.Run("an unknown note is ErrNotFound", func(t *testing.T) {
		if _, err := fresh(t).Get(ctx, tenantA, id(1)); !errors.Is(err, memory.ErrNotFound) {
			t.Errorf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("tenants do not see each other", func(t *testing.T) {
		s := fresh(t)
		save(t, s, tenantA, note(tenantA, scope1, 1))
		if _, err := s.Get(ctx, tenantB, id(1)); !errors.Is(err, memory.ErrNotFound) {
			t.Errorf("Get from another tenant: %v, want ErrNotFound", err)
		}
		wantList(t, listed(t, s, tenantB, memory.Everywhere()))
		if err := s.Delete(ctx, tenantB, []string{id(1)}); err != nil {
			t.Errorf("Delete from another tenant: %v, want no error and no effect", err)
		}
		n := get(t, s, tenantA, 1)
		n.Title = "taken over"
		if err := s.Save(ctx, tenantB, []memory.Note{n}); !errors.Is(err, memory.ErrConflict) {
			t.Errorf("Save from another tenant: %v, want ErrConflict", err)
		}
		if got := get(t, s, tenantA, 1); got.Title != "Note 1" {
			t.Errorf("the note was changed from another tenant: %q", got.Title)
		}
	})

	t.Run("List keeps to the reach", func(t *testing.T) {
		s := fresh(t)
		closed := note(tenantA, scope1, 3)
		closed.Status = memory.Deleted
		save(t, s, tenantA, note(tenantA, memory.TenantWide, 1), note(tenantA, scope1, 2), closed, note(tenantA, scope2, 4))
		wantList(t, listed(t, s, tenantA, memory.Reach{}), "Note 1")
		wantList(t, listed(t, s, tenantA, memory.In(scope1)), "Note 1", "Note 2", "Note 3")
		wantList(t, listed(t, s, tenantA, memory.In(scope1, scope2)), "Note 1", "Note 2", "Note 3", "Note 4")
		wantList(t, listed(t, s, tenantA, memory.Everywhere()), "Note 1", "Note 2", "Note 3", "Note 4")
	})

	t.Run("Save wants the version that was read", func(t *testing.T) {
		s := fresh(t)
		save(t, s, tenantA, note(tenantA, scope1, 1))
		n := get(t, s, tenantA, 1)
		if n.Version != 1 {
			t.Fatalf("Version = %d after the first save, want 1", n.Version)
		}
		n.Title = "changed"
		save(t, s, tenantA, n)
		if got := get(t, s, tenantA, 1); got.Version != 2 || got.Title != "changed" {
			t.Errorf("got version %d, title %q", got.Version, got.Title)
		}
		missing := note(tenantA, scope1, 2)
		missing.Version = 1
		for what, n := range map[string]memory.Note{"an old version": n, "a taken ID": note(tenantA, scope1, 1), "a note that is gone": missing} {
			if err := s.Save(ctx, tenantA, []memory.Note{n}); !errors.Is(err, memory.ErrConflict) {
				t.Errorf("Save of %s: %v, want ErrConflict", what, err)
			}
		}
	})

	t.Run("Save writes all or none", func(t *testing.T) {
		s := fresh(t)
		save(t, s, tenantA, note(tenantA, scope1, 1), note(tenantA, scope1, 2))
		first := get(t, s, tenantA, 1)
		first.Title = "changed"
		stale := get(t, s, tenantA, 2)
		stale.Version = 7
		if err := s.Save(ctx, tenantA, []memory.Note{note(tenantA, scope1, 3), first, stale}); !errors.Is(err, memory.ErrConflict) {
			t.Fatalf("err = %v, want ErrConflict", err)
		}
		wantList(t, listed(t, s, tenantA, memory.Everywhere()), "Note 1", "Note 2")
		if v := get(t, s, tenantA, 1).Version; v != 1 {
			t.Errorf("Version = %d, want 1", v)
		}
	})

	t.Run("of concurrent saves one wins", func(t *testing.T) {
		s := fresh(t)
		save(t, s, tenantA, note(tenantA, scope1, 1))
		n := get(t, s, tenantA, 1)
		const writers = 8
		errs := make([]error, writers)
		var wg sync.WaitGroup
		for i := range writers {
			wg.Go(func() { errs[i] = s.Save(ctx, tenantA, []memory.Note{n}) })
		}
		wg.Wait()
		won := 0
		for _, err := range errs {
			if err == nil {
				won++
			} else if !errors.Is(err, memory.ErrConflict) {
				t.Errorf("err = %v, want ErrConflict", err)
			}
		}
		if won != 1 {
			t.Errorf("%d saves of the same version succeeded, want 1", won)
		}
	})

	t.Run("notes are copies", func(t *testing.T) {
		s := fresh(t)
		n := note(tenantA, scope1, 1)
		n.Topics = []string{"ci"}
		save(t, s, tenantA, n)
		n.Topics[0] = "changed"
		get(t, s, tenantA, 1).Topics[0] = "changed"
		if got := get(t, s, tenantA, 1).Topics[0]; got != "ci" {
			t.Errorf("a stored note changed without Save: %q", got)
		}
	})

	t.Run("Delete removes for good", func(t *testing.T) {
		s := fresh(t)
		save(t, s, tenantA, note(tenantA, scope1, 1), note(tenantA, scope1, 2))
		if err := s.Delete(ctx, tenantA, []string{id(1), id(5)}); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if err := s.Delete(ctx, tenantA, nil); err != nil {
			t.Fatalf("Delete of nothing: %v", err)
		}
		wantList(t, listed(t, s, tenantA, memory.Everywhere()), "Note 2")
	})
}

// normal removes differences that do not matter: nil or empty, and the location
// of a time.
func normal(n memory.Note) memory.Note {
	n.Topics = append([]string{}, n.Topics...)
	n.Evidence = append([]memory.Evidence{}, n.Evidence...)
	n.Confirmations = append([]memory.Confirmation{}, n.Confirmations...)
	for i := range n.Confirmations {
		n.Confirmations[i].At = n.Confirmations[i].At.UTC()
	}
	for _, at := range []*time.Time{&n.CreatedAt, &n.StatusAt, &n.CheckedAt, &n.ExpiresAt} {
		*at = at.UTC()
	}
	return n
}
