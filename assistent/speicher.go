package assistent

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/mind-vm/thinkit/agentloop"

	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
)

//go:embed migrationen/*.sql
var migrationen embed.FS

// migrieren legt das Schema assistent in der Datenbank der App an.
func migrieren(ctx context.Context, pool *pgxpool.Pool) error {
	if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS assistent"); err != nil {
		return err
	}
	sub, err := fs.Sub(migrationen, "migrationen")
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub, goose.WithTableName("assistent.goose_db_version"))
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

// gespraechFuer legt ein neues Gespräch an oder prüft, dass das genannte der Person gehört.
func (d *Dienst) gespraechFuer(ctx context.Context, wer string, g *v1.Conversation) (uuid.UUID, error) {
	var id uuid.UUID
	if g.Id == "" {
		err := d.Pool.QueryRow(ctx, "INSERT INTO assistent.gespraech (person, titel) VALUES ($1, $2) RETURNING id", wer, g.Title).Scan(&id)
		g.Id = id.String()
		return id, err
	}
	id, err := nummer(g.Id)
	if err != nil {
		return id, err
	}
	err = d.Pool.QueryRow(ctx, "SELECT titel FROM assistent.gespraech WHERE id = $1 AND person = $2", id, wer).Scan(&g.Title)
	if errors.Is(err, pgx.ErrNoRows) {
		err = errUnbekannt
	}
	return id, err
}

func (d *Dienst) sichere(ctx context.Context, id uuid.UUID, t *v1.Turn, tokens int64) error {
	b, err := json.Marshal(append([]*v1.Block{}, t.Blocks...))
	if err != nil {
		return err
	}
	a, err := json.Marshal(append([]*v1.Call{}, t.Calls...))
	if err != nil {
		return err
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		var rid uuid.UUID
		var wann time.Time
		if err := tx.QueryRow(ctx, "INSERT INTO assistent.runde (gespraech, frage, antwort, fehler, bloecke, aufrufe, dauer_ms, tokens) VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id, angelegt",
			id, t.Question, t.Answer, t.Error, b, a, t.DurationMs, tokens).Scan(&rid, &wann); err != nil {
			return err
		}
		t.Id, t.TimeMs = rid.String(), wann.UnixMilli()
		_, err := tx.Exec(ctx, "UPDATE assistent.gespraech SET geaendert = now() WHERE id = $1", id)
		return err
	})
}

func (d *Dienst) gespraeche(ctx context.Context, wer string) (*v1.ListConversationsResponse, error) {
	z, err := d.Pool.Query(ctx, "SELECT id::text, titel, geaendert FROM assistent.gespraech WHERE person = $1 ORDER BY geaendert DESC LIMIT 100", wer)
	if err != nil {
		return nil, err
	}
	out := &v1.ListConversationsResponse{}
	var id, titel string
	var wann time.Time
	_, err = pgx.ForEachRow(z, []any{&id, &titel, &wann}, func() error {
		out.Conversations = append(out.Conversations, &v1.Conversation{Id: id, Title: titel, TimeMs: wann.UnixMilli()})
		return nil
	})
	return out, err
}

func (d *Dienst) lesen(ctx context.Context, wer, gid string) (*v1.GetConversationResponse, error) {
	g := &v1.Conversation{Id: gid}
	if gid == "" {
		return nil, errUnbekannt
	}
	id, err := d.gespraechFuer(ctx, wer, g)
	if err != nil {
		return nil, err
	}
	z, err := d.Pool.Query(ctx, "SELECT id::text, frage, antwort, fehler, bloecke, aufrufe, dauer_ms, angelegt FROM assistent.runde WHERE gespraech = $1 ORDER BY angelegt", id)
	if err != nil {
		return nil, err
	}
	out := &v1.GetConversationResponse{Conversation: g}
	var b, a []byte
	var wann time.Time
	t := v1.Turn{}
	_, err = pgx.ForEachRow(z, []any{&t.Id, &t.Question, &t.Answer, &t.Error, &b, &a, &t.DurationMs, &wann}, func() error {
		x := &v1.Turn{Id: t.Id, Question: t.Question, Answer: t.Answer, Error: t.Error, DurationMs: t.DurationMs, TimeMs: wann.UnixMilli()}
		out.Turns = append(out.Turns, x)
		return errors.Join(json.Unmarshal(b, &x.Blocks), json.Unmarshal(a, &x.Calls))
	})
	return out, err
}

func (d *Dienst) loeschen(ctx context.Context, wer, gid string) error {
	id, err := nummer(gid)
	if err != nil {
		return err
	}
	t, err := d.Pool.Exec(ctx, "DELETE FROM assistent.gespraech WHERE id = $1 AND person = $2", id, wer)
	if err == nil && t.RowsAffected() == 0 {
		return errUnbekannt
	}
	return err
}

// Aufraeumen löscht Gespräche nach 90 Tagen, bis ctx endet.
func (d *Dienst) Aufraeumen(ctx context.Context) {
	for {
		if _, err := d.Pool.Exec(ctx, "DELETE FROM assistent.gespraech WHERE geaendert < $1", time.Now().Add(-aufbewahrung)); err != nil && ctx.Err() == nil {
			d.Log.WarnContext(ctx, "abgelaufene Gespräche nicht gelöscht", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(24 * time.Hour):
		}
	}
}

// verlauf ist der Speicher des Agenten. Die ID der Sitzung ist die des Gesprächs; wem es gehört, ist schon geprüft.
type verlauf struct{ pool *pgxpool.Pool }

func (v verlauf) Get(ctx context.Context, id string) (agentloop.Session, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return agentloop.Session{}, nil
	}
	var z []byte
	err = v.pool.QueryRow(ctx, "SELECT zustand FROM assistent.gespraech WHERE id = $1", u).Scan(&z)
	if errors.Is(err, pgx.ErrNoRows) {
		return agentloop.Session{}, nil
	}
	return agentloop.Session{ID: id, Data: z}, err
}

func (v verlauf) Exists(ctx context.Context, id string) (bool, error) {
	s, err := v.Get(ctx, id)
	return s.ID != "", err
}

func (v verlauf) UpdateData(ctx context.Context, id string, daten json.RawMessage) error {
	u, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	_, err = v.pool.Exec(ctx, "UPDATE assistent.gespraech SET zustand = $2 WHERE id = $1", u, []byte(daten))
	return err
}

func (v verlauf) Finalize(context.Context, string, agentloop.FinalizeSummary) error { return nil }

func (v verlauf) Append(ctx context.Context, s agentloop.RunStep) (seq int64, err error) {
	u, err := uuid.Parse(s.SessionID)
	if err != nil {
		return 0, err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return 0, err
	}
	err = v.pool.QueryRow(ctx, "INSERT INTO assistent.schritt (gespraech, schritt) VALUES ($1, $2) RETURNING seq", u, b).Scan(&seq)
	return seq, err
}

func (v verlauf) LastN(ctx context.Context, id string, n int) ([]agentloop.RunStep, error) {
	u, err := uuid.Parse(id)
	if err != nil {
		return nil, nil // wie Get: unbekannt heißt leer
	}
	if n <= 0 {
		n = math.MaxInt32
	}
	z, err := v.pool.Query(ctx, "SELECT seq, schritt FROM (SELECT seq, schritt FROM assistent.schritt WHERE gespraech = $1 ORDER BY seq DESC LIMIT $2) x ORDER BY seq", u, n)
	if err != nil {
		return nil, err
	}
	var out []agentloop.RunStep
	var seq int64
	var b []byte
	_, err = pgx.ForEachRow(z, []any{&seq, &b}, func() error {
		var s agentloop.RunStep
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s.Seq = seq
		out = append(out, s)
		return nil
	})
	return out, err
}
