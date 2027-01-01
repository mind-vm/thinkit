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

func TestKaputteVerweise(t *testing.T) {
	b := &belege{seiten: seitenAus([]Angebot{{Auftrag: "[text](/umsaetze?q=<search>), Hilfe: https://hilfe.firma.de/a"}}), gefragt: "Was steht auf https://kunde.de/x?"}
	b.text.WriteString(`[{"name":"Lohmar","url":"https://lohmar.de/r/1","mail":"info@lohmar.de"}]`)
	for text, will := range map[string]string{
		"[Zahlungen ansehen](https://example.invalid)":                                                                "Zahlungen ansehen",
		"[a](https://erfunden.de/seite) und [b](/umsaetze?q=Lohmar)":                                                  "a und [b](/umsaetze?q=Lohmar)",
		"für [Versand und Fracht](%2Fumsaetze%3Fq%3DLohmar) gezahlt":                                                  "für Versand und Fracht gezahlt",
		"hier: [Kosten 2026]([zahlungen](/umsaetze?q=Lohmar)).":                                                       "hier: [Kosten 2026](/umsaetze?q=Lohmar).",
		"[[alle](/umsaetze?q=Lohmar)]([alle](/umsaetze?q=Lohmar)).":                                                   "[alle](/umsaetze?q=Lohmar).",
		"[alle](umsaetze?q=Lohmar), [x](), [y](#)":                                                                    "alle, x, y",
		"Liste:\n\n[Verträge mit Ende bis 31.12.2027]\n\nDas war es.":                                                 "Liste:\n\nVerträge mit Ende bis 31.12.2027\n\nDas war es.",
		"![Bild](https://example.com/b.png)":                                                                          "",
		"[r](https://lohmar.de/r/1) [h](https://hilfe.firma.de/a) [k](https://kunde.de/x) [m](mailto:info@lohmar.de)": "",
		"Nummer [4711] und [a] (siehe oben)":                                                                          "",
		"`[x](https://example.invalid)`":                                                                              "",
		"[c](</umsaetze?q=Lohmar>)":                                                                                   "",
		"[{\"label\": \"Summe\"}]":                                                                                    "",
		"['A-1', 'A-2']":                                                                                              "",
		"[12, 14, 15]":                                                                                                "",
		"[b](/umsaetze?q=Lohmar)":                                                                                     "",
	} {
		if will == "" && !strings.HasPrefix(text, "!") {
			will = text
		}
		if ist := b.ohneTote(text); ist != will {
			t.Errorf("%s:\n %q, will\n %q", text, ist, will)
		}
		if da := len(b.kaputte(ohneCode(text), false)) > 0; da != (will != text) {
			t.Errorf("%s: zurückgewiesen %v", text, da)
		}
	}
	if ist := string(b.bereinigt([]byte(`{"rows":[["[Entwurf]","[x](https://example.invalid)"]]}`))); ist != `{"rows":[["[Entwurf]","x"]]}` {
		t.Error(ist)
	}
	// Später im Gespräch kann eine Adresse von vorhin sein, example.invalid nie.
	b.unvollstaendig = true
	if l := b.kaputte("[a](https://frueher.de/x) [b](https://example.invalid) [c](https://www.example.com/x)", false); len(l) != 2 {
		t.Error(l)
	}
	if l := (&belege{}).kaputte("[a](https://example.invalid)", false); l != nil { // im Web prüft das verweis
		t.Error(l)
	}
}
