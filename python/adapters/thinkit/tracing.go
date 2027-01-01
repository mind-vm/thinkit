package thinkit

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/mind-vm/thinkit/python"
)

// A script that runs below a recorded span, such as the one of the agent loop,
// gets the span gpy.run with what it used, and below it gpy.call for each of
// its first calls. There is nothing to configure: without a recorded span
// there are none.
//
// They never contain what the script, its arguments, its output or its errors
// say. That can come from a document or a mailbox, and spans leave the
// application.
const (
	tracerName = "github.com/mind-vm/thinkit/python/adapters/thinkit"
	spanRun    = "gpy.run"
	spanCall   = "gpy.call"

	maxCallSpans = 100 // per run; gpy.host_calls has the number of all
)

func tracer(ctx context.Context) (trace.Tracer, bool) {
	s := trace.SpanFromContext(ctx)
	if !s.IsRecording() {
		return nil, false
	}
	return s.TracerProvider().Tracer(tracerName), true
}

// traceRun starts the span of a run. halted is what stopped the sandbox, if
// anything did.
func traceRun(ctx context.Context, script string) (context.Context, func(res *python.Result, err, halted error)) {
	t, ok := tracer(ctx)
	if !ok {
		return ctx, func(*python.Result, error, error) {}
	}
	ctx, span := t.Start(ctx, spanRun)
	return ctx, func(res *python.Result, err, halted error) {
		defer span.End()
		u := res.Usage
		span.SetAttributes(
			attribute.Int64("gpy.wait_us", res.Wait.Microseconds()),
			attribute.Int64("gpy.check_us", u.CheckTime.Microseconds()),
			attribute.Int64("gpy.exec_us", u.ExecTime.Microseconds()),
			attribute.Int64("gpy.host_us", u.HostTime.Microseconds()),
			attribute.Int64("gpy.steps", u.Steps),
			attribute.Int64("gpy.memory.peak_bytes", u.PeakMemory),
			attribute.Int64("gpy.memory.allocated_bytes", u.Allocated),
			attribute.Int("gpy.host_calls", u.HostCalls),
			attribute.Int("gpy.output_bytes", u.OutputBytes),
		)
		if u.CPUTime > 0 { // not measured in this process
			span.SetAttributes(attribute.Int64("gpy.cpu_us", u.CPUTime.Microseconds()))
		}
		if halted != nil { // it waits for a person, say, or the sandbox ended it
			span.SetAttributes(attribute.String("gpy.outcome", "halted"))
			return
		}
		what, detail, line := outcome(err, script)
		span.SetAttributes(attribute.String("gpy.outcome", what))
		if err == nil {
			return
		}
		if detail != "" {
			span.SetAttributes(attribute.String("gpy.outcome.detail", detail))
			what += ": " + detail
		}
		if line > 0 {
			span.SetAttributes(attribute.Int("gpy.line", line))
		}
		span.SetStatus(codes.Error, what)
	}
}

// exceptions are the ones of Python, whose names say nothing about the data.
var exceptions = map[string]bool{
	"ArithmeticError": true, "AssertionError": true, "AttributeError": true, "BaseException": true,
	"BufferError": true, "ConnectionError": true, "DeprecationWarning": true, "EOFError": true,
	"Exception": true, "FileExistsError": true, "FileNotFoundError": true, "FloatingPointError": true,
	"GeneratorExit": true, "ImportError": true, "IndentationError": true, "IndexError": true, "KeyError": true,
	"KeyboardInterrupt": true, "LookupError": true, "MemoryError": true, "ModuleNotFoundError": true,
	"NameError": true, "NotImplementedError": true, "OSError": true, "OverflowError": true,
	"PermissionError": true, "RecursionError": true, "ReferenceError": true, "RuntimeError": true,
	"RuntimeWarning": true, "StopIteration": true, "SyntaxError": true, "SystemError": true, "SystemExit": true,
	"TimeoutError": true, "TypeError": true, "UnboundLocalError": true, "UnicodeDecodeError": true,
	"UnicodeEncodeError": true, "UnicodeError": true, "UserWarning": true, "ValueError": true, "Warning": true,
	"ZeroDivisionError": true,
}

// outcome names how a run ended, in words of our own.
func outcome(err error, script string) (what, detail string, line int) {
	var (
		se *python.ScriptError
		ce *python.CheckError
		le *python.LimitError
		we *python.WorkerError
		ie *python.InternalError
		qe *python.QuotaError
	)
	switch {
	case err == nil:
		return "ok", "", 0
	case errors.As(err, &se):
		detail = "other" // the script can name its own classes as it likes
		if exceptions[se.Type] {
			detail = se.Type
		}
		for _, t := range se.Traceback {
			if t.File == script { // and not in a module it uses
				line = t.Line
			}
		}
		return "exception", detail, line
	case errors.As(err, &ce):
		for _, d := range ce.Diagnostics {
			if d.Error {
				line = d.Line
				break
			}
		}
		return "check", "", line
	case errors.As(err, &le):
		return "limit", string(le.Kind), 0
	case errors.As(err, &we):
		return "worker", "", 0
	case errors.As(err, &ie):
		return "internal", "", 0
	case errors.Is(err, python.ErrBusy), errors.As(err, &qe):
		return "rejected", "", 0
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "limit", "canceled", 0
	}
	return "error", "", 0
}

// traceCall starts the span of a call. The function it returns ends it.
func (r *Runner) traceCall(ctx context.Context, name string) func(*error) {
	t, ok := tracer(ctx)
	if !ok || r.run.calls >= maxCallSpans {
		return func(*error) {}
	}
	r.run.calls++
	attrs := []attribute.KeyValue{attribute.String("gpy.call.name", name)}
	for _, s := range python.CallSites(ctx) {
		if s.File == r.run.name {
			attrs = append(attrs, attribute.Int("gpy.line", s.Line))
			break
		}
	}
	_, span := t.Start(ctx, spanCall, trace.WithAttributes(attrs...))
	return func(err *error) {
		if *err != nil && r.run.halted == nil {
			span.SetStatus(codes.Error, "failed")
		}
		span.End()
	}
}
