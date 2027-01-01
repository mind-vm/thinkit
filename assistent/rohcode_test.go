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
		"Eins `json` zwei.":                                                    "Eins `json` zwei.",
	} {
		if ist := ohneRohcode(antwort); ist != will {
			t.Errorf("%q: %q", antwort, ist)
		}
	}
	if hatRohcode("A\n```python-example\n# nichts\n\n// auch nicht\n```") || !hatRohcode("A\n```json\n[1]\n```") {
		t.Error("Kommentare oder Inhalt falsch erkannt")
	}
}
