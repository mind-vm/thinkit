// Package memorymem keeps notes in memory: for tests, for trying things out, and
// as the example to write a real memory.Store from. Nothing survives the process.
package memorymem

import (
	"context"
	"sync"

	"github.com/mind-vm/thinkit/memory"
)

type key struct{ tenant, id string }

// Store is a memory.Store, safe for concurrent use.
type Store struct {
	mu    sync.RWMutex
	notes map[key]memory.Note
}

// New returns an empty Store.
func New() *Store { return &Store{notes: map[key]memory.Note{}} }

func (s *Store) Save(_ context.Context, tenant string, notes []memory.Note) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	// All checks come before the first write, which is what makes it all or none.
	// An absent note has version 0, just what a new one must carry.
	for _, n := range notes {
		if s.notes[key{tenant, n.ID}].Version != n.Version {
			return memory.ErrConflict
		}
	}
	for _, n := range notes {
		n = n.Clone()
		n.Version++
		s.notes[key{tenant, n.ID}] = n
	}
	return nil
}

func (s *Store) Get(_ context.Context, tenant, id string) (memory.Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	n, ok := s.notes[key{tenant, id}]
	if !ok {
		return memory.Note{}, memory.ErrNotFound
	}
	return n.Clone(), nil
}

func (s *Store) List(_ context.Context, tenant string, reach memory.Reach) ([]memory.Note, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []memory.Note{}
	for k, n := range s.notes {
		if k.tenant == tenant && reach.Contains(n.Scope) {
			out = append(out, n.Clone())
		}
	}
	return out, nil
}

func (s *Store) Delete(_ context.Context, tenant string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range ids {
		delete(s.notes, key{tenant, id})
	}
	return nil
}
