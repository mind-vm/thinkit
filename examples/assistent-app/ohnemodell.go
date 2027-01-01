package main

import (
	"context"

	"github.com/mind-vm/thinkit/assistent"
	"github.com/mind-vm/thinkit/llm"
)

// ohneModell steht für ein Sprachmodell, damit das Beispiel ohne Zugang läuft. Es versteht keine Frage und schreibt
// immer dasselbe Skript. Alles dahinter ist echt: Sandbox, Funktionen, Rechte, Gespräche und Oberfläche.
type ohneModell struct{}

const festesSkript = "```python" + `
alle = auftraege.suchen()
summen = {}
for o in alle:
    summen[o["kunde"]] = summen.get(o["kunde"], 0) + o["betrag"]
rang = sorted(summen.items(), key=lambda x: -x[1])
emit_chart("bar", [{"Kunde": k, "Umsatz": round(s, 2)} for k, s in rang], "Kunde", ["Umsatz"], title="Umsatz je Kunde", unit="€")
offen = [o for o in alle if o["stand"] == "offen"]
text = f"Größter Kunde ist **{rang[0][0]}** mit {zahl(rang[0][1], 2, '€')}."
if offen:
    alt = offen[-1]
    auftraege.vorschlagen(alt["id"], "geliefert")
    text += f" Am längsten offen ist [{alt['id']}](/auftraege/{alt['id']}) vom {alt['tag']}."
answer(text)
` + "```"

func (ohneModell) Name() string { return "ohne-modell" }
func (m ohneModell) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return m.Stream(ctx, r, nil)
}
func (ohneModell) Stream(ctx context.Context, _ llm.CompletionRequest, _ func(string)) (llm.CompletionResponse, error) {
	return llm.CompletionResponse{Content: festesSkript, FinishReason: "stop"}, ctx.Err()
}

func modell() (*assistent.Modell, error) {
	m, err := assistent.ModellAusEnv("BEISPIEL", nil)
	if m == nil && err == nil {
		m = &assistent.Modell{LLM: ohneModell{}, Name: "ohne-modell", Hinweis: "Ohne Sprachmodell: Jede Frage bekommt dieselbe Auswertung."}
	}
	return m, err
}
