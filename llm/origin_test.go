package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOriginHeaders(t *testing.T) {
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()

	for name, c := range map[string]struct {
		on           bool
		o            Origin
		tags, person string
	}{
		"off":      {false, Origin{"a", "1", "42"}, "", ""},
		"nothing":  {true, Origin{}, "", ""},
		"all":      {true, Origin{"rechnungspruefung", "r-1", "42"}, "agent=rechnungspruefung,lauf=r-1", "42"},
		"escaped":  {true, Origin{Agent: "Prüfung, a=b +1"}, "agent=Pr%C3%BCfung%2C%20a%3Db%20%2B1", ""},
		"rejected": {true, Origin{Agent: strings.Repeat("x", 129), Run: "1", Person: "a b"}, "lauf=1", ""},
		"newline":  {true, Origin{Person: "4\r\nX: y"}, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			client, err := NewOpenAI(Config{APIKey: "k", BaseURL: srv.URL, OriginHeaders: c.on})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.Complete(WithOrigin(t.Context(), c.o), CompletionRequest{Messages: []Message{{Role: "user", Content: "?"}}}); err != nil {
				t.Fatal(err)
			}
			if tags, person := got.Get("X-NeoGW-Merkmale"), got.Get("X-NeoGW-Mitglied"); tags != c.tags || person != c.person {
				t.Errorf("got %q and %q, want %q and %q", tags, person, c.tags, c.person)
			}
		})
	}
}

func TestWithOriginKeepsWhatIsKnown(t *testing.T) {
	ctx := WithOrigin(context.Background(), Origin{Agent: "outer", Person: "42"})
	if o := OriginFrom(WithOrigin(ctx, Origin{Agent: "inner", Run: "1"})); o != (Origin{"inner", "1", "42"}) {
		t.Errorf("got %+v", o)
	}
}
