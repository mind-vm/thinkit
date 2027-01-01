package assistent

import (
	"testing"

	"github.com/mind-vm/thinkit/llm"
)

func TestRohcode(t *testing.T) {
	for frage, will := range map[string]bool{
		"Was haben uns 2026 die Fahrzeuge gekostet?":    false,
		"Zeig mir das als Diagramm.":                    false,
		"Wie viel zahlen wir für die Programmierung?":   true, // im Zweifel stehen lassen
		"Gib mir den Python-Code dazu.":                 true,
		"Schreib ein Skript, das die Umsätze summiert.": true,
		"Als JSON bitte.":                               true,
		"Was macht ```x = 1```?":                        true,
		"Was kostet der Decoder?":                       false,
	} {
		if ist := fragtNachCode([]llm.Message{{Role: "user", Content: frage}, {Role: "assistant", Content: "Python"}}); ist != will {
			t.Errorf("%s: %v", frage, ist)
		}
	}
	for antwort, will := range map[string]string{
		"Eins.": "Eins.",
		"Eins.\n\n```chart\n{\"a\":1}\n```\n\nZwei.":                           "Eins.\n\nZwei.",
		"Eins.\n```charthide\n{}\n```":                                         "Eins.",
		"Eins.\n\n```python-example\nemit_chart('bar', [":                      "Eins.",
		"Eins.\n```chart variant=line title=\"Fracht\"\nmonat,summe\n1,2\n```": "Eins.",
		"Eins.\n```\nBrief\n```":                                               "Eins.\n```\nBrief\n```",
		"Eins.\n\n<emit-table title=\"A (b)\" rows={[{'a': p['a']} for p in o['partner']]} id=\"p\" />\n\nZwei.": "Eins.\n\nZwei.",
		"Eins.\n<embed_stats [{\"label\":\"A\"}]>":                                                               "Eins.",
		"Eins.\n<stats>\n[1]\n</stats>\nZwei.":                                                                   "Eins.\n\nZwei.",
		"Eins.\n\n:::stats\n[A, B]\n:::\n\nZwei.":                                                                "Eins.\n\nZwei.",
		"Eins.\n:::stats[{\"a\": 1}]\nZwei.":                                                                     "Eins.\n\nZwei.",
		"a <b und c/> d, <table>x</table>, `<emit-table />`":                                                     "a <b und c/> d, <table>x</table>, `<emit-table />`",
		"Eins `json` zwei.": "Eins `json` zwei.",
	} {
		if ist := ohneRohcode(antwort); ist != will {
			t.Errorf("%q: %q", antwort, ist)
		}
	}
	if hatRohcode("A\n```python-example\n# nichts\n\n// auch nicht\n```") || !hatRohcode("A\n```json\n[1]\n```") {
		t.Error("Kommentare oder Inhalt falsch erkannt")
	}
}

func TestNurVerweis(t *testing.T) {
	for antwort, will := range map[string]bool{
		"[Zahlungen](/umsaetze?kategorie=versand&q=)": true,
		"\n**[Zahlungen](/umsaetze)**.\n":             true,
		"- [A](/d/1)\n- [B](/d/2)":                    false,
		"Siehe [Zahlungen](/umsaetze).":               false,
		"3 [Zahlungen](/umsaetze)":                    false,
		"12":                                          false,
		"":                                            false,
	} {
		if nurVerweis(antwort) != will {
			t.Errorf("%q: will %v", antwort, will)
		}
	}
}
