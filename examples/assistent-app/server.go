package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mind-vm/thinkit/assistent"
)

func neu(ctx context.Context, pool *pgxpool.Pool, m *assistent.Modell, log *slog.Logger, web string) (http.Handler, error) {
	if _, err := pool.Exec(ctx, schema); err != nil {
		return nil, err
	}
	a := Auftraege{pool}
	dienst, err := neuerAssistent(ctx, a, m, log) // legt auch die Tabellen für die Gespräche an
	if err != nil {
		return nil, err
	}
	go dienst.Aufraeumen(ctx)

	mux := http.NewServeMux()
	mux.Handle(dienst.Handler())
	mux.HandleFunc("GET /api/ich", func(w http.ResponseWriter, r *http.Request) {
		antworte(w, map[string]string{"id": wer(r.Context()), "name": personen[wer(r.Context())]}, nil, log)
	})
	mux.HandleFunc("GET /api/auftraege", func(w http.ResponseWriter, r *http.Request) {
		l, err := a.Suchen(r.Context(), "", "")
		antworte(w, append([]Auftrag{}, l...), err, log)
	})
	mux.HandleFunc("PUT /api/auftraege/{id}/stand/{stand}", func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(staende, r.PathValue("stand")) {
			http.Error(w, "unbekannter Stand", http.StatusBadRequest)
			return
		}
		antworte(w, nil, a.Setzen(r.Context(), r.PathValue("id"), r.PathValue("stand")), log)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { seite(w, r, web) })

	s := &sitzungen{wem: map[string]string{}, next: mux}
	mux.HandleFunc("POST /api/anmelden/{person}", s.anmelden)
	return http.NewCrossOriginProtection().Handler(s), nil // fremde Seiten können nichts auslösen
}

func antworte(w http.ResponseWriter, v any, err error, log *slog.Logger) {
	switch {
	case errors.Is(err, errFehlt):
		http.Error(w, err.Error(), http.StatusNotFound)
	case err != nil:
		log.Error("Anfrage gescheitert", "err", err)
		http.Error(w, "das ging nicht", http.StatusInternalServerError)
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
}

// seite liefert die Oberfläche. Pfade wie /auftraege/A-1 löst der Router im Browser auf.
func seite(w http.ResponseWriter, r *http.Request, web string) {
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'")
	if path.Ext(r.URL.Path) != "" {
		http.FileServer(http.Dir(web)).ServeHTTP(w, r)
		return
	}
	index := filepath.Join(web, "index.html")
	if _, err := os.Stat(index); err != nil {
		http.Error(w, "Die Oberfläche ist nicht gebaut: cd web && pnpm install && pnpm build", http.StatusNotFound)
		return
	}
	http.ServeFile(w, r, index)
}
