package assistent

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestBetraege(t *testing.T) {
	neu := func(gebaut bool) *belege {
		b := &belege{betraege: true, gebaut: gebaut, gefragt: "Stimmen 1.200,50 €?"}
		b.text.WriteString(`[{"summe":76732.83,"zahl":3},{"text":"Miete 6.500,00 EUR, zusammen 12,345.60"},{"betrag":-18.9}]`)
		b.skript("x = 5\nanswer(f'{zahl(s)} und 224.486,73 € und ' + zahl(9999.99))")
		b.ausgabe("Summe 224487.73\n\nNOTICE: answer() was not accepted. It names 76.772,83 €")
		b.ausgabe("Error: NameError bei 111.222,33\n(variables are kept)\n\nLogged before the error:\n4711.12")
		return b
	}
	for antwort, will := range map[string][]string{
		"**76.732,83 €** und 224.487,73 € und 4.711,12 € und 1.200,50 €": nil,
		"76.772,83 € statt":                                   {"76.772,83"},
		"**76.772,83** € und 76.772,83 €":                     {"76.772,83"},
		"76.733 € und 76.732 € und 224.488 €":                 nil,
		"22.448 € und rund 24.000 € und 76.740 €":             {"22.448"},
		"6.500,00 € und 12.345,60 € und 18,90 € und -18,90 €": nil,
		"111.222,33 €":                                        {"111.222,33"},
		"19,00 % und 12,50 h, Rechnung 2026-98999 und 5 €":    nil,
		"`99.999,99 €`":                                       nil,
	} {
		b := neu(false)
		var ist []string
		for _, u := range b.unbelegte(ohneCode(antwort)) {
			ist = append(ist, strings.TrimSuffix(u.was, " €"))
		}
		if !slices.Equal(ist, will) {
			t.Errorf("%s: %v, will %v", antwort, ist, will)
		}
		if (b.pruefeAngaben(antwort) != "") != (will != nil) || (b.mitVorbehalt(antwort) != antwort) != (will != nil) {
			t.Errorf("%s: Hinweis oder Vorbehalt falsch", antwort)
		}
	}
	if h := neu(false).pruefeAngaben("76.772,83 €"); !strings.Contains(h, "76732.83") {
		t.Error("ohne den richtigen Betrag: ", h)
	}
	// Ein Skript darf rechnen, nur Getipptes muss belegt sein.
	b := neu(true)
	if l := b.unbelegte("55.555,55 € und 224.486,73 € und 9.999,99 €"); len(l) != 2 || l[0].was != "224.486,73 €" {
		t.Error(l)
	}
	// Später im Gespräch fehlt, was früher geliefert wurde.
	b = neu(false)
	b.unvollstaendig = true
	if l := b.unbelegte("76.772,83 €"); l != nil {
		t.Error(l)
	}
}

// Heute ist immer erlaubt, in jeder Zeitzone. Deshalb läuft der Test an einem Tag, der in ihm nicht vorkommt.
func TestDaten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(170 * 24 * time.Hour) // die Uhr beginnt am 1. Januar 2000
		daten(t)
	})
}

func daten(t *testing.T) {
	neu := func(gebaut bool) *belege {
		b := &belege{betraege: true, gebaut: gebaut, gefragt: "Was war am 5.2.2026?"}
		b.text.WriteString(`[{"tag":"2026-01-23"},{"text":"kündbar bis 15.09. jeden Jahres, unterschrieben am 3. März 2024, Paragraph 4.7."},{"zeit":"2026-04-28T10:00:00Z"}]`)
		b.argumente.WriteString(`["2026-06-15"]`)
		b.skript(`answer("vom 13.01.2026 bis " + d)`)
		b.ausgabe("27.11.2026\n\nNOTICE: It names 02.01.2026")
		return b
	}
	for antwort, will := range map[string]string{
		"vom 23.01. bis zum 27.11.2026, dazu der 28.4.2026": "",
		"02.01.–27.11.2026":                                 "02.01.",
		"2.1. bis 27.11.2026":                               "02.01.",
		"zwischen dem 2.1. und dem 27.11.2026":              "02.01.",
		"die letzte am 2.1., die erste am **3.1.**":         "02.01. 03.01.",
		"vom **2.1.** bis einschließlich 27.11.2026":        "02.01.",
		"zwischen dem 23.1. und dem 27.11.2026":             "",
		"jeweils (3.9., 3.10. und 3.11.) bezahlt":           "03.09. 03.10. 03.11.",
		"laut Ziffern 3.1., 3.2. und 3.4. des Vertrags":     "",
		"nach § 3.2. und Punkt 2.1. des Vertrags":           "",
		"am 02.01.2026 und am 02.01.2026":                   "02.01.2026",
		"Zeitraum 01.01.–31.12.2026. Dezember fehlt noch":   "",
		"in 2026. Januar und 1.250. Mai":                    "",
		"(2. Januar) und **3. Januar**":                     "02.01. 03.01.",
		"am 2. Januar 2026":                                 "02.01.2026",
		"am 23. Januar und am 03.03.2024":                   "",
		"am 23.01.2025":                                     "23.01.2025",
		"am 15.09.2026 und 05.02.2026 und 15.06.2026":       "",
		"01.01.–31.12.2026, Stand 28.02.2027 und 28.02.":    "",
		"heute, am " + time.Now().Format("02.01.2006"):      "",
		"Abschnitt 3.2. und 1.234.567 und Version 1.12.5.":  "",
		"RE-2026-98999, 12.05 Uhr, 13.13.2026":              "",
	} {
		b := neu(false)
		var ist []string
		for _, u := range b.unbelegte(antwort) {
			ist = append(ist, u.was)
		}
		if strings.Join(ist, " ") != will {
			t.Errorf("%s: %v, will %q", antwort, ist, will)
		}
	}
	if h := neu(false).pruefeAngaben("ab dem 02.01.2026"); !strings.Contains(h, "shown: 23.01.2026") {
		t.Error(h)
	}
	if v := neu(false).mitVorbehalt("Am 02.01."); !strings.Contains(v, "02.01. So stand") {
		t.Error(v)
	}
	// Ein Skript darf rechnen, nur Getipptes muss belegt sein.
	if l := neu(true).unbelegte("13.01.2026 und 14.01.2026"); len(l) != 1 || l[0].was != "13.01.2026" {
		t.Error(l)
	}
}
