package assistent_test

import (
	"log/slog"
	"net/http"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/mind-vm/thinkit/assistent"
	"github.com/mind-vm/thinkit/assistent/attrappe"
	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
	"github.com/mind-vm/thinkit/llm"
)

func namen(s *tracetest.SpanRecorder) map[string]bool {
	out := map[string]bool{}
	for _, x := range s.Ended() {
		out[x.Name()] = true
	}
	return out
}

// Spans bekommt nur, wen die App angibt. Ohne Angabe auch nicht der globale Provider: Er könnte Inhalte verschicken.
func TestSpuren(t *testing.T) {
	global, eigen := tracetest.NewSpanRecorder(), tracetest.NewSpanRecorder()
	vorher := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(global)))
	t.Cleanup(func() { otel.SetTracerProvider(vorher) })
	spuren := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(eigen))

	m := &attrappe.Drehbuch{}
	frage := func(c *assistent.Config) {
		t.Helper()
		m.Spiele("answer('ja')")
		if x, err := attrappe.Frage(t, startenMit(t, m.Modell(), c)("anna"), "", "?", "/"); err != nil || x.Runde.Answer != "ja" {
			t.Fatalf("%+v %v", x.Runde, err)
		}
	}
	frage(&assistent.Config{})
	if n := len(global.Ended()) + len(eigen.Ended()); n != 0 {
		t.Fatalf("%d Spans ohne Angabe", n)
	}
	frage(&assistent.Config{Spuren: spuren})
	if n := namen(eigen); !n["agentloop.run"] || !n["gpy.run"] {
		t.Errorf("Seitenleiste: %v", n)
	}
	eigen.Reset()
	if _, err := assistent.Beantworten(t.Context(), assistent.Frage{LLM: &wortweise{antworten: []string{"Hallo."}}, Verlauf: []llm.Message{{Role: "user", Content: "?"}}, Log: slog.New(slog.DiscardHandler), Spuren: spuren,
		Text: func(string) {}, Verwerfen: func() {}, Stand: func([]*v1.Call, []*v1.Block) {}}); err != nil {
		t.Fatal(err)
	}
	if n := namen(eigen); !n["agentloop.run"] {
		t.Errorf("Beantworten: %v", n)
	}
	if n := len(global.Ended()); n != 0 {
		t.Errorf("%d Spans beim globalen Provider", n)
	}
}

type zaehler struct{ n int }

func (z *zaehler) RoundTrip(*http.Request) (*http.Response, error) {
	z.n++
	return nil, http.ErrServerClosed
}

// Die App kann jeden Aufruf nach außen begleiten, zum Modell und zu anderen Apps.
func TestHuelle(t *testing.T) {
	z := &zaehler{}
	_, _ = assistent.ModellClient(func(http.RoundTripper) http.RoundTripper { return z }).Get("http://modell.invalid")
	_, _ = assistent.App{URL: "http://app.invalid", Transport: z}.Fuer(t.Context(), "anna")
	if z.n != 2 {
		t.Errorf("%d von 2 Aufrufen", z.n)
	}
	if assistent.ModellClient(nil).Transport == nil {
		t.Error("ohne Hülle fehlt die lange Wartezeit")
	}
}
