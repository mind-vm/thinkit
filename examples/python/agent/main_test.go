package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/llm"
	"github.com/mind-vm/thinkit/python"
)

func TestMain(m *testing.M) {
	python.WorkerMain()
	os.Exit(m.Run())
}

// script plays the model.
type script struct{ replies []string }

func (*script) Name() string { return "script" }
func (s *script) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return s.Stream(ctx, r, nil)
}
func (s *script) Stream(_ context.Context, r llm.CompletionRequest, _ func(string)) (llm.CompletionResponse, error) {
	if !strings.Contains(r.Messages[0].Content, "orders") {
		return llm.CompletionResponse{}, errors.New("the model is not told about orders")
	}
	if len(s.replies) == 0 {
		return llm.CompletionResponse{}, errors.New("no replies left")
	}
	x := s.replies[0]
	s.replies = s.replies[1:]
	return llm.CompletionResponse{Content: "```python\n" + x + "\n```"}, nil
}

func TestAsk(t *testing.T) {
	for who, want := range map[string]string{"anna": "Miller: 160.0", "ben": "Jones: 15.0"} {
		got, err := ask(context.WithValue(t.Context(), user{}, who), &script{[]string{
			"rows = orders.list()\nprint(len(rows))",
			"sums = {}\nfor o in rows:\n    sums[o['customer']] = sums.get(o['customer'], 0) + o['total']\nbest = max(sums, key=sums.get)\nanswer(f'{best}: {float(sums[best])}')",
		}}, "Which customer spent the most?", io.Discard)
		if err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", who, got, err, want)
		}
	}
}
