package assistent

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/python"
)

func TestMain(m *testing.M) {
	python.WorkerMain()
	os.Exit(m.Run())
}

func TestProzesseAusEnv(t *testing.T) {
	for wert, soll := range map[string]int{"": 0, "0": 0, "3": 3, "-1": -1, "zwei": -1, "1.5": -1} {
		t.Setenv("GPY_PROZESSE", wert)
		if n, err := prozesseAusEnv(); (err != nil) != (soll < 0) || err == nil && n != soll {
			t.Errorf("%q: %d %v", wert, n, err)
		}
	}
}

func TestSkriptPool(t *testing.T) {
	var log bytes.Buffer
	alt := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(alt)

	for _, prozesse := range []int{0, 2} {
		p, err := skriptPool(4, prozesse)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close(context.Background())
		if n := p.Stats().Workers; n != prozesse {
			t.Fatalf("%d Prozesse statt %d", n, prozesse)
		}
		if res, err := p.Run(t.Context(), python.Job{Source: "1 + 1"}); err != nil || res.Value != int64(2) {
			t.Fatalf("%d: %v %v", prozesse, res.Value, err)
		}
		if prozesse == 0 {
			continue
		}
		// Fällt der Prozess aus, endet das Skript mit einem Fehler, und das nächste läuft.
		h := python.NewHost()
		if err := h.Func("def ausfall() -> None", func() {
			_ = exec.Command("pkill", "-KILL", "-P", strconv.Itoa(os.Getpid())).Run() // nur die eigenen Kinder
		}); err != nil {
			t.Fatal(err)
		}
		var w *python.WorkerError
		if _, err := p.Run(t.Context(), python.Job{Source: "ausfall()\nwhile True: pass", RunOptions: python.RunOptions{Host: h}}); !errors.As(err, &w) {
			t.Fatalf("Ausfall: %v", err)
		}
		// Auch der zweite Prozess ist weg. Hat der Pool das noch nicht gemerkt, scheitert noch ein Skript.
		res, err := p.Run(t.Context(), python.Job{Source: "2 + 2"})
		if errors.As(err, &w) {
			res, err = p.Run(t.Context(), python.Job{Source: "2 + 2"})
		}
		if err != nil || res.Value != int64(4) {
			t.Fatalf("danach: %v %v", res.Value, err)
		}
	}
	if !strings.Contains(log.String(), "Prozess für Skripte ausgefallen") {
		t.Errorf("nicht notiert: %s", log.String())
	}
}
