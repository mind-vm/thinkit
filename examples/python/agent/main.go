// Command agent answers questions about orders. The model writes Python that
// calls the functions below; the numbers are computed by the script, not
// guessed by the model.
//
//	OPENAI_API_KEY=... go run ./agent "Which customer spent the most?"
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mind-vm/thinkit/agentloop"
	"github.com/mind-vm/thinkit/agentloopmem"
	"github.com/mind-vm/thinkit/llm"
	"github.com/mind-vm/thinkit/python"
	"github.com/mind-vm/thinkit/python/adapters/thinkit"
	"github.com/mind-vm/thinkit/sandbox"
)

type user struct{}

// Everybody sees their own orders.
var orders = map[string][]any{
	"anna": {
		map[string]any{"id": "A-1", "customer": "Miller", "total": 120.0},
		map[string]any{"id": "A-2", "customer": "Smith", "total": 80.5},
		map[string]any{"id": "A-3", "customer": "Miller", "total": 40.0},
	},
	"ben": {map[string]any{"id": "B-1", "customer": "Jones", "total": 15.0}},
}

// What a function looks like to the model ...
var funcs = []thinkit.Func{{
	Name: "orders.list", Signature: "def list(customer: str = '') -> list[dict]",
	Doc: "The person's orders: {'id', 'customer', 'total': float}. Empty customer: all.",
}}

// ... and what it does. Class says what a call can change; a Policy decides
// with it, and could ask a person before a Write.
var pack = sandbox.Pack{Name: "orders", Description: "orders of the person", Funcs: []sandbox.FuncSpec{{
	Name: "orders.list", Class: sandbox.Read,
	Handler: func(c sandbox.Call) (any, error) {
		who, _ := c.Context().Value(user{}).(string)
		out := []any{}
		for _, o := range orders[who] {
			if name := c.String(0); name == "" || name == o.(map[string]any)["customer"] {
				out = append(out, o)
			}
		}
		return out, nil
	},
}}}

// persona is your part of the system prompt. Without the first sentence a
// model likes to answer with the bare value it computed.
const persona = "Answer a person: pass answer() one or two full sentences, never a bare number, list or dict. Amounts are in euros."

func main() {
	python.WorkerMain() // the pool starts this program again for its workers
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: agent <question>")
		os.Exit(2)
	}
	client, err := llm.NewOpenAI(llm.ConfigFromEnv())
	if err == nil {
		var answer string
		answer, err = ask(context.WithValue(context.Background(), user{}, "anna"), client, strings.Join(os.Args[1:], " "), os.Stderr)
		fmt.Println(answer)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// ask runs one question and writes the scripts of the model to log.
func ask(ctx context.Context, client llm.Client, question string, log io.Writer) (string, error) {
	pool, err := python.NewPool(python.PoolConfig{MaxConcurrent: 2})
	if err != nil {
		return "", err
	}
	defer pool.Close(ctx)
	language, err := thinkit.NewLanguage(thinkit.Config{Pool: pool, Funcs: funcs})
	if err != nil {
		return "", err
	}
	sessions := agentloopmem.NewSessionStore(nil)
	sessions.Put(agentloop.Session{ID: "example", SystemPrompt: persona})
	loop := agentloop.New(agentloop.Config{
		LLM:      client,
		Language: language,
		Sessions: sessions,
		Steps:    agentloopmem.NewStepStore(),
		// Only this pack. agentloop.DefaultCapabilities has fetch and http,
		// with which a text the model reads could send data away.
		SandboxBuilder: &agentloop.DefaultSandboxBuilder{Capabilities: []agentloop.Capability{{
			Name: "orders", AlwaysOn: true,
			Build: func(agentloop.BuildContext) ([]sandbox.Pack, error) { return []sandbox.Pack{pack}, nil },
		}}},
		MaxIterations: 8,
	})
	res, err := loop.Run(ctx, agentloop.RunRequest{
		SessionID: "example", Message: question,
		OnEvent: func(e agentloop.RunEvent) {
			if e.Type == "execute_js" { // a script, in any language
				fmt.Fprintf(log, "--- script\n%s\n", e.Content)
			}
		},
	})
	if err == nil && res.FinalText == "" {
		err = errors.New("no answer: " + string(res.Status))
	}
	return res.FinalText, err
}
