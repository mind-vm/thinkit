package assistent

import (
	"context"
	"strings"

	"github.com/mind-vm/thinkit/llm"
)

// maxAusgabe begrenzt, wie viele Token das Modell in einem Schritt schreibt, das Nachdenken eingerechnet.
const maxAusgabe = 8192

// begrenzt bricht einen Schritt ab, in dem das Modell nicht mehr zu einem Ende kommt. In 4 von 379 Antworten in dialog
// schrieb glm-5.3-flash weiter, bis der Anbieter bei 33.000 Token abbrach, etwa immer wieder dasselbe Skript. Das dauerte
// bis zu drei Minuten, und heraus kam nichts. Ein neuer Versuch gelingt fast immer. Einer gilt für genau einen Lauf.
type begrenzt struct {
	llm.Client
	schnitte int  // so oft war schon etwas geschrieben
	frei     bool // der nächste Schritt darf so lang werden, wie er will
}

func (b *begrenzt) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return b.versuche(r, func(r llm.CompletionRequest) (llm.CompletionResponse, error) { return b.Client.Complete(ctx, r) })
}

func (b *begrenzt) Stream(ctx context.Context, r llm.CompletionRequest, on func(string)) (llm.CompletionResponse, error) {
	return b.versuche(r, func(r llm.CompletionRequest) (llm.CompletionResponse, error) { return b.Client.Stream(ctx, r, on) })
}

func (b *begrenzt) versuche(r llm.CompletionRequest, ruf func(llm.CompletionRequest) (llm.CompletionResponse, error)) (llm.CompletionResponse, error) {
	if r.MaxTokens != nil {
		return ruf(r)
	}
	var ein, aus int
	for n := 0; ; n++ {
		mit := r
		if grenze := maxAusgabe; n < 2 && !b.frei {
			mit.MaxTokens = &grenze
		}
		x, err := ruf(mit)
		ein, aus = ein+x.InputTokens, aus+x.OutputTokens
		x.InputTokens, x.OutputTokens = ein, aus
		if err != nil || mit.MaxTokens == nil || x.FinishReason != "length" {
			return x, err
		}
		if x.Content != "" || len(x.ToolCalls) > 0 {
			// Ein Teil ist schon zu sehen. Als leere Antwort verwirft ihn die Schleife und fragt noch einmal. War es die
			// Antwort selbst, darf sie dann so lang werden. Skripte sind nie so lang, da wiederholt es sich.
			b.schnitte++
			b.frei = b.schnitte > 1 || !strings.Contains(x.Content, skript)
			x.Content, x.ToolCalls = "", nil
			return x, nil
		}
	}
}
