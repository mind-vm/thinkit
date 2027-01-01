package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/python"
)

func TestMain(m *testing.M) {
	python.WorkerMain()
	os.Exit(m.Run())
}

func TestRun(t *testing.T) {
	for who, want := range map[string][]string{
		"anna": {"customers: 2", "Miller", "160", "discuont", "== no files\nerror:", "== an endless loop\nstopped:", "== too much memory\nstopped:"},
		"ben":  {"PermissionError: you have no orders"},
	} {
		var out strings.Builder
		if err := run(context.WithValue(t.Context(), user{}, who), &out); err != nil {
			t.Fatal(err)
		}
		for _, s := range want {
			if !strings.Contains(out.String(), s) {
				t.Errorf("%s: %q is missing in\n%s", who, s, out.String())
			}
		}
	}
}
