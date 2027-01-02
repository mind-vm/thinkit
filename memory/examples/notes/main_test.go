package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/memory"
	"github.com/mind-vm/thinkit/memory/memorytest"
)

func TestContract(t *testing.T) {
	memorytest.StoreContract(t, func(t *testing.T) memory.Store {
		return &fileStore{path: filepath.Join(t.TempDir(), "notes.json")}
	})
}

func TestNotesSurviveTheProcess(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notes.json")
	// A new store and engine each time, as with every call of the command.
	notes := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := run(context.Background(), &out, memory.New(&fileStore{path: path}, memory.Options{}), "app", args); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		return out.String()
	}
	id, _, _ := strings.Cut(notes("add", "Tests need Postgres 18", "uuidv7() is missing in 17"), " ")
	if out := notes("add", "The tests need Postgres 18"); !strings.Contains(out, "Not added") || !strings.Contains(out, id) {
		t.Errorf("a similar one: %s", out)
	}
	if out := notes("dispute", id, "not", "any", "more"); !strings.Contains(out, "disputed: not any more") {
		t.Errorf("dispute: %s", out)
	}
	if out := notes("find", "uuidv7"); !strings.Contains(out, id) {
		t.Errorf("find: %s", out)
	}
	notes("delete", id)
	if out := notes("find"); out != "" {
		t.Errorf("after delete: %s", out)
	}
}
