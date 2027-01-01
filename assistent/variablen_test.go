package assistent

import (
	"github.com/mind-vm/thinkit/sandbox"
	"slices"
	"strings"
	"testing"
	"time"
)

// probeVariablen kennt Werte, ohne einen Interpreter zu brauchen.
func probeVariablen(werte map[string]string) *variablen {
	v := &variablen{namen: map[string]bool{"o": true, "summe": true}, werte: werte, fehler: map[string]string{}, zu: true}
	return v
}

func TestEinsatz(t *testing.T) {
	werte := map[string]string{"zahl(o['a'], 2, '€')": "1.234,50 €", "summe": "7", "o['{']": "x", "```zahl(o['a'], 2, '€')": "1234.5", "```summe": "7", "```o['tag']": `"2026-01-23"`, "```o": "{\n  \"a\": 1\n}", "```zeilen(o['tag'], \";\", \"Tag;Summe\")": `"2026-01-23"`, "```zeilen(summe, \";\", \"\")": "7", "sum(x for x in {1, 2})": "3"}
	for text, will := range map[string]string{
		"Es sind {zahl(o['a'], 2, '€')} in {summe} Posten.": "Es sind 1.234,50 € in 7 Posten.",
		"**{summe}** | {summe} |\n{summe}":                  "**7** | 7 |\n7",
		"{o['{']} und {sum(x for x in {1, 2})}":             "x und 3",
		"Vorlage {Name}, Menge {1, 2} und {":                "Vorlage {Name}, Menge {1, 2} und {",
		"`{summe}` und {summe}":                             "`{summe}` und 7",
		"```json\n{\"a\": {zahl(o['a'], 2, '€')}, \"t\": {o['tag']}, \"u\": \"ab {o['tag']}\"}\n```\n{summe}": "```json\n{\"a\": 1234.5, \"t\": \"2026-01-23\", \"u\": \"ab 2026-01-23\"}\n```\n7",
		"```json\n{o}\n```": "```json\n{\n  \"a\": 1\n}\n```",
		"```json\n[{o['weg']}, {monat}, {\"b\": 1}]\n```": "```json\n[null, null, {\"b\": 1}]\n```",
		"```csv\nTag;Summe\n{o['tag']};{summe}\n```":      "```csv\nTag;Summe\n2026-01-23;7\n```",
		"```python-example\nf\"{summe}\"\n```\n{summe}":   "```python-example\nf\"{summe}\"\n```\n7",
		"```\n{summe} {o['weg']}\n```":                    "```\n7 {o['weg']}\n```",
		"```{summe}``` und {summe}":                       "```{summe}``` und 7",
		"Der Verlauf: {chart}\n{Tabelle_1}":               "Der Verlauf: \n",
		"{o['weg']}":                                      "(fehlt)",
		"offen {o['a'":                                    "offen (fehlt)",
		"Zweck „{o['a}“, auf dem Konto\n{summe}":          "Zweck „(fehlt)“, auf dem Konto\n7",
		"am {o['a']['tag'][-8:] war es\n{summe}":          "am (fehlt) war es\n7",
		"{zahl(o['a'], 2, '€' im Jahr, {summe} Posten\n":  "(fehlt)7 Posten\n",
		"zusammen [zahl(o['a'], 2, '€')].":                "zusammen 1.234,50 €.",
		"[zahl(o['a'], 2, '€')](/u?q=x) in {summe}":       "[1.234,50 €](/u?q=x) in 7",
		"[zahl(o['weg'], 2)] [za] [z](/a) [summe] [":      "(fehlt) [za] [z](/a) [summe] [",
		"`[zahl(o['a'], 2, '€')]` [zahl(offen":            "`[zahl(o['a'], 2, '€')]` [zahl(offen",
		"Menge {a, b und {Name (kurz)\n":                  "Menge {a, b und {Name (kurz)\n",
	} {
		// Am Stück und Zeichen für Zeichen muss dasselbe herauskommen.
		v := probeVariablen(werte)
		v.sb = leereSandbox
		am, _ := v.einsetzen(t.Context(), text, fehltHier)
		e := &einsatz{v: v, ctx: t.Context(), statt: fehltHier}
		var strom strings.Builder
		for _, r := range text {
			strom.WriteString(e.dazu(string(r), false))
			if strings.Contains(strom.String(), "o[") && !strings.Contains(will, "o[") {
				t.Errorf("%q: ein Ausdruck war zu sehen", text)
			}
		}
		strom.WriteString(e.dazu("", true))
		if am != will || strom.String() != will {
			t.Errorf("%q:\n %q\n %q, will\n %q", text, am, strom.String(), will)
		}
	}
	v := probeVariablen(werte)
	v.sb = leereSandbox
	_, e := v.einsetzen(t.Context(), "{summe} und {o['weg']} und 5,00 €", "")
	if !strings.Contains(e.hinweis(), "{o['weg']} (the task is over)") || strings.Contains(e.nackt.String(), "summe") || !strings.Contains(e.nackt.String(), "5,00 €") {
		t.Error(e.hinweis(), e.nackt.String())
	}
}

// Ein Name wie {chart} geht zurück, eine Vorlage nicht.
func TestBlockname(t *testing.T) {
	for text, zurueck := range map[string]bool{"{chart}": true, "{emit_table}": true, "{stats_1}": true, "{stats:total}": true, "{chart: Kosten je Monat}": true, "Hallo {Name}": false, "Es sind {n}": true, "war {'monat': 1}": true, "`{n}`": false, "{summe}": false} {
		v := probeVariablen(map[string]string{"summe": "7"})
		v.sb = leereSandbox
		if _, e := v.einsetzen(t.Context(), text, ""); (e.hinweis() != "") != zurueck {
			t.Errorf("%s: %q", text, e.hinweis())
		}
	}
}

func TestGelesen(t *testing.T) {
	for s, will := range map[string]string{
		`76732.83`: "76.732,83", `29155`: "29.155", `2026`: "2026", `-18.9`: "-18,90", `"2026-01-23"`: "23.01.2026", `"a\n b"`: "a b", `12`: "12", `[1]`: "", `null`: "", `true`: "",
	} {
		if ist, err := gelesen(s); ist != will || (err != nil) != (will == "") {
			t.Errorf("%s: %q %v", s, ist, err)
		}
	}
}

func TestTage(t *testing.T) {
	for text, will := range map[string]string{
		"vom 2026-01-23 bis **2026-11-27**.":                          "vom 23.01.2026 bis **27.11.2026**.",
		"**Teuerster Monat:** 2026-10 mit 5 € (2026-07), 2026-08":     "**Teuerster Monat:** Oktober 2026 mit 5 € (Juli 2026), August 2026",
		"Zweck: 2026-10, RE 2026-10, [x](/u?monat=2026-10)":           "Zweck: 2026-10, RE 2026-10, [x](/u?monat=2026-10)",
		"im 2026-10, niedrigster Monat war 2026-01.":                  "im Oktober 2026, niedrigster Monat war Januar 2026.",
		"Rechnung RE 2026-10 und 2026-13, `im 2026-10`":               "Rechnung RE 2026-10 und 2026-13, `im 2026-10`",
		"am 2026-03-03.2026":                                          "am 2026-03-03.2026",
		"[x](/umsaetze?q=2026-01-23), RE-2026-01-23 und `2026-01-23`": "[x](/umsaetze?q=2026-01-23), RE-2026-01-23 und `2026-01-23`",
	} {
		if ist := lesbar(text); ist != will {
			t.Errorf("%q: %q", text, ist)
		}
	}
}

func TestGetippt(t *testing.T) {
	neu := func(gebaut bool, skript string) *belege {
		b := &belege{betraege: true, gebaut: gebaut, gefragt: "Stimmen 1.200,50 €?"}
		b.text.WriteString(`[{"summe":4644.4,"groesste":5118.48}]`)
		b.wortlaut.WriteString("Miete 24.500,00 EUR")
		b.skript(skript)
		return b
	}
	for nackt, will := range map[string][]string{
		"4.644,40 € und 4.644,40 €":     {"4.644,40 €"},
		"1.200,50 € und 24.500,00 €":    nil,
		"rund 5.000 € und 12 Zahlungen": nil,
	} {
		if ist := neu(false, "").abgetippte("", nackt, nil); !slices.Equal(ist, will) {
			t.Errorf("%s: %v", nackt, ist)
		}
	}
	for skript, will := range map[string][]string{
		"g = 4644.40\nanswer(f'{zahl(g)}')":     {"4.644,40 €"},
		"answer('Die größte war 4.644,40 €')":   {"4.644,40 €"},
		"answer(f\"{zahl(o['groesste'], 2)}\")": nil,
		"x = round(o['a'] * 1.19, 2)":           nil,
	} {
		if ist := neu(true, skript).abgetippte("Es waren 4.644,40 €.", "", nil); !slices.Equal(ist, will) {
			t.Errorf("%s: %v", skript, ist)
		}
	}
	for nackt, will := range map[string][]string{
		"am 10.03.2026 und am 2.4.2026":                   {"10.03.2026", "02.04.2026"},
		"vom 01.01. bis 31.12.2026":                       nil,
		"am 5. Mai 2026, laut Vertrag":                    nil,
		"heute, " + time.Now().UTC().Format("02.01.2006"): nil,
		"am 17.02.2026":                                   {"17.02.2026"}, // steht nur in einem Feld
	} {
		b := neu(false, "")
		b.wortlaut.WriteString("\nKündigung am 05.05.2026 möglich\n2026-02-17\n")
		if ist := b.abgetippte("", nackt, nil); !slices.Equal(ist, will) {
			t.Errorf("%s: %v", nackt, ist)
		}
	}
	// Verbessert ist verbessert, und ein Umweg über eine Variable bleibt einer.
	for name, x := range map[string]struct {
		skripte []string
		getippt bool
	}{
		"verbessert":            {[]string{"answer(zahl(4644.40))", "answer(zahl(o['a']))"}, false},
		"neu zugewiesen":        {[]string{"g = 4644.40", "g = o['a']", "answer(zahl(g))"}, false},
		"im selben Skript":      {[]string{"g = 4644.40", "g = o['a']\nanswer(zahl(g))"}, false},
		"andere Variable":       {[]string{"x = 4644.40\ng = o['a']", "answer(zahl(g))"}, false},
		"über eine Variable":    {[]string{"g = 4644.40", "answer(zahl(g))"}, true},
		"über zwei":             {[]string{"g = 4644.40", "h = g", "answer(zahl(h))"}, true},
		"im vorbereiteten Text": {[]string{"antwort = (\n    f'{zahl(4644.40)}'\n)", "answer(antwort)"}, true},
	} {
		b := neu(true, "")
		b.skripte = x.skripte
		if ist := b.abgetippte("Es waren 4.644,40 €.", "", nil); (len(ist) > 0) != x.getippt {
			t.Errorf("%s: %v", name, ist)
		}
	}
	// Auch im Text zählt, woher eine genannte Variable ihren Wert hat.
	for name, x := range map[string]struct{ skript, will string }{
		"gerechnet mit Getipptem":  {"m = 76767.83 / 11", "76767.83"},
		"zugewiesen":               {"m = 4644.40", "4.644,40 €"},
		"gerechnet mit Variablen":  {"m = o['a'] / 11 * 1.19", ""},
		"mit einer Zahl der Frage": {"m = 1200.50 * 12", ""},
		"woanders getippt":         {"n = 76767.83 / 11\nm = o['a']", ""},
	} {
		if ist := neu(false, x.skript).abgetippte("Es waren 4.644,40 €.", "Es waren  .", []string{"zahl(m, 2, '€')"}); strings.Join(ist, " ") != x.will {
			t.Errorf("%s: %v", name, ist)
		}
	}
	b := neu(false, "")
	b.unvollstaendig = true
	if b.abgetippte("", "4.644,40 €", nil) != nil {
		t.Error("später im Gespräch fehlt, was früher geliefert wurde")
	}
	if h := neu(false, "").pruefeGetippt("", "4.644,40 €", nil); !strings.Contains(h, "braces") {
		t.Error(h)
	}
}

var leereSandbox = &sandbox.Sandbox{} // nur, damit es ein Skript gab

func TestHeute(t *testing.T) {
	ruf := func(args ...any) string {
		s, err := heute.Aufruf(Aufruf{Context: t.Context(), args: args})
		if err != nil {
			t.Fatal(err)
		}
		return s.(string)
	}
	h := time.Now().UTC()
	if ruf() != h.Format(time.DateOnly) || ruf(int64(30)) != h.AddDate(0, 0, 30).Format(time.DateOnly) {
		t.Error(ruf(), ruf(int64(30)))
	}
	// Vor einem Monat ist immer im Monat davor, auch am 31.
	if davor := time.Date(h.Year(), h.Month(), 0, 0, 0, 0, 0, time.UTC).Format("2006-01"); ruf(int64(0), int64(-1))[:7] != davor {
		t.Error(ruf(int64(0), int64(-1)), davor)
	}
}

func TestUebrig(t *testing.T) {
	for name, x := range map[string]struct {
		skripte []string
		text    []string // nil: aus einem Skript
		will    string
	}{
		"im Text":           {[]string{"for u in l:\n    print(u)"}, []string{"zahl(u['betrag'], 2)", "u['tag']"}, "u"},
		"zwei Namen":        {[]string{"for k, v in d.items():\n    print(k)"}, []string{"v"}, "v"},
		"neu gesetzt":       {[]string{"for u in l:\n    print(u)", "u = l[0]"}, []string{"u['tag']"}, ""},
		"andere Variable":   {[]string{"for u in l:\n    print(u)"}, []string{"o['u']"}, ""},
		"eigene Schleife":   {[]string{"for u in l:\n    print(u)"}, []string{"sum(u['b'] for u in l)"}, ""},
		"answer danach":     {[]string{"for u in l:\n    print(u)\nanswer(f\"am {u['tag']}\")"}, nil, "u"},
		"answer mit join":   {[]string{"for r in l:\n    print(r)\nanswer(f\"Fünf: \" + ', '.join(f\"{r['name']}\" for r in l))"}, nil, ""},
		"answer aus Teilen": {[]string{"t = ''\nfor u in l:\n    t += f\"{u['tag']} \"\nanswer(t + f\"{len(l)}\")"}, nil, ""},
	} {
		b := &belege{gebaut: x.text == nil, skripte: x.skripte}
		if ist := strings.Join(b.uebrig(x.text), " "); ist != x.will {
			t.Errorf("%s: %q", name, ist)
		}
	}
}
