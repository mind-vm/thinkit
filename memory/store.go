package memory

import (
	"context"
	"errors"
)

var (
	// ErrNotFound is returned for a note that does not exist in the tenant.
	// One that exists in another tenant is not found either.
	ErrNotFound = errors.New("memory: note not found")
	// ErrConflict is returned by Store.Save when a note changed since it was read.
	ErrConflict = errors.New("memory: note changed in the meantime")
)

// Store keeps the notes. The application implements it on whatever it already
// runs; memorymem is one to start from, and memorytest.StoreContract holds an
// implementation to what is written here.
//
// A Store only keeps and returns. It applies no status rules, no expiry and no
// ranking: the engine does, so that every application gets the same answers.
type Store interface {
	// Save writes all notes or none. Note.Version is the version that was read,
	// 0 for a new note. If any stored version differs (or a new note's ID is
	// taken, or a note to change is gone), nothing is written and the error is
	// ErrConflict. Otherwise each is stored with Version+1.
	//
	// "None" also holds inside a transaction the application opened: the engine
	// reads again and retries after ErrConflict. In SQL that takes a savepoint.
	Save(ctx context.Context, tenant string, notes []Note) error

	// Get returns the note, or ErrNotFound.
	Get(ctx context.Context, tenant, id string) (Note, error)

	// List returns every note within reach, closed ones and tombstones
	// included, in any order.
	List(ctx context.Context, tenant string, reach Reach) ([]Note, error)

	// Delete removes the rows for good. Unknown IDs are not an error.
	Delete(ctx context.Context, tenant string, ids []string) error
}

// Ranker orders notes by how well they answer a text, best first, leaving out
// those that do not. The default compares words. An application replaces it to
// search by meaning, or with the index of its database.
type Ranker interface {
	// Rank must return only notes it was given. They are already narrowed to
	// what the caller asked for.
	Rank(ctx context.Context, tenant, text string, notes []Note) ([]Hit, error)
}

// Hit is a note found. Score compares hits of one search and means nothing else.
type Hit struct {
	Note  Note
	Score float64
}
