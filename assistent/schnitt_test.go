package assistent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSchnitte(t *testing.T) {
	lies := func(s string) *zeilen {
		var x any
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			t.Fatal(err)
		}
		z := &zeilen{}
		z.lies(x)
		return z
	}
	uebersicht := lies(`{"anzahl": 24, "summe": 83937.0, "schnitt": 3497.38, "schnitt_je_monat": 6994.75, "partner": [{"name": "Leasing Union AG", "anzahl": 12, "summe": 54948.62, "schnitt": 4579.05}]}`)
	liste := lies(`[{"betrag": -100.5, "tag": "2026-01-05", "name": "A GmbH"}, {"betrag": -200.5, "tag": "2026-01-20", "name": "A GmbH"}, {"betrag": -301.5, "tag": "2026-02-05", "name": "A GmbH"}, {"betrag": -400.5, "tag": "2026-02-20", "name": "A GmbH"}]`)
	// Eine Zahlung im Monat: Beide Schnitte sind gleich.
	miete := lies(`[{"betrag": -100.5, "tag": "2026-01-05", "name": "A GmbH"}, {"betrag": -200.5, "tag": "2026-02-20", "name": "A GmbH"}]`)
	const proMonat = "3.497 € ist der Schnitt je Zahlung, je Monat sind es 6.994,75 €"
	for _, f := range []struct {
		z          *zeilen
		text, will string
	}{
		{uebersicht, "24 Zahlungen, im Schnitt 3.497 € pro Monat.", proMonat},
		{uebersicht, "24 Zahlungen, im Schnitt **3.497 €** brutto je Monat.", proMonat},
		{uebersicht, "Monatsdurchschnitt: 3.497 €", proMonat},
		{uebersicht, "Das sind pro Monat rund 3.497 €.", proMonat},
		{uebersicht, "im Schnitt 3.497,38 € monatlich", "3.497,38 € ist der Schnitt je Zahlung, je Monat sind es 6.994,75 €"},
		{uebersicht, "im Schnitt 6.994,75 € je Zahlung", "6.994,75 € ist der Schnitt je Monat, je Zahlung sind es 3.497,38 €"},
		{uebersicht, "im Schnitt 3.497 € je Zahlung und 6.995 € pro Monat", ""},
		{uebersicht, "zwei Zahlungen pro Monat, im Schnitt 3.497 €", ""},
		{uebersicht, "zwölf Leasingraten, im Schnitt 4.579 € je Monat", ""},
		{uebersicht, "im Schnitt 3.497 €", ""},
		{uebersicht, "höchstens 7.000 € je Monat", ""},
		{liste, "im Schnitt 250,75 € pro Monat", "250,75 € ist der Schnitt je Zahlung, je Monat sind es 501,50 €"},
		{liste, "im Schnitt 501,50 € pro Monat", ""},
		{miete, "im Schnitt 150,50 € pro Monat", ""},
		{miete, "im Schnitt 150,50 € je Zahlung", ""},
	} {
		if ist := strings.Join(f.z.nachbarn(f.text), "; "); ist != f.will {
			t.Errorf("%s:\n %q, will\n %q", f.text, ist, f.will)
		}
	}
}
