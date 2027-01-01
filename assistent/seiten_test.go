package assistent

import (
	"strings"
	"testing"
)

func TestSeiten(t *testing.T) {
	s := seitenAus([]Angebot{
		{App: App{ID: "ablage"}, Auftrag: "[<title>](/ablage/d/<id>), [<name>](/ablage/?bezug=<art>&nummer=<nummer>), [<name>](/ablage/?art=<art>) and [<name>](/ablage/)."},
		{App: App{ID: "finanzen"}, Auftrag: "[text](/finanzen/umsaetze?kategorie=<id>&monat=<YYYY-MM>&q=<search>), [text](/finanzen/umsaetze?kategorie=offen&q=<search>) and [text](/finanzen/ergebnis)."},
	})
	da := ergebnisse{argumente: `{"text":"DE20 FALK"}`, text: `{"id":"7","art":"lieferant","nummer":"L-010","name":"Müller & Söhne"}["wareneinkauf"][{"nummer":12,"zweck":"Miete GmbH \"Süd\"","betrag":-1234.5}]`}
	da.klein = func() string { return strings.ToLower(da.text) }
	for pfad, will := range map[string]bool{
		"/ablage": true, "/ablage/": true, "/ablage/d/7": true, "/ablage/d/7#miete": true, "/ablage/d/8": false, "/ablage/d/": false, "/ablage/d/<id>": false,
		"/ablage/d/?verweis=7": false, "/ablage/ordner/lieferant": false, "/ablage/d/7/weiter": false, "/d/7": false, "/": false,
		"/ablage/?bezug=lieferant&nummer=L-010": true, "/ablage?bezug=lieferant&nummer=L-010": true, "/ablage/?bezug=lieferant": true, "/ablage/?art=lieferant": true,
		"/ablage/?bezug=lieferant&nummer=12": true, "/ablage/?bezug=lieferant&nummer=L-999": false, "/ablage/?bezug=kunde&nummer=L-010": false,
		"/ablage/?verweis=lieferant": false, "/ablage/?bezug=art": false, "/ablage/?bezug=lieferant&nummer=": true, "/ablage/?quatsch=": true, "/finanzen/umsaetze?q=": true, "/ablage/?bezug=lieferant&nummer=%zz": false,
		"/finanzen/umsaetze?monat=2026-11": true, "/finanzen/umsaetze?monat=2026-11-01": false, "/finanzen/umsaetze?monat=November": false, "/finanzen/umsaetze?kategorie=wareneinkauf&q=M%C3%BCller": true, "/finanzen/umsaetze?kategorie=erfunden": false, "/finanzen/umsaetze?kategorie=offen&q=M%C3%BCller%20%26%20s%C3%B6hne": true, "/finanzen/umsaetze?kategorie=&q=miete": true,
		"/finanzen/umsaetze?q=DE20%20FALK": false, "/finanzen/umsaetze?q=M%C3%BCller%20Miete": false, "/finanzen/umsaetze?q=MÃ%BCller": false, "/finanzen/umsaetze?q=%22S%C3%BCd%22": true, "/finanzen/umsaetze?q=1.234,50": true, "/finanzen/umsaetze?q=9.234,50": false,
		"/finanzen/umsaetze?lieferant=7": false, "/ablage/?art=alle": false, "/ablage/?art=": true, "/finanzen/ergebnis?x=1": false, "/finanzen/umsaetze": true, "/finanzen/ergebnis": true, "/finanzen/regeln": false,
	} {
		if s.kennt(pfad, da) != will {
			t.Errorf("%s: will %v", pfad, will)
		}
	}
	// Später im Gespräch fehlt, was früher gelesen wurde. Falsch kodiert bleibt falsch.
	da = ergebnisse{unvollstaendig: true}
	if !s.kennt("/finanzen/umsaetze?q=Falkenrath", da) || s.kennt("/finanzen/umsaetze?q=Schwei%C3%9Ftechnik%9F", da) {
		t.Error("später im Gespräch")
	}
}

func TestQuote(t *testing.T) {
	v, err := quote.Aufruf(Aufruf{args: []any{"Müller & Söhne/Ä+ß"}})
	if err != nil || v != "M%C3%BCller%20%26%20S%C3%B6hne%2F%C3%84%2B%C3%9F" {
		t.Error(v, err)
	}
}
