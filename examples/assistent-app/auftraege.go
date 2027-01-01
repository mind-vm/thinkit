package main

import (
	"context"
	_ "embed"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed schema.sql
var schema string

type Auftrag struct {
	ID     string  `json:"id"`
	Kunde  string  `json:"kunde"`
	Tag    string  `json:"tag"`
	Betrag float64 `json:"betrag"`
	Stand  string  `json:"stand"`
}

var errFehlt = errors.New("diesen Auftrag gibt es nicht")

// Auftraege ist der einzige Weg zu den Daten, für die Oberfläche und für den Assistenten. Jede Abfrage beschränkt auf
// die Person aus dem Kontext. Deshalb kann der Assistent nicht mehr als die Person selbst.
type Auftraege struct{ pool *pgxpool.Pool }

func (a Auftraege) Suchen(ctx context.Context, kunde, stand string) ([]Auftrag, error) {
	rows, err := a.pool.Query(ctx, `SELECT id, kunde, tag, betrag::float8, stand FROM beispiel.auftrag
		WHERE person = $1 AND ($2 = '' OR strpos(lower(kunde), lower($2)) > 0) AND ($3 = '' OR stand = $3)
		ORDER BY tag DESC, id`, wer(ctx), kunde, stand)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x Auftrag, err error) {
		var tag time.Time
		err = r.Scan(&x.ID, &x.Kunde, &tag, &x.Betrag, &x.Stand)
		x.Tag = tag.Format(time.DateOnly)
		return x, err
	})
}

// Setzen ändert den Stand. Auch hier zählt die Person: Ein fremder Auftrag ist einer, den es nicht gibt.
func (a Auftraege) Setzen(ctx context.Context, id, stand string) error {
	t, err := a.pool.Exec(ctx, `UPDATE beispiel.auftrag SET stand = $3 WHERE person = $1 AND id = $2`, wer(ctx), id, stand)
	if err == nil && t.RowsAffected() == 0 {
		return errFehlt
	}
	return err
}
