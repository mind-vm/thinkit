package main

import (
	"context"
	"crypto/rand"
	"net/http"
	"sync"
)

// Diese Anmeldung ist gespielt: Man wählt, wer man ist, ohne Passwort. Eine echte App ersetzt nur diese Datei. Der Rest
// verlässt sich allein darauf, dass wer() die angemeldete Person liefert.

type schluessel struct{}

// wer ist die Person, die fragt, oder "". Sie kommt aus der Sitzung, nie aus einer Angabe des Browsers oder Modells.
func wer(ctx context.Context) string { p, _ := ctx.Value(schluessel{}).(string); return p }

var personen = map[string]string{"anna": "Anna", "ben": "Ben"}

type sitzungen struct {
	mu   sync.Mutex
	wem  map[string]string
	next http.Handler
}

func (s *sitzungen) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie("sitzung"); err == nil {
		s.mu.Lock()
		p := s.wem[c.Value]
		s.mu.Unlock()
		r = r.WithContext(context.WithValue(r.Context(), schluessel{}, p))
	}
	s.next.ServeHTTP(w, r)
}

func (s *sitzungen) anmelden(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("person")
	if personen[p] == "" {
		http.Error(w, "unbekannt", http.StatusNotFound)
		return
	}
	id := rand.Text()
	s.mu.Lock()
	s.wem[id] = p
	s.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "sitzung", Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(http.StatusNoContent)
}
