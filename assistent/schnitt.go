package assistent

import (
	"math"
	"regexp"
	"strings"
)

// Aus dem Schnitt je Zahlung wurde manchmal einer "pro Monat": 3.497 €, obwohl es zwei Zahlungen im Monat gab und der Monat
// 6.995 € kostete. Der Betrag selbst stimmt, deshalb fällt er sonst nirgends auf.

// schnitte ordnet dem Schnitt je Zahlung den je Monat zu und umgekehrt, in Cent.
type schnitte struct{ jeZahlung, jeMonat map[int64]int64 }

func (s *schnitte) merke(zahlung, monat float64) {
	if s.jeZahlung == nil {
		s.jeZahlung, s.jeMonat = map[int64]int64{}, map[int64]int64{}
	}
	z, m := int64(math.Round(math.Abs(zahlung)*100)), int64(math.Round(math.Abs(monat)*100))
	s.jeZahlung[z], s.jeMonat[m] = m, z
}

// liste merkt sich die Schnitte einer Auswahl von Zahlungen, für den Fall, dass ein Skript sie selbst ausrechnet.
func (s *schnitte) liste(summe int64, anzahl int, monate map[string]bool) {
	if anzahl > 1 {
		s.merke(float64(summe)/100/float64(anzahl), float64(summe)/100/float64(len(monate)))
	}
}

var (
	// Was den Betrag zum Schnitt macht, steht gleich dahinter oder gleich davor.
	monatlichDanach = regexp.MustCompile(`^[\s\x{a0}*]*(?:\(?brutto\)?,?\s+)?(?:(?:pro|je|im|/)\s*(?:Kalender)?monat\b|monatlich\b)`)
	monatlichDavor  = regexp.MustCompile(`(?:monats(?:durch)?schnitt|monatsmittel|(?:pro|je|im)\s+monat|monatlich)[^€\d,;.()|]{0,40}$`)
	einzelnDanach   = regexp.MustCompile(`^[\s\x{a0}*]*(?:\(?brutto\)?,?\s+)?(?:pro|je)\s+(?:einzel)?(?:zahlung|buchung|überweisung|rate)\b`)
)

// bereich sind die Cent, die ein Betrag meinen kann. Ohne Cent ist er gerundet oder abgeschnitten.
func bereich(betrag string) (von, bis int64) {
	c := cent(betrag)
	if len(c) == 0 || !strings.Contains(betrag, ",") && c[0]%100_00 == 0 {
		return 0, 0
	}
	if strings.Contains(betrag, ",") {
		return c[0], c[0] + 1
	}
	return c[0] - 50, c[0] + 100
}

// falsch nennt Beträge, die je Zahlung gelten und in der Antwort je Monat, oder umgekehrt.
func (s *schnitte) falsch(satz string) (out []string) {
	if len(s.jeZahlung) == 0 {
		return nil
	}
	for _, i := range jederBetrag.FindAllStringSubmatchIndex(satz, -1) {
		davor, danach := strings.ToLower(satz[:i[2]]), strings.ToLower(satz[i[1]:])
		ist, soll, hier, dort := s.jeZahlung, s.jeMonat, "Zahlung", "Monat"
		if einzelnDanach.MatchString(danach) {
			ist, soll, hier, dort = s.jeMonat, s.jeZahlung, "Monat", "Zahlung"
		} else if !monatlichDanach.MatchString(danach) && !monatlichDavor.MatchString(davor) {
			continue
		}
		richtig, da := int64(0), false
		von, bis := bereich(satz[i[2]:i[3]])
		for c := von; c < bis; c++ {
			if _, ok := soll[c]; ok {
				da = false
				break
			}
			if x, ok := ist[c]; ok {
				richtig, da = x, true
			}
		}
		if da {
			out = append(out, satz[i[2]:i[3]]+" € ist der Schnitt je "+hier+", je "+dort+" sind es "+alsZahl(float64(richtig)/100, 2, "€"))
		}
	}
	return out
}
