package main

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/mind-vm/thinkit/assistent"
)

var staende = []string{"offen", "geliefert", "bezahlt"}

// auftrag erklärt dem Modell die App. Jede Form eines Verweises, die es benutzen darf, muss hier stehen.
const auftrag = `You are the assistant of a small order book. An order has a customer (kunde), a day (tag), an amount in euros (betrag)
and a state (stand): offen (not delivered yet), geliefert (delivered, not paid), bezahlt (paid).
Link orders as [<id>](/auftraege/<id>).
You cannot change anything. To change a state, call auftraege.vorschlagen(): the person sees a button and decides.
After that the order is still unchanged. Say that it changes when they press the button, never that it has been changed.`

// neuerAssistent gibt dem Modell genau diese Funktionen. Jede läuft mit dem Kontext der Person, die fragt.
func neuerAssistent(ctx context.Context, a Auftraege, m *assistent.Modell, log *slog.Logger) (*assistent.Dienst, error) {
	return assistent.Neu(ctx, assistent.Config{
		Name: "Auftragsbuch", Pool: a.pool, Modell: m, Log: log, Wer: wer, Auftrag: auftrag,
		Beispiele: []string{"Wer sind meine größten Kunden?", "Was ist noch offen?"},
		Funktionen: []assistent.Funktion{
			{
				Name: "auftraege.suchen", Signatur: "def suchen(kunde: str = '', stand: str = '') -> list[dict]",
				Doku: "The person's orders, newest first: {'id', 'kunde', 'tag', 'betrag': float, 'stand'}. kunde is part of a name, stand one of 'offen', 'geliefert', 'bezahlt'.",
				Aufruf: func(x assistent.Aufruf) (any, error) {
					if s := x.Text(1); s != "" && !slices.Contains(staende, s) {
						return nil, falscherStand(s)
					}
					l, err := a.Suchen(x, x.Text(0), x.Text(1))
					out := []any{}
					for _, o := range l {
						out = append(out, map[string]any{"id": o.ID, "kunde": o.Kunde, "tag": o.Tag, "betrag": o.Betrag, "stand": o.Stand})
					}
					return out, err
				},
			},
			{
				Name: "auftraege.vorschlagen", Signatur: "def vorschlagen(id: str, stand: str) -> dict",
				Doku: "Shows the person a button that sets the state of an order. Nothing changes before they press it. Returns {'geaendert': False, 'stand': the state it still has}.",
				Aufruf: func(x assistent.Aufruf) (any, error) {
					id, stand := x.Text(0), x.Text(1)
					if !slices.Contains(staende, stand) {
						return nil, falscherStand(stand)
					}
					l, err := a.Suchen(x, "", "")
					if err != nil {
						return nil, err
					}
					i := slices.IndexFunc(l, func(o Auftrag) bool { return o.ID == id })
					if i < 0 {
						return nil, assistent.Fehler("there is no such order")
					}
					x.Zeige("vorschlag", map[string]any{"id": id, "kunde": l[i].Kunde, "bisher": l[i].Stand, "stand": stand})
					// Ohne Rückgabe hält das Modell die Änderung für erledigt und schreibt das auch so.
					return map[string]any{"geaendert": false, "stand": l[i].Stand}, nil
				},
			},
		},
	})
}

// falscherStand liest das Modell und verbessert sein Skript. Andere Fehler sieht es nicht, sie stehen nur im Log.
func falscherStand(s string) error {
	return assistent.Fehler(fmt.Sprintf("stand %q is unknown, use one of %v", s, staende))
}
