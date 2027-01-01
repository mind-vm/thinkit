package assistent

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// seiten sind die Verweise in Apps, die eine Antwort enthalten darf. Jede App beschreibt ihre im Auftrag, etwa
// [<title>](/ablage/d/<id>). Ein Modell erfindet sonst gern weitere, die nirgends hinführen.
type seiten struct {
	apps   []string
	formen []string
}

var intern = regexp.MustCompile(`\]\((/[^)\s]*)`)

func seitenAus(angebote []Angebot) *seiten {
	s := &seiten{}
	for _, a := range angebote {
		s.apps = append(s.apps, a.App.ID)
		for _, m := range intern.FindAllStringSubmatch(a.Auftrag, -1) {
			if !slices.Contains(s.formen, m[1]) {
				s.formen = append(s.formen, m[1])
			}
		}
	}
	return s
}

func (s *seiten) hinweis() string {
	if len(s.formen) == 0 {
		return "There are no links you may use here."
	}
	h := "Only these forms of links exist: " + strings.Join(s.formen, ", ") + "."
	if strings.Contains(h, "<"+suchwort+">") {
		h += " A search word must stand in the data exactly like that, in one piece, and be encoded with quote()."
	}
	return h
}

// teile zerlegt einen Pfad mit seiner Suche, ohne Sprungmarke. Ein Schrägstrich am Ende zählt nicht.
func teile(pfad string) (stuecke []string, suche url.Values) {
	pfad, _, _ = strings.Cut(pfad, "#")
	pfad, frage, _ := strings.Cut(pfad, "?")
	suche, err := url.ParseQuery(frage)
	if err != nil {
		suche = url.Values{"": nil} // passt zu keiner Form
	}
	// Eine leere Angabe ist wie keine, so lesen es auch die Apps.
	maps.DeleteFunc(suche, func(k string, w []string) bool {
		return k != "" && !slices.ContainsFunc(w, func(x string) bool { return x != "" })
	})
	return strings.Split(strings.Trim(pfad, "/"), "/"), suche
}

// platzhalter nennt den Namen in <name>.
func platzhalter(s string) (string, bool) {
	if len(s) > 2 && s[0] == '<' && s[len(s)-1] == '>' {
		return s[1 : len(s)-1], true
	}
	return "", false
}

// suchwort heißt in den Aufträgen, wonach eine Seite ihre Liste durchsucht.
const suchwort = "search"

// geliefert ist, was die Funktionen genannt haben.
type geliefert interface {
	feld(name, wert string) bool  // unter diesem Namen
	passt(name, wert string) bool // irgendwo, oder den Namen gibt es in keinem Ergebnis
}

// kennt sagt, ob es die Seite geben kann.
func (s *seiten) kennt(pfad string, g geliefert) bool {
	ist, suche := teile(pfad)
	if len(ist) == 1 && len(suche) == 0 && slices.Contains(s.apps, ist[0]) {
		return true // die Startseite der App
	}
	return slices.ContainsFunc(s.formen, func(form string) bool {
		soll, erlaubt := teile(form)
		if len(soll) != len(ist) {
			return false
		}
		for i, x := range soll {
			name, platz := platzhalter(x)
			if !platz {
				if x != ist[i] {
					return false
				}
				continue
			}
			if wert, err := url.PathUnescape(ist[i]); err != nil || wert == "" || !g.feld(name, wert) {
				return false
			}
		}
		// Weglassen darf man Angaben, erfinden nicht. Ein Monat steht in keinem Ergebnis, eine Nummer schon.
		for k, werte := range suche {
			name, platz := platzhalter(erlaubt.Get(k))
			if !erlaubt.Has(k) || slices.ContainsFunc(werte, func(w string) bool { return platz && !g.passt(name, w) || !platz && w != erlaubt.Get(k) }) {
				return false
			}
		}
		return true
	})
}

// ergebnisse ist alles, was Funktionen genannt haben, als JSON.
type ergebnisse struct {
	text, argumente string
	klein           func() string // text in Kleinbuchstaben
	// unvollstaendig: Es kam schon vorher etwas, das hier fehlt. Dann zählt nur, dass etwas dasteht.
	unvollstaendig bool
	// streng prüft auch Kennungen. Sonst tut das fehlt.
	streng bool
}

func (e ergebnisse) hat(s string) bool {
	return strings.Contains(e.text, s) || strings.Contains(e.argumente, s)
}

// findet sagt, ob die Suche einer App dieses Wort in den gelesenen Daten fände. Ohne Treffer zeigt die Seite nichts.
func (e ergebnisse) findet(wort string) bool {
	wort = strings.TrimSpace(wort)
	if wort == "" || !utf8.ValidString(wort) { // etwa ein ß, von Hand falsch kodiert
		return false
	}
	if e.unvollstaendig {
		return true
	}
	if betrag.MatchString(wort) { // 1.234,50 steht in den Daten als 1234.5
		zahl := strings.Replace(strings.ReplaceAll(strings.TrimLeft(wort, "-−"), ".", ""), ",", ".", 1)
		if strings.Contains(e.text, strings.TrimSuffix(strings.TrimRight(zahl, "0"), ".")) {
			return true
		}
	}
	gesucht := alsJSON(strings.ToLower(wort))
	return strings.Contains(e.klein(), gesucht[1:len(gesucht)-1])
}

func (e ergebnisse) feld(name, wert string) bool {
	if e.unvollstaendig {
		return wert != ""
	}
	if nurKennung.MatchString(wert) {
		return !e.streng || e.hat(wert)
	}
	feld := `"` + name + `":`
	return e.hat(feld+`"`+wert+`"`) || e.hat(feld+wert+",") || e.hat(feld+wert+"}")
}

func (e ergebnisse) passt(name, wert string) bool {
	if datum.MatchString(name) { // <YYYY-MM> beschreibt die Form selbst
		return ziffer.ReplaceAllString(name, "0") == ziffer.ReplaceAllString(wert, "0")
	}
	if name == suchwort {
		return e.findet(wert)
	}
	if e.unvollstaendig {
		return wert != ""
	}
	if !e.hat(`"` + name + `":`) {
		return true
	}
	// Mit dem Zeichen danach, sonst gälte auch der Name eines Feldes.
	return wert != "" && (e.feld(name, wert) || slices.ContainsFunc([]string{",", "}", "]"}, func(z string) bool { return e.hat(`"` + wert + `"` + z) }))
}

// tot nennt die Verweise, die in keiner App zu einer Seite führen. Ob ein Dokument mit dieser Kennung gelesen wurde,
// prüft fehlt und ist strenger: Dahinter steht eine Behauptung, hier nur ein Klick ins Leere.
func (b *belege) tot(antwort string) []string { return b.suche(antwort, false) }

func (b *belege) suche(antwort string, streng bool) []string {
	if b == nil || b.seiten == nil {
		return nil
	}
	tot := b.unbekannt(antwort, streng)
	var pfade []string
	for _, m := range intern.FindAllStringSubmatch(antwort, -1) {
		if !slices.Contains(tot, m[1]) && !slices.Contains(pfade, m[1]) {
			pfade = append(pfade, m[1])
		}
	}
	b.frageLeer(pfade)
	return append(tot, b.ohneInhalt(pfade)...)
}

// frageLeer lässt die Apps nachsehen, welche Seiten nichts zeigen. Ohne Angaben ist eine Seite nie gemeint, und kann
// eine App nicht antworten, bleibt der Verweis stehen.
func (b *belege) frageLeer(pfade []string) {
	if b.leer == nil {
		return
	}
	b.mu.Lock()
	pfade = slices.DeleteFunc(slices.Clone(pfade), func(p string) bool {
		_, da := b.bekannt[p]
		return da || !strings.Contains(p, "?")
	})
	b.mu.Unlock()
	if len(pfade) == 0 {
		return
	}
	leer, err := b.leer(pfade)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bekannt == nil {
		b.bekannt = map[string]bool{}
	}
	for _, p := range pfade {
		if ist := slices.Contains(leer, p); ist || err == nil {
			b.bekannt[p] = ist
		}
	}
}

// ohneInhalt nennt die Seiten, von denen eine App schon gesagt hat, dass sie nichts zeigen.
func (b *belege) ohneInhalt(pfade []string) (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range pfade {
		if b.bekannt[p] {
			out = append(out, p)
		}
	}
	return out
}

// hoechstens so viele Seiten prüft eine App auf einmal, mehr Verweise hat keine sinnvolle Antwort.
const hoechstens = 100

func leereSeiten(ctx context.Context, leer func(context.Context, string) (bool, error), pfade []string) (out []string, err error) {
	for _, p := range pfade[:min(len(pfade), hoechstens)] {
		ist, err := leer(ctx, p)
		if err != nil {
			return out, err
		}
		if ist {
			out = append(out, p)
		}
	}
	return out, nil
}

func (b *belege) unbekannt(antwort string, streng bool) (out []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	bisher := b.text.String()
	da := ergebnisse{bisher, b.argumente.String(), func() string {
		if b.klein == "" {
			b.klein = strings.ToLower(bisher)
		}
		return b.klein
	}, b.unvollstaendig, streng}
	for _, m := range intern.FindAllStringSubmatch(antwort, -1) {
		if !b.seiten.kennt(m[1], da) && !strings.Contains(bisher, "]("+m[1]+")") && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

var (
	datum  = regexp.MustCompile(`^YYYY(-MM(-DD)?)?$`)
	ziffer = regexp.MustCompile(`[0-9YMD]`)
	betrag = regexp.MustCompile(`^[-−]?[0-9.]+,[0-9]{2}$`)
)

var nurKennung = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ohneTote lässt von toten Verweisen nur den Text stehen, falls der Hinweis an das Modell nicht geholfen hat.
func (b *belege) ohneTote(antwort string) string {
	return ohneVerweise(antwort, b.tot(ohneCode(antwort)))
}

// bereinigt nimmt tote Verweise aus einem Block, denn auch die Zellen einer Tabelle zeigen sie an. Einen Hinweis bekommt
// das Modell dafür nicht: Der Block ist schon zu sehen.
func (b *belege) bereinigt(block []byte) []byte {
	if b == nil || b.seiten == nil || !bytes.Contains(block, []byte("](/")) {
		return block
	}
	d := json.NewDecoder(bytes.NewReader(block))
	d.UseNumber()
	var v any
	if d.Decode(&v) != nil {
		return block
	}
	// Erst alle Seiten auf einmal, sonst fragte jede Zelle einzeln.
	var alle []string
	var durch func(any) any
	ersetze := func(s string) string { alle = append(alle, s); return s }
	durch = func(v any) any {
		switch v := v.(type) {
		case string:
			return ersetze(v)
		case []any:
			for i, x := range v {
				v[i] = durch(x)
			}
		case map[string]any:
			for k, x := range v {
				v[k] = durch(x)
			}
		}
		return v
	}
	durch(v)
	b.suche(strings.Join(alle, "\n"), true)
	ersetze = func(s string) string { return ohneVerweise(s, b.suche(s, true)) }
	neu, err := json.Marshal(durch(v))
	if err != nil {
		return block
	}
	return neu
}

func ohneVerweise(antwort string, ziele []string) string {
	for _, x := range ziele {
		antwort = regexp.MustCompile(`!?\[([^\]\n]*)\]\(`+regexp.QuoteMeta(x)+`(?:\s[^)\n]*)?\)`).ReplaceAllString(antwort, "$1")
	}
	return antwort
}
