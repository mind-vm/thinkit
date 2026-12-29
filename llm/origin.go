package llm

import (
	"context"
	"net/http"
	"net/url"
	"strings"
)

// Origin says on whose behalf a model call is made, so that a gateway can
// attribute its cost.
type Origin struct {
	Agent  string // what is calling: an agent's or workflow's name
	Run    string // the one execution of it
	Person string // the person's ID at the identity provider
}

type originKey struct{}

// WithOrigin adds o to ctx. Empty fields keep what ctx already says.
func WithOrigin(ctx context.Context, o Origin) context.Context {
	was := OriginFrom(ctx)
	if o.Agent == "" {
		o.Agent = was.Agent
	}
	if o.Run == "" {
		o.Run = was.Run
	}
	if o.Person == "" {
		o.Person = was.Person
	}
	return context.WithValue(ctx, originKey{}, o)
}

// OriginFrom is what WithOrigin put into ctx.
func OriginFrom(ctx context.Context) Origin {
	o, _ := ctx.Value(originKey{}).(Origin)
	return o
}

const maxOriginValue = 128 // the gateway rejects a call with a longer one

// setHeaders writes o the way gateway reads it. A value the gateway would
// reject is left out: attribution must never fail a call.
func (o Origin) setHeaders(h http.Header) {
	var tags []string
	for _, t := range [][2]string{{"agent", o.Agent}, {"lauf", o.Run}} {
		if t[1] != "" && len(t[1]) <= maxOriginValue {
			tags = append(tags, t[0]+"="+strings.ReplaceAll(url.QueryEscape(t[1]), "+", "%20"))
		}
	}
	if len(tags) > 0 {
		h.Set("X-NeoGW-Merkmale", strings.Join(tags, ","))
	}
	bad := func(r rune) bool { return r <= ' ' || r > '~' || r == ',' }
	if o.Person != "" && len(o.Person) <= maxOriginValue && !strings.ContainsFunc(o.Person, bad) {
		h.Set("X-NeoGW-Mitglied", o.Person)
	}
}
