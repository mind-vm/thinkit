package assistent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnzahlen(t *testing.T) {
	var x any
	if err := json.Unmarshal([]byte(`[{"anzahl": 24, "summe": 83937.0, "partner": [{"name": "Leasing Union AG", "anzahl": 12, "summe": 54948.62}]},
		[{"betrag": -100.5, "tag": "2026-01-05", "name": "Alpha GmbH"}, {"betrag": -200.5, "tag": "2026-01-20", "name": "Alpha GmbH"}, {"betrag": 50.25, "tag": "2026-02-05", "name": "Beta GmbH"}]]`), &x); err != nil {
		t.Fatal(err)
	}
	var z zeilen
	z.lies(x)
	for text, will := range map[string]string{
		"Es enthalten **37 Zahlungen** das Wort „Fahrzeug“ im Zweck, zusammen **54.948,62 €** (Ausgaben).": "54.948,62 € ist die Summe von 12 Zahlungen, nicht von 37",
		"Die Kategorie umfasst 24 Zahlungen mit zusammen -54.949 €.":                                       "54.949 € ist die Summe von 12 Zahlungen, nicht von 24",
		"insgesamt 24 Zahlungen über 54.948,62 €":                                                          "54.948,62 € ist die Summe von 12 Zahlungen, nicht von 24",
		"54.948,62 € in 24 Zahlungen":                                                                      "54.948,62 € ist die Summe von 12 Zahlungen, nicht von 24",
		"301,00 € in 3 Zahlungen":                                                                          "301,00 € ist die Summe von 2 Zahlungen, nicht von 3",
		"301,00 € in 2 Zahlungen":                                                                          "",
		"12 Zahlungen, zusammen 54.948,62 €, von 24 Zahlungen über 83.937,00 €":                            "",
		"24 Zahlungen, davon zusammen 54.948,62 € an Leasing Union":                                        "",
		"24 Zahlungen, größte insgesamt 54.948,62 €":                                                       "",
		"83.937,00 € in 24 Zahlungen, davon 54.948,62 € in 12 Raten":                                       "",
		"83.937,00 € in 12 Monaten":                                                                        "",
		"37 Zahlungen, zusammen 999,99 €":                                                                  "",
		"2026 zwölf Zahlungen über insgesamt 54.948,62 €":                                                  "",
		"Elf Zahlungen im Jahr 2026 enthalten das Wort, zusammen -83.937,00 € – alles Leasingraten":        "83.937,00 € ist die Summe von 24 Zahlungen, nicht von 11",
		"zwölf monatliche Leasingraten, insgesamt 54.948,62 €":                                             "",
		"jeden Monat zwei Zahlungen – die Rate an Leasing Union mit zusammen 54.948,62 €":                  "",
		"37 Zahlungen enthalten das Wort":                                                                  "",
	} {
		if ist := strings.Join(z.nachbarn(text), "; "); ist != will {
			t.Errorf("%s:\n %q, will\n %q", text, ist, will)
		}
	}
}
