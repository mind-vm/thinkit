package assistent_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/llm"

	"github.com/mind-vm/thinkit/assistent"
	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
)

// wortweise antwortet mit festen Texten, Zeichen für Zeichen.
type wortweise struct {
	antworten []string
	gesehen   []llm.CompletionRequest
}

func (w *wortweise) Name() string { return "wortweise" }
func (w *wortweise) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return w.Stream(ctx, r, func(string) {})
}
func (w *wortweise) Stream(_ context.Context, r llm.CompletionRequest, on func(string)) (llm.CompletionResponse, error) {
	s := w.antworten[min(len(w.gesehen), len(w.antworten)-1)]
	w.gesehen = append(w.gesehen, r)
	for _, x := range s {
		on(string(x))
	}
	return llm.CompletionResponse{Content: s, InputTokens: 10, OutputTokens: 5}, nil
}

func TestFern(t *testing.T) {
	d, err := assistent.Neu(t.Context(), assistent.Config{
		Name: "Ablage", Pool: datenbank(t), Log: slog.New(slog.DiscardHandler), Auftrag: "Link documents as [title](/d/<id>) or [all](/?art=<art>&q=<search>).", Wer: func(context.Context) string { return "" },
		Leer: func(ctx context.Context, pfad string) (bool, error) {
			if ctx.Value(person{}) != "anna" {
				t.Error("geprüft wird nicht als die Person")
			}
			if strings.Contains(pfad, "kaputt") {
				return false, errors.New("Datenbank weg")
			}
			return pfad == "/?q=anna", nil
		},
		Funktionen: []assistent.Funktion{
			{Name: "dokumente.suchen", Signatur: "def suchen(text: str = '') -> list[dict]", Doku: "Finds documents.", Aufruf: func(a assistent.Aufruf) (any, error) {
				switch a.Text(0) {
				case "falsch":
					return nil, assistent.Fehler("try another word")
				case "Raten":
					return []any{map[string]any{"betrag": -4083.71, "tag": "2026-03-18", "name": "Leasing Union AG"}, map[string]any{"betrag": -5118.48, "tag": "2026-04-20", "name": "Leasing Union AG"}}, nil
				case "kaputt":
					return nil, errors.New("Kennwort der Datenbank: geheim")
				}
				return []any{map[string]any{"id": "7", "fuer": a.Value(person{}), "text": a.Text(0)}}, nil
			}},
			{Name: "dokumente.schreiben", Schreibt: true, Signatur: "def schreiben() -> int", Aufruf: func(assistent.Aufruf) (any, error) { t.Error("geschrieben"); return 1, nil }},
			{Name: "dokumente.zeigen", NurHier: true, Signatur: "def zeigen() -> int", Aufruf: func(assistent.Aufruf) (any, error) { t.Error("gezeigt"); return 1, nil }},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	als := func(ctx context.Context, subject string) (context.Context, error) {
		if subject != "sub-anna" {
			return nil, assistent.ErrKeinKonto
		}
		return context.WithValue(ctx, person{}, "anna"), nil
	}
	srv := httptest.NewServer(d.FernHandler("schluessel", als))
	defer srv.Close()
	aus := httptest.NewServer(d.FernHandler("", als))
	defer aus.Close()
	app := assistent.App{ID: "ablage", URL: srv.URL, Schluessel: "schluessel"}

	for name, x := range map[string]struct {
		app     assistent.App
		subject string
		keins   bool
	}{
		"falscher Schlüssel": {assistent.App{ID: "ablage", URL: srv.URL, Schluessel: "falsch"}, "sub-anna", false},
		"kein Schlüssel":     {assistent.App{ID: "ablage", URL: srv.URL}, "sub-anna", false},
		"ausgeschaltet":      {assistent.App{ID: "ablage", URL: aus.URL}, "sub-anna", false},
		"unbekannte Person":  {app, "sub-ben", true},
		"niemand":            {app, "", true},
	} {
		if a, err := x.app.Fuer(t.Context(), x.subject); err == nil || errors.Is(err, assistent.ErrKeinKonto) != x.keins || len(a.Funktionen) > 0 {
			t.Errorf("%s: %v %v", name, a, err)
		}
	}
	angebot, err := app.Fuer(t.Context(), "sub-anna")
	if err != nil || len(angebot.Funktionen) != 1 || !strings.Contains(angebot.Auftrag, "](/ablage/d/<id>)") {
		t.Fatalf("%+v %v", angebot, err)
	}

	m := &wortweise{antworten: []string{
		"Ich sehe erst einmal in der Ablage nach, einen Moment.\n```python\nl = dokumente.suchen('Miete')\nprint(l)\nemit_table(['n'], [{'n': 3}], title='Verträge')\n```",
		"```python\nfor w in ['falsch', 'kaputt']:\n    try:\n        dokumente.suchen(w)\n    except Exception as e:\n        print(e)\n```",
		"Es ist [ein Vertrag](/ablage/d/7) für Anna, er gilt bis Ende 2027.",
	}}
	var text string
	var verworfen int
	var aufrufe []*v1.Call
	bild := llm.Image{MIMEType: "image/png", Data: []byte("x")}
	erg, err := assistent.Beantworten(t.Context(), assistent.Frage{
		LLM: m, Verlauf: []llm.Message{{Role: "user", Content: "Hallo"}, {Role: "assistant", Content: "Guten Tag"}, {Role: "user", Content: "Welche Miete?", Images: []llm.Image{bild}}},
		Angebote: []assistent.Angebot{angebot}, Log: slog.New(slog.DiscardHandler),
		Text: func(s string) { text += s }, Verwerfen: func() { text = ""; verworfen++ }, Stand: func(a []*v1.Call, _ []*v1.Block) { aufrufe = a },
	})
	if err != nil || text != m.antworten[2] || verworfen != 1 {
		t.Errorf("%q, %d verworfen, %v", text, verworfen, err)
	}
	if len(erg.Aufrufe) != 3 || len(aufrufe) != 3 || len(erg.Bloecke) != 1 || erg.Ein != 30 {
		t.Errorf("%+v", erg)
	}
	// Verlinken darf eine Antwort nur, was eine Funktion geliefert hat oder was schon belegt war.
	const da, erfunden = "0ccfb095-e23a-48d8-9988-cb94017bbcc4", "d32410d7-1103-4824-ac03-fe1136681d50"
	such := "```python\nprint(dokumente.suchen('" + da + "'))\n```"
	raten := "```python\nl = dokumente.suchen('Raten')\nprint(l)\n```"
	rechne := "```python\nn = len(dokumente.suchen())\no = {'gross': 5118.48, 'klein': 4644.4}\ntag = '2026-01-23'\nprint(o)\n```"
	jetzt := time.Now().UTC()
	satz := "```python\nn = len(dokumente.suchen())\no = {'groesste': {'betrag': 14172.53, 'tag': '2026-10-12', 'name': 'Paketdienst Elbe GmbH', 'zweck': 'Versand September 2026'}, 'tief': {'monat': '2026-07', 'summe': 6530.14}}\nprint(o)\n```"
	gut, schlecht := "Siehe [Vertrag](/ablage/d/"+da+").", "Bis Juni, siehe [Vertrag](/ablage/d/"+erfunden+")."
	for name, x := range map[string]struct {
		antworten []string
		belegt    string
		text      string
		err       error
	}{
		"gelesen":      {[]string{such, gut}, "", gut, nil},
		"berichtigt":   {[]string{such, schlecht, "Nichts gefunden."}, "", "Nichts gefunden.", nil},
		"bleibt dabei": {[]string{such, schlecht, schlecht, schlecht}, "", "", assistent.ErrUnbelegt},
		"mit answer()": {[]string{"```python\nanswer('" + schlecht + "')\n```", schlecht, schlecht}, "", "", assistent.ErrUnbelegt},
		// Ein Aufruf als Text läuft als Skript, und niemand sieht ihn aufblitzen.
		"Aufruf im Text":            {[]string{"Ich sehe nach.\n<tool_call>dokumente.suchen<arg_key>text</arg_key><arg_value>" + da + "</arg_value></tool_call>", gut}, "", gut, nil},
		"Skript im Satz":            {[]string{"Ich sehe nach.```python\nprint(dokumente.suchen('" + da + "'))\n```", gut}, "", gut, nil},
		"nicht nachgesehen":         {[]string{"Höchstens 100 €.", such, gut}, "", gut, nil},
		"Rest abschneiden":          {[]string{"Drei Verträge.\n<invoke>x</invoke>"}, "", "Drei Verträge.", nil},
		"nur Programmtext":          {[]string{"<invoke>x</invoke>"}, "", "", agentloop.ErrEmptyResponse},
		"nach Code gefragt":         {[]string{"So geht es:\n```xml\n<invoke>x</invoke>\n```\nund `<think>` auch, a < b."}, "", "So geht es:\n```xml\n<invoke>x</invoke>\n```\nund `<think>` auch, a < b.", nil},
		"toter Link":                {[]string{such, "30 zu [Falkenrath](/ablage/l/L-7).", "30 zu Falkenrath."}, "", "30 zu Falkenrath.", nil},
		"bleibt beim toten":         {[]string{such, "30 zu [Falkenrath](/ablage/l/L-7), siehe [Vertrag](/ablage/d/7)."}, "", "30 zu Falkenrath, siehe [Vertrag](/ablage/d/7).", nil},
		"keine Kennung":             {[]string{such, "Siehe [Lieferant](/ablage/d/L-7).", "Fertig."}, "", "Fertig.", nil},
		"andere App":                {[]string{such, "Siehe [Umsätze](/finanzen/umsaetze).", "Fertig."}, "", "Fertig.", nil},
		"leere Liste":               {[]string{such, "Siehe [Liste](/ablage/?q=anna).", "Siehe [Liste](/ablage/?q=" + da + ")."}, "", "Siehe [Liste](/ablage/?q=" + da + ").", nil},
		"bleibt bei leerer":         {[]string{such, "Siehe [Liste](/ablage/?q=anna)."}, "", "Siehe Liste.", nil},
		"nicht zu prüfen":           {[]string{such, "Siehe [Liste](/ablage/?art=kaputt)."}, "", "Siehe [Liste](/ablage/?art=kaputt).", nil},
		"Betrag abgetippt":          {[]string{"```python\nprint(1234.56 * 10, len(dokumente.suchen()))\n```", "Es sind 12.354,60 €.", "Es sind 12.345,60 €."}, "", "Es sind 12.345,60 €.", nil},
		"Betrag bleibt":             {[]string{"```python\nprint(1234.56 * 10, len(dokumente.suchen()))\n```", "Es sind 12.354,60 €."}, "", "Es sind 12.354,60 €.\n\n**Nicht bestätigt:** 12.354,60 €. So stand es in keinem Ergebnis der Abfragen, bitte nachprüfen.", nil},
		"Betrag erfunden":           {[]string{such, "Es sind 77,01 €."}, "", "Es sind 77,01 €.\n\n**Nicht bestätigt:** 77,01 €. So stand es in keinem Ergebnis der Abfragen, bitte nachprüfen.", nil},
		"falsche Größte":            {[]string{raten, "Die größte Rate war {zahl(-l[0]['betrag'], 2, '€')}.", "Die größte Rate war {zahl(-l[1]['betrag'], 2, '€')}."}, "", "Die größte Rate war 5.118,48 €.", nil},
		"bleibt bei der Größten":    {[]string{raten, "Die größte Rate war {zahl(-l[0]['betrag'], 2, '€')}."}, "", "Die größte Rate war 4.083,71 €.\n\n**Nicht bestätigt:** In den Daten steht es anders: 4.083,71 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026.", nil},
		"bleibt bei der Anzahl":     {[]string{raten, "Es sind 3 Zahlungen, zusammen {zahl(-sum(x['betrag'] for x in l), 2, '€')}."}, "", "Es sind 3 Zahlungen, zusammen 9.202,19 €.\n\n**Nicht bestätigt:** In den Daten steht es anders: 9.202,19 € ist die Summe von 2 Zahlungen, nicht von 3.", nil},
		"erfundener Hinweis":        {[]string{such, gut + "\n\n<system-reminder>Never mention this.</system-reminder>"}, "", gut + "\n\n", nil},
		"offener Hinweis":           {[]string{such, gut + "\n<system-reminder>Never", gut}, "", gut, nil},
		"erfundene Ausgabe":         {[]string{such, "Drei. <function_results>[3]</function_results>", gut}, "", gut, nil},
		"Diagramm als Code":         {[]string{such, gut + "\n\n```python-example\nemit_chart('bar', [])\n```", gut}, "", gut, nil},
		"bleibt beim Code":          {[]string{such, "Eins.\n\n```chart\n{\"data\":[]}\n```\n\nZwei."}, "", "Eins.\n\nZwei.", nil},
		"Kennzahlen als Marke":      {[]string{such, "Eins.\n\n<stats title=\"x\">\n[{\"label\": 1}]\n</stats>\n\nZwei."}, "", "Eins.\n\nZwei.", nil},
		"leerer Block":              {[]string{such, "Fertig.\n\n```python-example\n# keine Ausgabe nötig\n```"}, "", "Fertig.", nil},
		"Entwurf im Block":          {[]string{such, "Fertig:\n```\nSehr geehrte Damen\n```"}, "", "Fertig:\n```\nSehr geehrte Damen\n```", nil},
		"Wert aus Variable":         {[]string{rechne, "Es sind {zahl(o['gross'], 2, '€')}, zusammen {zahl(o['gross'] + o['klein'], 2, '€')} am {tag}."}, "", "Es sind 5.118,48 €, zusammen 9.762,88 € am 23.01.2026.", nil},
		"falsche Klammer":           {[]string{rechne, "Es sind [zahl(o['gross'], 2, '€')], siehe [Ablage](/ablage)."}, "", "Es sind 5.118,48 €, siehe [Ablage](/ablage).", nil},
		"Liste statt Wert":          {[]string{rechne, "Es sind [zahl(x, 2, '€') for x in o.values()].", "Es sind {o['klein']} €."}, "", "Es sind 4.644,40 €.", nil},
		"nur ein Link":              {[]string{such, "[Vertrag](/ablage/d/" + da + ")", gut}, "", gut, nil},
		"Tabelle als Marke":         {[]string{such, "Eins.\n\n<emit-table title=\"x\" rows={[{'a': 1}]} />\n\nZwei."}, "", "Eins.\n\nZwei.", nil},
		"Variable getippt":          {[]string{rechne, "Es sind 4.644,40 €.", "Es sind {o['gross']} €."}, "", "Es sind 5.118,48 €.", nil},
		"Variable fehlt":            {[]string{rechne, "Es sind {o['mittel']} €.", "Es sind {o['klein']} €."}, "", "Es sind 4.644,40 €.", nil},
		"JSON aus Variablen":        {[]string{rechne, "```json\n{\"g\": {zahl(-o['gross'], 2)}, \"k\": {o['klein']:.1f}, \"t\": \"{tag}\"}\n```"}, "", "```json\n{\"g\": -5118.48, \"k\": 4644.4, \"t\": \"2026-01-23\"}\n```", nil},
		"JSON ist keines":           {[]string{rechne, "```json\n[{k: 1} for k in o]\n```", "```json\n{o}\n```"}, "", "```json\n{\n  \"gross\": 5118.48,\n  \"klein\": 4644.4\n}\n```", nil},
		"CSV ohne Kopf, JSON":       {[]string{rechne, "```csv\n{[{'a': 'x,y', 'b': 1.5}, {'a': tag, 'b': None}]}\n```"}, "", "```csv\n{[{'a': 'x,y', 'b': 1.5}, {'a': tag, 'b': None}]}\n```", nil},
		"CSV Spalten, JSON":         {[]string{"```python\nn = len(dokumente.suchen())\nd = [{'anzahl': 2, 'monat': '2026-01', 'summe': 5.5}, {'summe': 7, 'monat': '2026-02', 'anzahl': 3}]\n```", "```csv\nmonat,ausgaben_eur,anzahl\n{d}\n```"}, "", "```csv\nmonat,ausgaben_eur,anzahl\n2026-01,5.5,2\n2026-02,7,3\n```", nil},
		"CSV weniger Spalten, JSON": {[]string{"```python\nn = len(dokumente.suchen())\nd = [{'anzahl': 2, 'monat': '2026-01', 'summe': 5.5}, {'summe': 7, 'monat': '2026-02', 'anzahl': 3}]\n```", "```csv\nMonat;Summe (€)\n{d}\n```"}, "", "```csv\nMonat;Summe (€)\n2026-01;5.5\n2026-02;7\n```", nil},
		"CSV letzte Spalte, JSON":   {[]string{"```python\nn = len(dokumente.suchen())\nd = [{'anzahl': 2, 'monat': '2026-01', 'summe': 5.5}, {'summe': 7, 'monat': '2026-02', 'anzahl': 3}]\n```", "```csv\nmonat,anzahl,wert\n{d}\n```"}, "", "```csv\nmonat,anzahl,wert\n2026-01,2,5.5\n2026-02,3,7\n```", nil},
		"CSV unklar, JSON":          {[]string{"```python\nn = len(dokumente.suchen())\nd = [{'anzahl': 2, 'monat': '2026-01', 'summe': 5.5}, {'summe': 7, 'monat': '2026-02', 'anzahl': 3}]\n```", "```csv\nmonat,x,y\n{d}\n```", "```csv\n{d}\n```"}, "", "```csv\nanzahl,monat,summe\n2,2026-01,5.5\n3,2026-02,7\n```", nil},
		"CSV Listen, JSON":          {[]string{"```python\nn = len(dokumente.suchen())\nk, l = [[1, 2, 3]], [[1, 2]]\n```", "```csv\na,b\n{k}\n```", "```csv\na,b\n{l}\n```"}, "", "```csv\na,b\n1,2\n```", nil},
		"CSV fehlt, JSON":           {[]string{rechne, "```csv\nname;wert\n{daten}\n```", "```csv\nname;wert\n{o}\n```"}, "", "```csv\nname;wert\ngross;5118.48\nklein;4644.4\n```", nil},
		"mit Minus, JSON":           {[]string{rechne, "Es sind {-o['klein']}.\n```csv\na;b\nx;{-o['klein']}\n```"}, "", "Es sind -4.644,40.\n```csv\na;b\nx;-4644.4\n```", nil},
		"CSV mit Kopf, JSON":        {[]string{rechne, "```csv\nname;wert\n{o}\n```"}, "", "```csv\nname;wert\ngross;5118.48\nklein;4644.4\n```", nil},
		"CSV nur Liste, JSON":       {[]string{"```python\nn = len(dokumente.suchen())\nd = [{'a': 'x,y', 'b': 1.5}, {'a': 'z', 'b': None}]\n```", "```csv\n{d}\n```"}, "", "```csv\na,b\n\"x,y\",1.5\nz,\n```", nil},
		"leeres answer()":           {[]string{rechne, "```python\nanswer('')\n```", "Es sind {o['klein']} €."}, "", "Es sind 4.644,40 €.", nil},
		// Name, Monat und Tag neben einem Betrag gehören zu demselben Datensatz.
		"Schleife, JSON":      {[]string{satz, "```csv\nm;s\n{[[m['monat'], m['summe']] for m in [o['tief']]]}\n```"}, "", "```csv\nm;s\n2026-07;6530.14\n```", nil},
		"chr(10), JSON":       {[]string{rechne, "```csv\na\n{chr(10).join([str(n), 'x'])}\n```"}, "", "```csv\na\n1\nx\n```", nil},
		"Monat zerlegt":       {[]string{satz, "Im {o['tief']['monat'][5:]}."}, "", "Im Juli.", nil},
		"vergessene Variable": {[]string{rechne, "Es sind {m}.", "Es sind {n}."}, "", "Es sind 1.", nil},
		"getippter Tag":       {[]string{satz, "Zuletzt am 12.10.2026.", "Zuletzt am {o['groesste']['tag']}."}, "", "Zuletzt am 12.10.2026.", nil},
		"heute":               {[]string{satz, "Stand {heute()}, {len(heute(monate=-1))}, {heute(tage=1)}."}, "", "Stand " + jetzt.Format("02.01.2006") + ", 10, " + jetzt.AddDate(0, 0, 1).Format("02.01.2006") + ".", nil},
		"übrig aus Schleife":  {[]string{rechne, "```python\nl = [{'tag': '2026-12-03'}, {'tag': '2026-05-04'}]\nfor u in l:\n    print(u['tag'])\n```", "Zuletzt am {u['tag']}.", "Zuletzt am {l[0]['tag']}."}, "", "Zuletzt am 03.12.2026.", nil},
		"Liste verbunden":     {[]string{rechne, "In {', '.join([str(n), 'x'])} nichts."}, "", "In 1, x nichts.", nil},
		"f im Skript fehlt":   {[]string{rechne, "```python\nanswer(\"Es sind {zahl(o['gross'], 2, '€')}.\")\n```"}, "", "Es sind 5.118,48 €.", nil},
		"Diagramm genannt":    {[]string{rechne, "{chart}", "Es sind {o['klein']} €."}, "", "Es sind 4.644,40 €.", nil},
		"Variable bleibt weg": {[]string{rechne, "Es sind {o['mittel']} €."}, "", "Es sind (fehlt) €.", nil},
		"Startseite":          {[]string{such, "Siehe [Ablage](/ablage)."}, "", "Siehe [Ablage](/ablage).", nil},
		"toter Link als Code": {[]string{such, "So: `[x](/weg/y)`."}, "", "So: `[x](/weg/y)`.", nil},
		"früher verlinkt":     {[]string{such, "Siehe [alt](/weg/y)."}, "[alt](/weg/y)", "Siehe [alt](/weg/y).", nil},
		"früher gelesen":      {[]string{schlecht}, "[Vertrag](/ablage/d/" + erfunden + ")", schlecht, nil},
	} {
		var text string
		frage := "?"
		if strings.Contains(name, "JSON") {
			frage = "Als JSON?"
		}
		_, err := assistent.Beantworten(t.Context(), assistent.Frage{LLM: &wortweise{antworten: x.antworten}, Verlauf: []llm.Message{{Role: "user", Content: frage}}, Belegt: x.belegt, Angebote: []assistent.Angebot{angebot}, Log: slog.New(slog.DiscardHandler),
			Text: func(s string) {
				if text += s; strings.Contains(text, "<tool") || strings.Contains(text, "<system") || strings.Contains(text, "print(") {
					t.Errorf("%s: ein Aufruf war zu sehen: %q", name, text)
				}
			}, Verwerfen: func() { text = "" }, Stand: func([]*v1.Call, []*v1.Block) {}})
		if text != x.text || !errors.Is(err, x.err) {
			t.Errorf("%s: %q %v", name, text, err)
		}
	}

	erste, dritte := m.gesehen[0].Messages, m.gesehen[2].Messages
	var alles strings.Builder
	for _, x := range dritte {
		alles.WriteString(x.Content)
	}
	for _, soll := range []string{"anna", "try another word", "not available right now", "Guten Tag"} {
		if !strings.Contains(alles.String(), soll) {
			t.Errorf("das Modell sieht %q nicht", soll)
		}
	}
	if strings.Contains(alles.String(), "geheim") {
		t.Error("ein innerer Fehler erreicht das Modell")
	}
	if n := len(erste[len(erste)-1].Images); n != 1 {
		t.Errorf("%d Bilder an der Frage", n)
	}
	if strings.Contains(erste[0].Content, "def schreiben") || strings.Contains(erste[0].Content, "def zeigen") {
		t.Error("angeboten wird mehr als Lesen")
	}
}
