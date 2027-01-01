package assistent

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Für ein Datum gilt dasselbe wie für einen Betrag, siehe betraege.go.

const monate = `Januar|Februar|März|April|Mai|Juni|Juli|August|September|Oktober|November|Dezember`

var (
	iso      = regexp.MustCompile(`\b(\d{4})-(\d{2})-(\d{2})(?:\b|T)`)
	mitPunkt = regexp.MustCompile(`(\d{1,2})\.(\d{1,2})\.(\d{4}\b)?`)
	mitName  = regexp.MustCompile(`(?:^|[^\d.,])(\d{1,2})\. ?(` + monate + `)(?: (\d{4})\b)?`)
	// Was vor oder nach einem kurzen Datum ohne Jahr steht. Bei 3.2. allein kann es auch ein Abschnitt sein.
	davor = regexp.MustCompile(`(?i)(?:^|\s)(?:am|vom|zum|dem|den|seit|ab|bis)\s+\**$`)
	// 3.9., 3.10. und 3.11. sind Tage, § 3.1. und 3.2. nicht.
	reihe     = regexp.MustCompile(`(?:\d{1,2}\.\d{1,2}\.\s*(?:,|und|sowie)\s*)+(?:und\s+)?(?:am\s+)?\d{1,2}\.\d{1,2}\.`)
	abschnitt = regexp.MustCompile(`(?i)(?:§+|\b(?:abschnitte?n?|ziffern?|nr|nummern?|punkte?n?|kapiteln?|absätzen?|absatz|artikeln?|version(?:en)?)\.?)\s*$`)
	danach    = regexp.MustCompile(`^\**\s*(?:–|-|bis|und)\s*(?:(?:zum|dem|einschließlich|inklusive)\s+)*\**\d{1,2}\.\d{1,2}\.\d{4}`)
)

// tag ist ein Datum, jahr ist 0, wenn es nicht dasteht.
type tag struct{ jahr, monat, tag int }

func (t tag) String() string {
	if t.jahr == 0 {
		return fmt.Sprintf("%02d.%02d.", t.tag, t.monat)
	}
	return fmt.Sprintf("%02d.%02d.%d", t.tag, t.monat, t.jahr)
}

// tageIn liest Datumsangaben. genau lässt weg, was auch ein Abschnitt oder eine Aufzählung sein kann, etwa 3.2.
func tageIn(text string, genau bool) (out []tag) {
	zahl := func(s string) int { n, _ := strconv.Atoi(s); return n }
	dazu := func(j, m, t string) {
		if x := (tag{zahl(j), zahl(m), zahl(t)}); x.monat >= 1 && x.monat <= 12 && x.tag >= 1 && x.tag <= 31 {
			out = append(out, x)
		}
	}
	for _, m := range iso.FindAllStringSubmatch(text, -1) {
		dazu(m[1], m[2], m[3])
	}
	for _, m := range mitName.FindAllStringSubmatch(text, -1) {
		dazu(m[3], strconv.Itoa(strings.Count(monate[:strings.Index(monate, m[2])], "|")+1), m[1])
	}
	var reihen [][]int
	if genau {
		reihen = slices.DeleteFunc(reihe.FindAllStringIndex(text, -1), func(r []int) bool { return abschnitt.MatchString(text[max(0, r[0]-24):r[0]]) })
	}
	inReihe := func(i int) bool {
		return slices.ContainsFunc(reihen, func(r []int) bool { return i >= r[0] && i < r[1] })
	}
	for _, i := range mitPunkt.FindAllStringSubmatchIndex(text, -1) {
		if i[0] > 0 && strings.ContainsRune("0123456789.,-/", rune(text[i[0]-1])) || i[1] < len(text) && text[i[1]] >= '0' && text[i[1]] <= '9' {
			continue
		}
		jahr := ""
		if i[6] >= 0 {
			jahr = text[i[6]:i[7]]
		} else if genau && i[1]-i[0] < 6 && !inReihe(i[0]) && !danach.MatchString(text[i[1]:]) && !davor.MatchString(text[max(0, i[0]-20):i[0]]) {
			continue
		}
		dazu(jahr, text[i[4]:i[5]], text[i[2]:i[3]])
	}
	return out
}

// tage kennt Tage mit und ohne Jahr.
type tage map[tag]bool

func (t tage) dazu(l ...tag) {
	for _, x := range l {
		t[x] = true
		if x.jahr != 0 {
			t[tag{-1, x.monat, x.tag}] = true // für eine Angabe ohne Jahr
		}
	}
}

func (t tage) hat(x tag) bool {
	if x.jahr == 0 {
		return t[x] || t[tag{-1, x.monat, x.tag}]
	}
	return t[x] || t[tag{0, x.monat, x.tag}]
}

// grenze ist der erste oder letzte Tag eines Monats. Damit benennt man einen Zeitraum, das muss nirgends stehen.
func (x tag) grenze() bool {
	jahr := x.jahr
	if jahr == 0 {
		jahr = 2024 // der 28. und der 29. Februar
	}
	letzter := time.Date(jahr, time.Month(x.monat)+1, 0, 0, 0, 0, 0, time.UTC).Day()
	return x.tag == 1 || x.tag == letzter || x.jahr == 0 && x.monat == 2 && x.tag == 28
}

// naechster nennt den Tag mit Jahr, der höchstens einen Monat entfernt ist.
func (t tage) naechster(x tag) string {
	aus, abstand := "", 32*24*time.Hour
	for y := range t {
		if y.jahr <= 0 {
			continue
		}
		jahr := x.jahr
		if jahr == 0 {
			jahr = y.jahr
		}
		d := time.Date(jahr, time.Month(x.monat), x.tag, 0, 0, 0, 0, time.UTC).Sub(time.Date(y.jahr, time.Month(y.monat), y.tag, 0, 0, 0, 0, time.UTC)).Abs()
		if d < abstand || d == abstand && y.String() < aus {
			aus, abstand = y.String(), d
		}
	}
	return aus
}

func (t tage) heute() { // in jeder Zeitzone
	for _, d := range []time.Duration{-14 * time.Hour, 0, 14 * time.Hour} {
		h := time.Now().UTC().Add(d)
		t.dazu(tag{h.Year(), int(h.Month()), h.Day()})
	}
}

// bekannteTage darf man abschreiben: aus der Frage, dem Text eines Dokuments, dem Auftrag, und heute. Ein Feld, das nur aus
// einem Tag besteht, hat eine Variable.
func (b *belege) bekannteTage() tage {
	out := tage{}
	for zeile := range strings.SplitSeq(b.wortlaut.String(), "\n") {
		if m := iso.FindString(zeile); m == "" || len(zeile) > len(m)+15 { // auch mit Uhrzeit
			out.dazu(tageIn(zeile, false)...)
		}
	}
	out.dazu(tageIn(b.gefragt+"\n"+b.stand, false)...)
	out.heute()
	return out
}

// fremdeTage nennt Datumsangaben, die nirgends standen. b.mu ist gesperrt.
func (b *belege) fremdeTage(antwort string) (out []unbelegt) {
	genannt := tageIn(antwort, true)
	if len(genannt) == 0 {
		return nil
	}
	da, getippt := tage{}, tage{}
	for _, t := range []string{b.text.String(), b.argumente.String(), b.gedruckt.String(), b.gefragt, b.stand} {
		da.dazu(tageIn(t, false)...)
	}
	da.heute()
	if b.gebaut {
		getippt.dazu(tageIn(b.getippt.String(), false)...)
	}
	schon := map[tag]bool{}
	for _, x := range genannt {
		if schon[x] || x.grenze() || da.hat(x) || b.gebaut && !getippt.hat(x) {
			continue
		}
		schon[x] = true
		out = append(out, unbelegt{x.String(), da.naechster(x)})
	}
	return out
}
