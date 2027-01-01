package assistent

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Neben einer richtigen Summe stand manchmal die falsche Anzahl: "37 Zahlungen, zusammen 54.948,62 €", obwohl es 12 waren
// und die Suche nur auch im Namen gefunden hatte. Oder umgekehrt die Summe eines Teils neben der Anzahl von allen.

// anzahlen sagt zu einer Summe in Cent, aus wie vielen Zahlungen sie bestand.
type anzahlen map[int64]map[int]bool

func (a *anzahlen) merke(summe float64, anzahl int) {
	c := int64(math.Round(math.Abs(summe) * 100))
	if c == 0 || anzahl < 1 {
		return
	}
	if *a == nil {
		*a = anzahlen{}
	}
	if (*a)[c] == nil {
		(*a)[c] = map[int]bool{}
	}
	(*a)[c][anzahl] = true
}

// zahlwort schreibt man aus, ab 13 nimmt man Ziffern.
var zahlwort = []string{"zwei", "drei", "vier", "fünf", "sechs", "sieben", "acht", "neun", "zehn", "elf", "zwölf"}

const stueck = `\**\s+(?:\pL+\s+)?(?:Zahlungen|Einzelzahlungen|Buchungen|Abbuchungen|Überweisungen|Umsätze|Transaktionen|\pL*[Rr]aten)\b`

var (
	anzahlIn = regexp.MustCompile(`(?:^|[^\pL\d.,/])(\d{1,4}|(?i:` + strings.Join(zahlwort, "|") + `))` + stueck)
	// \b kennt keine Umlaute, vor über steht es nicht.
	// Die Summe danach: 12 Zahlungen mit dem Wort, zusammen 54.948,62 €. Hinter einem Gedankenstrich geht es oft um etwas anderes.
	summeDanach = regexp.MustCompile(`^[^\d€;:|–—]{0,90}?[\s,(](?:zusammen|insgesamt|über|in Höhe von)\s[^\d€;:|]{0,25}$`)
	// Die Summe davor: 54.948,62 € in 12 Zahlungen.
	summeDavor = regexp.MustCompile(`^[\s\x{a0}*]*(?:\(?brutto\)?,?\s+)?(?:in|aus|\()\s*(?:insgesamt\s+)?\**$`)
	jahrDarin  = regexp.MustCompile(`\s(?:19|20)\d\d\b`)
	// Dann geht es um einen Teil davon.
	teilDavon = regexp.MustCompile(`(?i)davon|darunter|größte|höchste|kleinste|niedrigste|schnitt|letzte|erste|jeweils|\bje\b|\bpro\b|zwischen`)
)

// falsch nennt Anzahlen, die nicht zu der Summe daneben gehören. Eine Summe, zu der keine Anzahl bekannt ist, sagt nichts.
func (a anzahlen) falsch(satz string) (out []string) {
	if len(a) == 0 {
		return nil
	}
	betraege := jederBetrag.FindAllStringSubmatchIndex(satz, -1)
	for _, n := range anzahlIn.FindAllStringSubmatchIndex(satz, -1) {
		genannt, err := strconv.Atoi(satz[n[2]:n[3]])
		if err != nil {
			genannt = slices.Index(zahlwort, strings.ToLower(satz[n[2]:n[3]])) + 2
		}
		if genannt >= 1900 && genannt <= 2100 { // 2026 zehn Zahlungen
			continue
		}
		for _, b := range betraege {
			zwischen := ""
			switch {
			case b[2] >= n[1]:
				if zwischen = jahrDarin.ReplaceAllString(satz[n[1]:b[2]], ""); !summeDanach.MatchString(zwischen) {
					continue
				}
			case b[1] <= n[2]:
				if zwischen = satz[b[1]:n[2]]; !summeDavor.MatchString(zwischen) {
					continue
				}
			default:
				continue
			}
			if teilDavon.MatchString(zwischen) {
				continue
			}
			richtig, stimmt := 0, false
			von, bis := bereich(satz[b[2]:b[3]])
			for c := von; c < bis; c++ {
				for x := range a[c] {
					richtig, stimmt = max(richtig, x), stimmt || x == genannt
				}
			}
			if richtig > 0 && !stimmt {
				out = append(out, strings.TrimSpace(satz[b[2]:b[3]])+" € ist die Summe von "+strconv.Itoa(richtig)+" Zahlungen, nicht von "+strconv.Itoa(genannt))
			}
		}
	}
	return out
}
