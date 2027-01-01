package assistent

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"sync"

	"github.com/mind-vm/thinkit/python"
)

// prozesseAusEnv liest GPY_PROZESSE: in wie vielen eigenen Prozessen die Skripte laufen. Ohne Angabe oder mit 0 laufen
// sie in der App. Sonst muss main als Erstes python.WorkerMain aufrufen, denn die Prozesse sind dasselbe Programm.
func prozesseAusEnv() (int, error) {
	s := os.Getenv("GPY_PROZESSE")
	if s == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("GPY_PROZESSE muss eine Zahl ab 0 sein, nicht %q", s)
	}
	return n, nil
}

func skriptPool(gleichzeitig, prozesse int) (*python.Pool, error) {
	return python.NewPool(python.PoolConfig{
		Isolation: python.InProcess, Processes: prozesse, MaxConcurrent: gleichzeitig,
		// Wer eigene Prozesse will, soll unter Linux auch die Sperren des Kernels bekommen oder einen Fehler beim Start.
		RequireSeccomp: prozesse > 0 && runtime.GOOS == "linux",
		OnRun: func(i python.RunInfo) {
			var w *python.WorkerError
			if errors.As(i.Err, &w) {
				slog.Error("Prozess für Skripte ausgefallen", "err", w, "ausgabe", kurz(w.Stderr, 4000))
			}
		},
	})
}

var fernPool = sync.OnceValues(func() (*python.Pool, error) {
	n, err := prozesseAusEnv()
	if err != nil {
		return nil, err
	}
	return skriptPool(8, n)
})

// Vorbereiten startet, was Beantworten braucht. Ohne diesen Aufruf geschieht es bei der ersten Frage, und eine falsche
// Einstellung fällt erst dann auf.
func Vorbereiten() error {
	_, err := fernPool()
	return err
}
