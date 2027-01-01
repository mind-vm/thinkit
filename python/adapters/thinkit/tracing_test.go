package thinkit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/mind-vm/thinkit/python"
	"github.com/mind-vm/thinkit/sandbox"
)

func TestTracing(t *testing.T) {
	pool := newPool(t)
	run := func(script string, traced bool) (gpyRun *tracetest.SpanStub, calls []tracetest.SpanStub, all string) {
		t.Helper()
		l, err := NewLanguage(Config{Pool: pool, Limits: python.Limits{Steps: 1_000_000}, Funcs: []Func{
			{Name: "shop.price", Signature: "def price(name: str) -> int"},
			{Name: "shop.wait", Signature: "def wait() -> int"},
		}})
		if err != nil {
			t.Fatal(err)
		}
		sb := sandbox.New(sandbox.Pack{Name: "shop", Funcs: []sandbox.FuncSpec{
			{Name: "shop.price", Class: sandbox.Compute, Handler: func(c sandbox.Call) (any, error) {
				if c.String(0) == "secret-bad" {
					return nil, errors.New("secret-reason")
				}
				return 3, nil
			}},
			{Name: "shop.wait", Class: sandbox.Compute, Handler: func(c sandbox.Call) (any, error) { return nil, sandbox.Suspend(sandbox.SuspendApproval, nil) }},
		}})
		exp := tracetest.NewInMemoryExporter()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
		ctx := context.Background()
		if traced {
			c, parent := tp.Tracer("test").Start(ctx, "parent")
			defer parent.End()
			ctx = c
		}
		_, _, _ = l.Run(ctx, sb, script, nil, 0)
		spans := exp.GetSpans()
		for i, s := range spans {
			if s.Name == spanRun {
				gpyRun = &spans[i]
			}
		}
		for _, s := range spans {
			if s.Name == spanCall {
				if s.Parent.SpanID() != gpyRun.SpanContext.SpanID() {
					t.Errorf("%s: call below another span", script)
				}
				calls = append(calls, s)
			}
		}
		return gpyRun, calls, fmt.Sprintf("%+v", spans)
	}
	attrs := func(s *tracetest.SpanStub) map[string]string {
		m := map[string]string{}
		for _, a := range s.Attributes {
			m[string(a.Key)] = a.Value.Emit()
		}
		return m
	}

	for _, c := range []struct {
		script, outcome, detail, line string
		calls                         int
	}{
		{"n = shop.price('secret-name')\nprint('secret-output', n)", "ok", "", "", 1},
		{"\nraise ValueError('secret-text')", "exception", "ValueError", "2", 0},
		{"class SecretName(Exception): pass\nraise SecretName('secret-text')", "exception", "other", "2", 0},
		{"\n\nshop.price('secret-bad')", "exception", "RuntimeError", "3", 1},
		{"x = 1\nsecret_variable", "check", "", "2", 0},
		{"while True: pass", "limit", "steps", "", 0},
		{"for i in range(250): shop.price('secret-name')", "ok", "", "", maxCallSpans},
	} {
		s, calls, all := run(c.script, true)
		if s == nil {
			t.Fatalf("%s: no span", c.script)
		}
		a := attrs(s)
		if a["gpy.outcome"] != c.outcome || a["gpy.outcome.detail"] != c.detail || a["gpy.line"] != c.line || len(calls) != c.calls || (s.Status.Code == codes.Error) != (c.outcome != "ok") {
			t.Errorf("%s: %v, %d calls, status %v", c.script, a, len(calls), s.Status)
		}
		if low := strings.ToLower(all); strings.Contains(low, "secret") {
			t.Errorf("%s: the spans tell: %s", c.script, all)
		}
		if c.outcome != "check" && (a["gpy.steps"] == "0" || a["gpy.memory.peak_bytes"] == "0" || a["gpy.exec_us"] == "0") || a["gpy.check_us"] == "0" {
			t.Errorf("%s: not measured: %v", c.script, a)
		}
		if c.calls == maxCallSpans && a["gpy.host_calls"] != "250" {
			t.Errorf("host calls: %v", a)
		}
	}
	if s, _, _ := run("shop.wait()", true); s == nil || attrs(s)["gpy.outcome"] != "halted" || s.Status.Code == codes.Error {
		t.Errorf("suspended: %+v", s)
	}
	if s, _, all := run("shop.price('x')", false); s != nil {
		t.Errorf("without a parent: %s", all)
	}
}
