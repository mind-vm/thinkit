// Package attrappe spielt in Tests das Sprachmodell.
package attrappe

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"testing"

	"connectrpc.com/connect"

	"github.com/mind-vm/thinkit/llm"

	"github.com/mind-vm/thinkit/assistent"
	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
	"github.com/mind-vm/thinkit/assistent/gen/assistent/v1/assistentv1connect"
)

// Drehbuch antwortet mit einem Skript je Aufruf, das letzte wiederholt sich.
type Drehbuch struct {
	mu       sync.Mutex
	skripte  []string
	n        int
	gesehen  []string
	Blockade chan struct{} // solange offen, antwortet es nicht
}

func (d *Drehbuch) Modell() *assistent.Modell {
	return &assistent.Modell{LLM: d, Name: "drehbuch", Hinweis: "nur ein Test"}
}

// Spiele beginnt von vorn. Was mit "Text:" anfängt, kommt ohne Skript an.
func (d *Drehbuch) Spiele(skripte ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.skripte, d.n, d.gesehen = skripte, 0, nil
}

// Gesehen ist, was das Modell bei jedem Aufruf bekam, als JSON.
func (d *Drehbuch) Gesehen() []string { d.mu.Lock(); defer d.mu.Unlock(); return d.gesehen }

func (d *Drehbuch) Name() string { return "drehbuch" }
func (d *Drehbuch) Complete(ctx context.Context, r llm.CompletionRequest) (llm.CompletionResponse, error) {
	return d.Stream(ctx, r, nil)
}
func (d *Drehbuch) Stream(ctx context.Context, r llm.CompletionRequest, _ func(string)) (llm.CompletionResponse, error) {
	if d.Blockade != nil {
		select {
		case <-d.Blockade:
		case <-ctx.Done():
			return llm.CompletionResponse{}, ctx.Err()
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	b, _ := json.Marshal(r.Messages)
	d.gesehen = append(d.gesehen, string(b))
	s := d.skripte[min(d.n, len(d.skripte)-1)]
	d.n++
	if t, ok := strings.CutPrefix(s, "Text:"); ok {
		s = t
	} else {
		s = "```python\n" + s + "\n```"
	}
	return llm.CompletionResponse{Content: s, InputTokens: 10, OutputTokens: 5, FinishReason: "stop"}, nil
}

var linkZiel = regexp.MustCompile(`\]\((/[^)\s]*)`)

// Links sind alle Verweise in die App, aus der Antwort und aus den Blöcken: Auch Zellen einer Tabelle zeigen sie an.
func Links(r *v1.Turn) (out []string) {
	var suche func(v any)
	suche = func(v any) {
		switch v := v.(type) {
		case string:
			for _, m := range linkZiel.FindAllStringSubmatch(v, -1) {
				out = append(out, m[1])
			}
		case []any:
			for _, x := range v {
				suche(x)
			}
		case map[string]any:
			for _, x := range v {
				suche(x)
			}
		}
	}
	suche(r.GetAnswer())
	for _, b := range r.GetBlocks() {
		var v any
		_ = json.Unmarshal([]byte(b.Json), &v)
		suche(v)
	}
	return out
}

// Ablauf ist, was bei einer Frage ankam. Arten ist je Ereignis ein Buchstabe: s begonnen, a Aufruf, b Block, f fertig.
type Ablauf struct {
	Gespraech, Arten string
	Runde            *v1.Turn
}

// Frage stellt eine Frage und wartet die Antwort ab.
func Frage(t *testing.T, c assistentv1connect.AssistantServiceClient, gespraech, text, seite string) (Ablauf, error) {
	t.Helper()
	st, err := c.Ask(t.Context(), connect.NewRequest(&v1.AskRequest{ConversationId: gespraech, Question: text, TimeZone: "Europe/Berlin", Page: seite}))
	if err != nil {
		return Ablauf{}, err
	}
	defer st.Close()
	var out Ablauf
	for st.Receive() {
		switch e := st.Msg().Event.(type) {
		case *v1.AskResponse_Started:
			out.Gespraech = e.Started.Id
			out.Arten += "s"
		case *v1.AskResponse_Call:
			out.Arten += "a"
		case *v1.AskResponse_Blocks:
			out.Arten += "b"
		case *v1.AskResponse_Done:
			out.Runde = e.Done
			out.Arten += "f"
		}
	}
	return out, st.Err()
}
