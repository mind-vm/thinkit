package llm

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// marked lists the messages of a sent request that carry a cache mark.
func marked(t *testing.T, body string) []int {
	t.Helper()
	var req struct {
		Messages []struct{ Content json.RawMessage }
	}
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	var out []int
	for i, m := range req.Messages {
		if strings.Contains(string(m.Content), `"cache_control":{"type":"ephemeral"}`) {
			out = append(out, i)
		}
	}
	return out
}

func TestCacheMarks(t *testing.T) {
	call := []ToolCall{{ID: "s00000001", Name: "python", Arguments: `{"code":"1"}`}}
	history := []Message{
		{Role: "system", Content: "rules"},
		{Role: "user", Content: "go"},
		{Role: "assistant", ToolCalls: call},
		{Role: "tool", ToolCallID: "s00000001", Content: "1"},
		{Role: "user", Content: "variables: a"},
	}
	image := []Message{history[0], {Role: "user", Content: "look", Images: []Image{{MIMEType: "image/png", Data: []byte("x")}}}}
	for name, tc := range map[string]struct {
		model    string
		messages []Message
		stable   int
		off      bool
		want     []int
	}{
		"system and the end of the stable part": {model: "claude-opus-5.5", messages: history, stable: 4, want: []int{0, 3}},
		"a gateway's name for the model":        {model: "anthropic/Claude-Sonnet-5-6", messages: history, stable: 4, want: []int{0, 3}},
		"a call without prose cannot carry it":  {model: "claude-opus-5.5", messages: history, stable: 3, want: []int{0, 1}},
		"only the system prompt is stable":      {model: "claude-opus-5.5", messages: history, stable: 1, want: []int{0}},
		"a message with an image":               {model: "claude-opus-5.5", messages: image, stable: 2, want: []int{0, 1}},
		"more than there is":                    {model: "claude-opus-5.5", messages: history, stable: 99, want: []int{0, 4}},
		"nobody said what is stable":            {model: "claude-opus-5.5", messages: history},
		"switched off":                          {model: "claude-opus-5.5", messages: history, stable: 4, off: true},
		"another model":                         {model: "glm-5.3-flash", messages: history, stable: 4},
	} {
		t.Run(name, func(t *testing.T) {
			c, sent := toolServer(t, "application/json", `{"choices":[{"message":{"content":"ok"}}]}`)
			c.(*openAIClient).noCacheMarks = tc.off
			req := CompletionRequest{Model: tc.model, Messages: tc.messages, StablePrefix: tc.stable}
			if _, err := c.Complete(context.Background(), req); err != nil {
				t.Fatal(err)
			}
			got, want := marked(t, (*sent)[0]), tc.want
			if len(got) != len(want) {
				t.Fatalf("marks on %v, want %v:\n%s", got, want, (*sent)[0])
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("marks on %v, want %v", got, want)
				}
			}
			if len(want) == 0 {
				// Not merely unmarked: the request is the bytes it always was.
				req.StablePrefix = 0
				if _, err := c.Complete(context.Background(), req); err != nil {
					t.Fatal(err)
				}
				if (*sent)[0] != (*sent)[1] {
					t.Errorf("the request changed:\n%s\n%s", (*sent)[0], (*sent)[1])
				}
			}
		})
	}
}
