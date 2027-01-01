package assistent

import (
	"context"
	"testing"

	"github.com/mind-vm/thinkit/llm"
)

type folge struct {
	antworten []llm.CompletionResponse
	grenzen   []int // 0: keine
}

func (f *folge) Name() string { return "folge" }
func (f *folge) Complete(_ context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	n := 0
	if r.MaxTokens != nil {
		n = *r.MaxTokens
	}
	f.grenzen = append(f.grenzen, n)
	x := f.antworten[0]
	f.antworten = f.antworten[1:]
	return x, nil
}
func (f *folge) Stream(ctx context.Context, r llm.CompletionRequest, on func(string)) (llm.CompletionResponse, error) {
	x, err := f.Complete(ctx, r)
	on(x.Content)
	return x, err
}

func TestBegrenzt(t *testing.T) {
	gedacht := llm.CompletionResponse{FinishReason: "length", InputTokens: 10, OutputTokens: maxAusgabe}
	gut := llm.CompletionResponse{Content: "ja", FinishReason: "stop", InputTokens: 10, OutputTokens: 5}
	lang := llm.CompletionResponse{Content: "viel", FinishReason: "length", InputTokens: 10, OutputTokens: maxAusgabe}
	kreis := llm.CompletionResponse{Content: "```python\nx()\n```\n```python\nx()", FinishReason: "length", InputTokens: 10, OutputTokens: maxAusgabe}
	for name, f := range map[string]struct {
		antworten []llm.CompletionResponse
		aufrufe   int
		grenzen   []int
		ende      string
		aus       int // Token des letzten Aufrufs
	}{
		"gut":            {[]llm.CompletionResponse{gut}, 1, []int{maxAusgabe}, "ja", 5},
		"einmal verirrt": {[]llm.CompletionResponse{gedacht, gut}, 1, []int{maxAusgabe, maxAusgabe}, "ja", maxAusgabe + 5},
		"immer verirrt":  {[]llm.CompletionResponse{gedacht, gedacht, gut}, 1, []int{maxAusgabe, maxAusgabe, 0}, "ja", 2*maxAusgabe + 5},
		"lange Antwort":  {[]llm.CompletionResponse{lang, lang}, 2, []int{maxAusgabe, 0}, "viel", maxAusgabe},
		"im Kreis":       {[]llm.CompletionResponse{kreis, gut}, 2, []int{maxAusgabe, maxAusgabe}, "ja", 5},
		"zweimal":        {[]llm.CompletionResponse{kreis, kreis, gut}, 3, []int{maxAusgabe, maxAusgabe, 0}, "ja", 5},
	} {
		x := &folge{antworten: f.antworten}
		b := &begrenzt{Client: x}
		var letzte llm.CompletionResponse
		for i := range f.aufrufe {
			letzte, _ = b.Stream(t.Context(), llm.CompletionRequest{}, func(string) {})
			if i < f.aufrufe-1 && letzte.Content != "" {
				t.Errorf("%s: der abgeschnittene Teil gilt als Antwort", name)
			}
		}
		if letzte.Content != f.ende || letzte.OutputTokens != f.aus || len(x.grenzen) != len(f.grenzen) {
			t.Errorf("%s: %+v %v", name, letzte, x.grenzen)
			continue
		}
		for i := range f.grenzen {
			if x.grenzen[i] != f.grenzen[i] {
				t.Errorf("%s: Grenzen %v, will %v", name, x.grenzen, f.grenzen)
			}
		}
	}
	eigene, x := 50, &folge{antworten: []llm.CompletionResponse{lang}}
	if r, _ := (&begrenzt{Client: x}).Complete(t.Context(), llm.CompletionRequest{MaxTokens: &eigene}); r.Content != "viel" || x.grenzen[0] != 50 {
		t.Error("eine eigene Grenze gilt", r, x.grenzen)
	}
}
