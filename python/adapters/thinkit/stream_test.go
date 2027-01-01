package thinkit_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/agentloopmem"
	"github.com/mind-vm/thinkit/llm"
	"github.com/mind-vm/thinkit/python"
	"github.com/mind-vm/thinkit/python/adapters/thinkit"
	"github.com/mind-vm/thinkit/sandbox"
)

type byRune struct{ replies []string }

func (b *byRune) Name() string { return "by-rune" }
func (b *byRune) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return b.Stream(ctx, r, func(string) {})
}
func (b *byRune) Stream(_ context.Context, _ llm.CompletionRequest, on func(string)) (llm.CompletionResponse, error) {
	reply := b.replies[0]
	b.replies = b.replies[1:]
	for _, r := range reply {
		on(string(r))
	}
	return llm.CompletionResponse{Content: reply}, nil
}

// The streamer has to recognise the scripts of this language, not JavaScript.
func TestScriptIsNotStreamedAsProse(t *testing.T) {
	pool, err := python.NewPool(python.PoolConfig{Isolation: python.InProcess, MaxConcurrent: 1})
	if err != nil {
		t.Fatal(err)
	}
	lang, err := thinkit.NewLanguage(thinkit.Config{Pool: pool})
	if err != nil {
		t.Fatal(err)
	}
	const remark, answer = "Let me look at the data first, one moment please.\n", "The result is 42. In JavaScript:\n```js\n6 * 7\n```"
	l := agentloop.New(agentloop.Config{
		LLM: &byRune{[]string{remark + "```python\nprint(6 * 7)\n```", answer}}, Language: lang,
		Sessions: agentloopmem.NewSessionStore(nil), Steps: agentloopmem.NewStepStore(),
		Policy: sandbox.AllowAll, SandboxBuilder: &agentloop.DefaultSandboxBuilder{},
	})
	var turns []string
	var now strings.Builder
	res, err := l.Run(context.Background(), agentloop.RunRequest{SessionID: "s", Message: "6 * 7?", OnEvent: func(e agentloop.RunEvent) {
		switch e.Type {
		case "response_chunk":
			now.WriteString(e.Content)
		case "execute_js", "response":
			turns = append(turns, now.String())
			now.Reset()
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(turns) != 2 || turns[0] != remark || turns[1] != answer || res.FinalText != answer {
		t.Errorf("turns %q, final %q", turns, res.FinalText)
	}
}
