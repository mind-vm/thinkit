package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/mind-vm/thinkit/memory"
)

// fileStore keeps all notes in one JSON file. The lock holds within one process
// only: two of them running at once can lose a note.
type fileStore struct {
	path string
	mu   sync.Mutex
}

func (s *fileStore) read() ([]memory.Note, error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var notes []memory.Note
	return notes, json.Unmarshal(b, &notes)
}

// write replaces the file in one step, so a crash leaves the old one or the new.
func (s *fileStore) write(notes []memory.Note) error {
	b, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".notes-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(b)
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.path)
}

func at(notes []memory.Note, tenant, id string) int {
	return slices.IndexFunc(notes, func(n memory.Note) bool { return n.Tenant == tenant && n.ID == id })
}

func (s *fileStore) Save(_ context.Context, tenant string, changed []memory.Note) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes, err := s.read()
	if err != nil {
		return err
	}
	// Nothing is written until the end, so a conflict halfway leaves no trace.
	for _, n := range changed {
		i := at(notes, tenant, n.ID)
		stored := int64(0)
		if i >= 0 {
			stored = notes[i].Version
		}
		if stored != n.Version {
			return memory.ErrConflict
		}
		n.Version++
		if i >= 0 {
			notes[i] = n
		} else {
			notes = append(notes, n)
		}
	}
	return s.write(notes)
}

func (s *fileStore) Get(_ context.Context, tenant, id string) (memory.Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes, err := s.read()
	if err != nil {
		return memory.Note{}, err
	}
	if i := at(notes, tenant, id); i >= 0 {
		return notes[i], nil
	}
	return memory.Note{}, memory.ErrNotFound
}

func (s *fileStore) List(_ context.Context, tenant string, reach memory.Reach) ([]memory.Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes, err := s.read()
	return slices.DeleteFunc(notes, func(n memory.Note) bool { return n.Tenant != tenant || !reach.Contains(n.Scope) }), err
}

func (s *fileStore) Delete(_ context.Context, tenant string, ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	notes, err := s.read()
	if err != nil {
		return err
	}
	return s.write(slices.DeleteFunc(notes, func(n memory.Note) bool { return n.Tenant == tenant && slices.Contains(ids, n.ID) }))
}
