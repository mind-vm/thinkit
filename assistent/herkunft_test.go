package assistent

import (
	"context"
	"errors"
	"log/slog"
	"testing"

	"github.com/mind-vm/thinkit/llm"
)

func TestHerkunft(t *testing.T) {
	nummer := func(_ context.Context, wer string) (string, error) { return "z-" + wer, nil }
	kaputt := func(context.Context, string) (string, error) { return "", errors.New("Datenbank weg") }
	for name, x := range map[string]struct {
		an      bool
		subject func(context.Context, string) (string, error)
		person  string
	}{"an": {true, nummer, "z-anna"}, "aus": {false, nummer, ""}, "ohne Firmenkonto": {true, nil, ""}, "Fehler": {true, kaputt, ""}} {
		t.Run(name, func(t *testing.T) {
			d := &Dienst{Config: Config{Modell: &Modell{Herkunft: x.an}, Subject: x.subject, Log: slog.New(slog.DiscardHandler)}}
			if o := d.herkunft(t.Context(), "anna", "g1"); o != (llm.Origin{Agent: "assistent", Run: "g1", Person: x.person}) {
				t.Errorf("%+v", o)
			}
		})
	}
}
