package assistent

import (
	"context"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/mind-vm/thinkit/agentloop"
)

// Ein Modell schreibt Beträge manchmal falsch ab, 76.772,83 € statt 76.732,83 €, oder rechnet sie im Kopf aus. Deshalb
// muss jeder genaue Betrag einer Antwort irgendwo gestanden haben: in einem Ergebnis, einer Ausgabe oder der Frage.

var (
	// inAntwort findet genaue Beträge in Euro. Eine Zahl ohne Cent, die auf 0 endet, ist wohl gerundet.
	inAntwort = regexp.MustCompile(`(?:^|[^\d.,])((?:\d{1,3}(?:\.\d{3})+|\d+),\d{2}|\d{1,3}(?:\.\d{3})*\.\d{2}[1-9])\**(?:\s|\x{a0}|\x{202f})*(?:€|EUR\b|Euro\b)`)
	inText    = regexp.MustCompile(`\d{1,3}(?:\.\d{3})+(?:,\d+)?|\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:[.,]\d+)?`)
	deutsch   = regexp.MustCompile(`^\d{1,3}(?:\.\d{3})+(?:,\d+)?$|^\d+,\d+$`)
	englisch  = regexp.MustCompile(`^\d{1,3}(?:,\d{3})+(?:\.\d+)?$`)
)

// cent liest eine Zahl, deutsch oder englisch geschrieben. 1.234 kann beides sein.
func cent(s string) (out []int64) {
	dazu := func(s string) {
		if x, err := strconv.ParseFloat(s, 64); err == nil && x < 1e13 {
			out = append(out, int64(math.Round(x*100)))
		}
	}
	if deutsch.MatchString(s) {
		dazu(strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", "."))
	}
	if englisch.MatchString(s) {
		dazu(strings.ReplaceAll(s, ",", ""))
	}
	if !strings.Contains(s, ",") {
		dazu(s)
	}
	return out
}

func zahlenIn(texte ...string) map[int64]bool {
	out := map[int64]bool{}
	for _, t := range texte {
		for _, z := range inText.FindAllString(strings.ReplaceAll(t, "_", ""), -1) {
			for _, c := range cent(z) {
				out[c] = true
			}
		}
	}
	return out
}

type pruefung = func(context.Context, agentloop.AnswerCheckInput) (string, error)

// imText und imSkript merken sich, ob das Modell die Antwort selbst schrieb oder ein Skript sie baute.
func (b *belege) imText(f pruefung) pruefung   { return b.woher(f, false) }
func (b *belege) imSkript(f pruefung) pruefung { return b.woher(f, true) }

func (b *belege) woher(f pruefung, gebaut bool) pruefung {
	return func(ctx context.Context, in agentloop.AnswerCheckInput) (string, error) {
		b.mu.Lock()
		b.gebaut = gebaut
		b.mu.Unlock()
		hinweis, err := f(ctx, in)
		if hinweis != "" {
			hinweis += nochNichtGesehen
		}
		return hinweis, err
	}
}

// Sonst verweist das Modell auf die Antwort, die gerade zurückging: "Alle Angaben stehen bereits in meiner Antwort".
const nochNichtGesehen = " The person has not seen this answer and will not: write the whole answer out again and never refer to an earlier one."

// skript merkt sich, was das Modell geschrieben hat.
func (b *belege) skript(code string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.getippt.WriteString(code + "\n")
	b.skripte = append(b.skripte, code)
}

// ausgabe merkt sich, was ein Skript ausgegeben hat. Hinweise und Fehlermeldungen dahinter wiederholen, was das Modell
// geschrieben hat, und belegen nichts.
func (b *belege) ausgabe(text string) {
	if strings.HasPrefix(text, "Error: ") {
		_, text, _ = strings.Cut(text, "\nLogged before the error:\n")
	}
	text, _, _ = strings.Cut(text, "\n\nNOTICE: ")
	b.mu.Lock()
	defer b.mu.Unlock()
	b.gedruckt.WriteString(text + "\n")
}

// unbelegt ist ein Betrag oder Datum, das nirgends stand, mit dem ähnlichsten, das es gab.
type unbelegt struct{ was, statt string }

// unbelegte nennt sie. Baut ein Skript die Antwort, darf es rechnen: Dann zählen nur Beträge, die darin getippt sind.
func (b *belege) unbelegte(antwort string) []unbelegt {
	if b == nil || !b.betraege || b.unvollstaendig {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append(b.fremdeBetraege(antwort), b.fremdeTage(antwort)...)
}

// fremdeBetraege nennt Beträge, die nirgends standen. b.mu ist gesperrt.
func (b *belege) fremdeBetraege(antwort string) (out []unbelegt) {
	treffer := inAntwort.FindAllStringSubmatch(antwort, -1)
	if len(treffer) == 0 {
		return nil
	}
	da := zahlenIn(b.text.String(), b.gedruckt.String(), b.gefragt)
	var getippt map[int64]bool
	if b.gebaut {
		getippt = zahlenIn(b.getippt.String())
	}
	for _, m := range treffer {
		c := cent(m[1])[0]
		spanne := int64(0)
		if !strings.Contains(m[1], ",") {
			spanne = 99 // auf ganze Euro gerundet oder abgeschnitten
		}
		if b.gebaut && !getippt[c] || slices.ContainsFunc(out, func(u unbelegt) bool { return u.was == m[1]+" €" }) {
			continue
		}
		naechster, abstand := int64(0), int64(math.MaxInt64)
		for x := range da {
			if d := max(x-c, c-x); d < abstand || d == abstand && x < naechster {
				naechster, abstand = x, d
			}
		}
		if abstand <= spanne {
			continue
		}
		u := unbelegt{was: m[1] + " €"}
		if abstand <= c/50 {
			u.statt = strconv.FormatFloat(float64(naechster)/100, 'f', 2, 64)
		}
		out = append(out, u)
	}
	return out
}

// pruefeAngaben schickt eine Antwort mit solchen Beträgen zurück.
func (b *belege) pruefeAngaben(antwort string) string {
	l := b.unbelegte(ohneCode(antwort))
	if len(l) == 0 {
		return ""
	}
	var s []string
	for _, u := range l {
		t := u.was
		if u.statt != "" {
			t += " (closest one you were shown: " + u.statt + ")"
		}
		s = append(s, t)
	}
	return "It names amounts or dates that no function returned and no script printed: " + strings.Join(s, ", ") + ". You copied them wrongly or worked them out in your head. " +
		"Copy the right one from the output, or compute it in a script and print it, or leave it out. Then give the answer again, otherwise unchanged."
}

// mitVorbehalt sagt der Person, welche Angaben auch nach den Hinweisen nicht belegt sind oder anders in den Daten stehen.
func (b *belege) mitVorbehalt(antwort string) string {
	l, anders := b.unbelegte(ohneCode(antwort)), b.anders(antwort, true)
	if len(anders) > 0 {
		antwort += "\n\n**Nicht bestätigt:** In den Daten steht es anders: " + strings.TrimSuffix(strings.Join(anders, "; "), ".") + "."
	}
	if len(l) == 0 {
		return antwort
	}
	var s []string
	for _, u := range l {
		s = append(s, u.was)
	}
	return antwort + "\n\n**Nicht bestätigt:** " + strings.TrimSuffix(strings.Join(s, ", "), ".") + ". So stand es in keinem Ergebnis der Abfragen, bitte nachprüfen."
}
