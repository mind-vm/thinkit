package assistent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestNachbarn(t *testing.T) {
	var x any
	if err := json.Unmarshal([]byte(`{"summe": 83937.0, "groesste": {"betrag": 14172.53, "tag": "2026-10-12", "name": "Paketdienst Elbe GmbH", "zweck": "Versand September 2026"},
		"letzte": {"betrag": 29155, "tag": "2026-12-03", "name": "Hafenweg Grundbesitz GmbH"}, "erste": {"betrag": 29155, "tag": "2026-01-05", "name": "Hafenweg Grundbesitz GmbH"},
		"monate": [{"monat": "2026-07", "summe": 6530.14}, {"monat": "2026-10", "summe": 7717.65}],
		"partner": [{"name": "Paketdienst Elbe GmbH", "summe": 136823.89}, {"name": "Spedition Kattwyk GmbH", "summe": 104481.54}], "kategorien": [{"name": "Versand und Fracht", "summe": 241305.43}]}`), &x); err != nil {
		t.Fatal(err)
	}
	var z zeilen
	z.lies(x)
	for text, will := range map[string]string{
		"zwischen 6.530,14 € (März) und 7.717,65 € (Oktober)":                  "6.530,14 € gehört zu Juli, nicht zu März",
		"zwischen **6.530 €** (März) und 7.718 € (Oktober)":                    "6.530 € gehört zu Juli, nicht zu März",
		"am höchsten 7.717,65 € (Juli), am niedrigsten 6.530,14 € (Oktober)":   "7.717,65 € gehört zu Oktober, nicht zu Juli; 6.530,14 € gehört zu Juli, nicht zu Oktober",
		"im Juli 6.530,14 € und im Oktober 7.717,65 €":                         "",
		"Der niedrigste Monat war 07/2026 mit 6.530,14 €.":                     "",
		"Frachtrechnung der Spedition Kattwyk vom 12.10.2026 über 14.172,53 €": "14.172,53 € gehört zu Paketdienst Elbe, nicht zu Spedition Kattwyk",
		"14.172,53 € an Elbe am 12.10.2026 (Versand September 2026)":           "",
		"14.172,53 € (Versand September 2026)":                                 "",
		"14.172,53 € am 10.12.2026":                                            "14.172,53 € gehört zu 12.10.2026, nicht zu 10.12.2026",
		"29.155,00 € am 03.12.2026, davor 29.155,00 € am 05.01.2026":           "",
		"29.155,00 € am 03.08.2026":                                            "29.155,00 € gehört zu", // eine von beiden
		"Insgesamt 83.937,00 € von Januar bis Dezember":                        "",
		"Paketdienst Elbe 136.823,89 €, Spedition Kattwyk 104.481,54 €":        "",
		"| Spedition Kattwyk | 136.823,89 € |":                                 "136.823,89 € gehört zu Paketdienst Elbe, nicht zu Spedition Kattwyk",
		"Von Januar bis März war es ruhig. Dann 6.530,14 €.":                   "",
		"im 10/2026 7.717,65 €, im 7/2026 6.530,14 €":                          "",
		"rund 6.500 € im März":                                                 "",
		"`6.530,14 € (März)`":                                                  "",
	} {
		if ist := strings.Join(z.nachbarn(text), "; "); ist != will && !(strings.HasSuffix(will, "zu") && strings.HasPrefix(ist, will)) {
			t.Errorf("%s:\n %q, will\n %q", text, ist, will)
		}
	}
}

func TestLetzteUndLeere(t *testing.T) {
	var x any
	if err := json.Unmarshal([]byte(`[{"betrag": -29155, "tag": "2026-12-03", "name": "Hafenweg Grundbesitz GmbH"}, {"betrag": -29155, "tag": "2026-05-04", "name": "Hafenweg Grundbesitz GmbH"}, {"betrag": -29155, "tag": "2026-01-05", "name": "Hafenweg Grundbesitz GmbH"},
		{"monate": [{"monat": "2026-02", "summe": 18963.84}, {"monat": "2026-03", "summe": 5}], "monate_ohne": ["2026-07"]}]`), &x); err != nil {
		t.Fatal(err)
	}
	var z zeilen
	z.lies(x)
	for text, will := range map[string]string{
		"Die letzte Mietzahlung war am **04.05.2026** – 29.155,00 € (brutto) an Hafenweg Grundbesitz GmbH für Dezember 2026": "die letzte war am 03.12.2026, nicht am 04.05.2026",
		"Die letzte Mietzahlung war am 03.12.2026 mit 29.155,00 €.":                                                          "",
		"Die letzte Zahlung an Hafenweg Grundbesitz GmbH ging am 04.05.2026 raus.":                                           "die letzte war am 03.12.2026, nicht am 04.05.2026",
		"Die erste war am 04.05.2026 mit 29.155,00 €":                                                                        "die erste war am 05.01.2026, nicht am 04.05.2026",
		"Die erste war am 05.01.2026, die letzte am 04.05.2026":                                                              "",
		"Der letzte Vertrag endet am 31.12.2030, Miete 29.155,00 €":                                                          "",
		"im Februar, Juli und September floss kein Geld an Falkenrath":                                                       "im Februar gab es Zahlungen",
		"In Juli und September gab es keine Zahlung":                                                                         "",
		"Es floss kein Geld im März.":                                                                                        "im März gab es Zahlungen",
		"gezahlt wurde im Februar und März, im Juli gab es keine Zahlung":                                                    "",
		"Januar bis März 2026, Dezember noch keine Zahlung":                                                                  "",
		"jedes Mal 291,55 €":                                   "291,55 € ist hundertmal zu klein, die Beträge sind schon in Euro: 29.155,00 €",
		"im März gab es keine Ausreißer":                       "",
		"im März war die größte Zahlung, im Juli floss nichts": "",
	} {
		if ist := strings.Join(z.nachbarn(text), "; "); ist != will {
			t.Errorf("%s:\n %q, will\n %q", text, ist, will)
		}
	}
}

func TestGroessteUndKleinste(t *testing.T) {
	lies := func(s string) *zeilen {
		var x any
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			t.Fatal(err)
		}
		z := &zeilen{}
		z.lies(x)
		return z
	}
	uebersicht := lies(`{"summe": 83937.0, "groesste": {"betrag": 5118.48, "tag": "2026-04-20", "name": "Leasing Union AG"}, "kleinste": {"betrag": 2057.05, "tag": "2026-01-26", "name": "Tankkarte Deutschland GmbH"},
		"erste": {"betrag": 4644.4, "tag": "2026-01-19", "name": "Leasing Union AG"}, "letzte": {"betrag": 2259.0, "tag": "2026-12-28", "name": "Tankkarte Deutschland GmbH"}, "monate": [{"monat": "2026-07", "summe": 6530.14}, {"monat": "2026-01", "summe": 4644.4}],
		"partner": [{"name": "Leasing Union AG", "summe": 54948.62, "groesste": {"betrag": 5118.48, "tag": "2026-04-20", "name": "Leasing Union AG"}, "kleinste": {"betrag": 4083.71, "tag": "2026-03-18", "name": "Leasing Union AG"}},
			{"name": "Tankkarte Deutschland GmbH", "summe": 28988.38, "groesste": {"betrag": 2848.26, "tag": "2026-10-26", "name": "Tankkarte Deutschland GmbH"}, "kleinste": {"betrag": 2057.05, "tag": "2026-01-26", "name": "Tankkarte Deutschland GmbH"}}]}`)
	liste := lies(`[{"betrag": -4945.47, "tag": "2026-12-18", "name": "Leasing Union AG", "kategorie": "fahrzeuge"}, {"betrag": -5118.48, "tag": "2026-04-20", "name": "Leasing Union AG", "kategorie": "fahrzeuge"}, {"betrag": -4083.71, "tag": "2026-04-02", "name": "Leasing Union AG", "kategorie": "fahrzeuge"},
		{"betrag": -4500.5, "tag": "2026-04-10", "name": "Leasing Union AG", "kategorie": "fahrzeuge"}, {"betrag": 9000.01, "tag": "2026-05-02", "name": "Fahrzeugbau Timm GmbH", "kategorie": "umsatz"}]`)
	for _, f := range []struct {
		z          *zeilen
		text, will string
	}{
		{uebersicht, "Die größte Einzelzahlung war die Leasingrate vom 19.01.2026 über 4.644,40 €.", "4.644,40 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026"},
		{uebersicht, "Die größte Einzelzahlung waren 4.644 € im Januar.", "4.644 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026"},
		{uebersicht, "- **Größte Einzelzahlung:** 5.118,48 € am 20.04.2026", ""},
		{uebersicht, "Die größte Zahlung an Tankkarte waren 2.848,26 €, die kleinste 2.057,05 €.", ""},
		{uebersicht, "Die kleinste Rate war 5.118,48 €, die höchste 4.083,71 €.", "5.118,48 € ist nicht die kleinste Zahlung, kleiner ist 4.083,71 € am 18.03.2026; 4.083,71 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026"},
		{uebersicht, "Höchster Monat: Juli mit 6.530,14 €, niedrigster: Januar mit 4.644,40 €.", ""},
		{uebersicht, "zwischen 2.057 € (kleinste Zahlung) und 4.644 €", ""},
		{uebersicht, "Im Januar war es am höchsten, darunter 4.644,40 €.", ""},
		{uebersicht, "Der größte Posten war Leasing mit 54.948,62 €.", ""},
		{uebersicht, "Der größte Lieferant bekam zuletzt 4.644,40 €.", ""},
		{uebersicht, "Die größte Zahlung ging an Leasing, zuletzt rund 4.600 €.", ""},
		{liste, "Größter Einzelposten: -4.945,47 € am 18.12.2026 bei Leasing Union AG.", "4.945,47 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026"},
		{liste, "Die größte Zahlung im Dezember waren 4.945,47 €.", ""},
		{liste, "Die größte Rate war 4.500,50 €.", "4.500,50 € ist nicht die größte Zahlung, größer ist 5.118,48 € am 20.04.2026"},
		{liste, "Die größte Zahlung war 5.118,48 €, der größte Eingang 9.000,01 €.", ""},
	} {
		if ist := strings.Join(f.z.nachbarn(f.text), "; "); ist != f.will {
			t.Errorf("%s:\n %q, will\n %q", f.text, ist, f.will)
		}
	}
}

// Die Person liest nur, was eindeutig falsch ist.
func TestStreng(t *testing.T) {
	var x any
	if err := json.Unmarshal([]byte(`[{"betrag": -4083.71, "tag": "2026-03-18", "name": "Leasing Union AG", "zweck": "Rate März 2026"}, {"betrag": -5118.48, "tag": "2026-04-20", "name": "Leasing Union AG", "zweck": "Rate April 2026"},
		{"betrag": -14172.53, "tag": "2026-10-12", "name": "Paketdienst Elbe GmbH", "zweck": "Versand September 2026"}]`), &x); err != nil {
		t.Fatal(err)
	}
	var z zeilen
	z.lies(x)
	for text, will := range map[string]string{
		"Raten von 4.083,71 € bis 5.118,48 €, die letzte im April":     "",
		"Raten von 4.083,71 € bis 5.118,48 € (Januar bis November)":    "",
		"die beiden waren 4.083,71 € und 5.118,48 € (März bzw. April)": "",
		"14.172,53 € an Paketdienst Elbe (Versand September 2026)":     "",
		"Von Januar bis März zahlten wir einmal 5.118,48 €":            "",
		"4.083,71 € (Juli), 5.118,48 € (April)":                        "4.083,71 € gehört zu März, nicht zu Juli",
		"Im Juli waren es 4.083,71 €":                                  "4.083,71 € gehört zu März, nicht zu Juli",
		"4.083,71 € am 19.03.2026 und 5.118,48 € am 20.04.2026":        "4.083,71 € gehört zu 18.03.2026, nicht zu 19.03.2026",
		"Die Rate an Paketdienst Elbe war 4.083,71 €":                  "4.083,71 € gehört zu Leasing Union, nicht zu Paketdienst Elbe",
		"Paketdienst Elbe 4.083,71 €, Leasing 5.118,48 €":              "",
	} {
		if ist := strings.Join(z.pruefe(text, true), "; "); ist != will {
			t.Errorf("%s:\n %q, will\n %q", text, ist, will)
		}
	}
}
