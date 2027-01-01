package main

import (
	"context"
	"crypto/rand"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mind-vm/thinkit/assistent"
	"github.com/mind-vm/thinkit/assistent/attrappe"
	"github.com/mind-vm/thinkit/assistent/gen/assistent/v1/assistentv1connect"
	"github.com/mind-vm/thinkit/python"
)

func TestMain(m *testing.M) {
	python.WorkerMain()
	os.Exit(m.Run())
}

// datenbank legt eine eigene an. BEISPIEL_TEST_DSN zeigt auf eine, in der man das darf.
func datenbank(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("BEISPIEL_TEST_DSN")
	if dsn == "" {
		t.Skip("BEISPIEL_TEST_DSN fehlt")
	}
	name := "beispiel_test_" + strings.ToLower(rand.Text()[:12])
	verwalte := func(sql string) {
		c, err := pgx.Connect(context.Background(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close(context.Background())
		if _, err := c.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	verwalte("CREATE DATABASE " + name)
	cfg.ConnConfig.Database = name
	p, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close(); verwalte("DROP DATABASE " + name + " WITH (FORCE)") })
	return p
}

type app struct {
	t   *testing.T
	url string
}

func starten(t *testing.T, m *assistent.Modell) app {
	h, err := neu(t.Context(), datenbank(t), m, slog.New(slog.DiscardHandler), "web/dist")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return app{t, srv.URL}
}

// als liefert den Browser einer Person. "" ist niemand.
func (a app) als(person string) *http.Client {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	if person != "" {
		a.ruf(c, "POST", "/api/anmelden/"+person, 204)
	}
	return c
}

func (a app) ruf(c *http.Client, method, pfad string, will int) string {
	a.t.Helper()
	r, _ := http.NewRequest(method, a.url+pfad, nil)
	res, err := c.Do(r)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != will {
		a.t.Errorf("%s %s: %d statt %d: %s", method, pfad, res.StatusCode, will, b)
	}
	return string(b)
}

func (a app) frage(c *http.Client, text string) (attrappe.Ablauf, error) {
	a.t.Helper()
	return attrappe.Frage(a.t, assistentv1connect.NewAssistantServiceClient(c, a.url), "", text, "/")
}

// Wer fragt, sieht über den Assistenten genau das, was er auch sonst sieht, und niemand sieht Fremdes.
func TestRechte(t *testing.T) {
	m := &attrappe.Drehbuch{}
	a := starten(t, m.Modell())
	anna, ben := a.als("anna"), a.als("ben")
	for _, f := range []struct {
		name         string
		c            *http.Client
		skript, will string
	}{
		{"Anna", anna, `answer(str(sorted(o["id"] for o in auftraege.suchen())))`, "['A-1', 'A-2', 'A-3', 'A-4', 'A-5']"},
		{"Ben", ben, `answer(str(sorted(o["id"] for o in auftraege.suchen())))`, "['B-1', 'B-2']"},
		{"gleicher Kunde", ben, `answer(str([o["id"] for o in auftraege.suchen(kunde="hallbach")]))`, "['B-2']"},
		{"kein Muster", ben, `answer(str(len(auftraege.suchen(kunde="%"))))`, "0"},
		{"Stand", anna, `answer(str([o["id"] for o in auftraege.suchen(stand="geliefert")]))`, "['A-3']"},
		{"falscher Stand", anna, "try:\n    auftraege.suchen(stand='weg')\nexcept Exception as e:\n    answer(str(e))", "is unknown"},
		{"fremder Vorschlag", ben, "try:\n    auftraege.vorschlagen('A-4', 'bezahlt')\nexcept Exception as e:\n    answer(str(e))", "no such order"},
		{"Vorschlag ändert nichts", anna, `answer(str(auftraege.vorschlagen("A-4", "geliefert")))`, "{'geaendert': False, 'stand': 'offen'}"},
	} {
		m.Spiele(f.skript)
		x, err := a.frage(f.c, "?")
		if err != nil || !strings.Contains(x.Runde.Answer, f.will) {
			t.Errorf("%s: %+v %v", f.name, x.Runde, err)
		}
	}
	a.ruf(ben, "PUT", "/api/auftraege/A-4/stand/bezahlt", 404)
	if x := a.ruf(a.als(""), "GET", "/api/auftraege", 200); strings.TrimSpace(x) != "[]" {
		t.Errorf("ohne Anmeldung: %s", x)
	}
	if _, err := a.frage(a.als(""), "?"); err == nil {
		t.Error("Fragen ohne Anmeldung")
	}
}

// Der Assistent schlägt vor, ändern kann nur die Person.
func TestVorschlag(t *testing.T) {
	a := starten(t, &assistent.Modell{LLM: ohneModell{}, Name: "ohne-modell"})
	anna := a.als("anna")
	x, err := a.frage(anna, "Wer sind meine größten Kunden?")
	if err != nil || !strings.Contains(x.Runde.Answer, "**Seifert & Co** mit 2.310,00") || !strings.Contains(x.Runde.Answer, "(/auftraege/A-4)") {
		t.Fatalf("%+v %v", x.Runde, err)
	}
	arten := ""
	for _, b := range x.Runde.Blocks {
		arten += b.Type + " "
	}
	if arten != "chart vorschlag " {
		t.Errorf("Blöcke: %s", arten)
	}
	offen := `"id":"A-4","kunde":"Seifert \u0026 Co","tag":"2026-12-03","betrag":2310,"stand":"offen"`
	if l := a.ruf(anna, "GET", "/api/auftraege", 200); !strings.Contains(l, offen) {
		t.Errorf("schon die Frage hat etwas geändert: %s", l)
	}
	a.ruf(anna, "PUT", "/api/auftraege/A-4/stand/geliefert", 204)
	if l := a.ruf(anna, "GET", "/api/auftraege", 200); strings.Contains(l, offen) {
		t.Error("nichts geändert")
	}
}

// Eine fremde Seite kann im Namen der Person nichts auslösen.
func TestFremdeSeite(t *testing.T) {
	a := starten(t, nil)
	r, _ := http.NewRequest("PUT", a.url+"/api/auftraege/A-4/stand/bezahlt", nil)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := a.als("anna").Do(r)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Error(res.Status)
	}
}
