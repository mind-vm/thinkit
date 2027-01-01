package assistent

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
	"github.com/mind-vm/thinkit/assistent/gen/assistent/v1/assistentv1connect"
)

// Eine App bietet ihre Funktionen einer anderen an, die im Namen ihrer Personen fragt. Dem Modell angeboten wird nur
// Lesen. Einen Entwurf kann allein die Person ablegen, mit einem Knopf. Und
// geprüft wird wie immer hier: Die andere App sagt, wer fragt, und nicht, was die Person darf.

// ErrKeinKonto heißt, die Person hat in der App kein Konto oder darf nicht hinein.
var ErrKeinKonto = errors.New("In dieser App hat die Person kein Konto.")

// FernPfad beginnt jede Anfrage an FernHandler. Sie weist sich selbst aus und gehört vor die Anmeldung der App.
const FernPfad = "/" + assistentv1connect.FunctionServiceName + "/"

func (d *Dienst) fern() []Funktion {
	return slices.DeleteFunc(slices.Clone(d.Funktionen), func(f Funktion) bool { return f.Schreibt || f.NurHier || istHilfe(f.Name) })
}

// FernHandler bedient FernPfad. als gibt dem Kontext die Person, so wie die Anmeldung der App es täte, und liefert
// ErrKeinKonto, wenn es sie nicht gibt. subject ist ihre Nummer in der gemeinsamen Anmeldung. Ohne Schlüssel gibt es das Angebot nicht.
func (d *Dienst) FernHandler(schluessel string, als func(ctx context.Context, subject string) (context.Context, error)) http.Handler {
	if schluessel == "" {
		return http.NotFoundHandler()
	}
	_, h := assistentv1connect.NewFunctionServiceHandler(fernDienst{d, als})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		geheim, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(geheim), []byte(schluessel)) != 1 {
			_ = connect.NewErrorWriter().Write(w, r, connect.NewError(connect.CodeUnauthenticated, errors.New("falscher Schlüssel")))
			return
		}
		h.ServeHTTP(w, r)
	})
}

type fernDienst struct {
	d   *Dienst
	als func(context.Context, string) (context.Context, error)
}

func (s fernDienst) person(ctx context.Context, subject string) (context.Context, error) {
	out, err := s.als(ctx, subject)
	if errors.Is(err, ErrKeinKonto) {
		return nil, connect.NewError(connect.CodeNotFound, ErrKeinKonto)
	}
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	return out, nil
}

// Entwuerfe nimmt Texte als Entwurf entgegen. Der Kontext trägt die Person.
type Entwuerfe struct {
	// Angaben nennt die üblichen Arten und die Rollen, die man als Leser angeben kann.
	Angaben func(ctx context.Context) (arten, rollen []string, err error)
	// Ablegen liefert den Pfad in der App. Eine Meldung für die Person ist ein Fehler.
	Ablegen func(ctx context.Context, e Entwurf) (pfad string, err error)
}

type Entwurf struct {
	Titel, Art, Text string
	Rollen           []string
	Schluessel       string // derselbe legt nichts doppelt ab
}

var errKeineEntwuerfe = errors.New("Diese App nimmt keine Entwürfe.")

func (s fernDienst) entwuerfe(ctx context.Context, subject string) (context.Context, error) {
	if s.d.Entwuerfe == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errKeineEntwuerfe)
	}
	return s.person(ctx, subject)
}

func (s fernDienst) GetDraftForm(ctx context.Context, r *connect.Request[v1.GetDraftFormRequest]) (*connect.Response[v1.GetDraftFormResponse], error) {
	als, err := s.entwuerfe(ctx, r.Msg.Subject)
	if err != nil {
		return nil, err
	}
	arten, rollen, err := s.d.Entwuerfe.Angaben(als)
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	return connect.NewResponse(&v1.GetDraftFormResponse{Kinds: arten, Roles: rollen}), nil
}

func (s fernDienst) SaveDraft(ctx context.Context, r *connect.Request[v1.SaveDraftRequest]) (*connect.Response[v1.SaveDraftResponse], error) {
	als, err := s.entwuerfe(ctx, r.Msg.Subject)
	if err != nil {
		return nil, err
	}
	pfad, err := s.d.Entwuerfe.Ablegen(als, Entwurf{Titel: r.Msg.Title, Art: r.Msg.Kind, Text: r.Msg.Text, Rollen: r.Msg.Roles, Schluessel: r.Msg.Key})
	var f Fehler
	if errors.As(err, &f) {
		return nil, connect.NewError(connect.CodeInvalidArgument, f)
	}
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	return connect.NewResponse(&v1.SaveDraftResponse{Path: pfad}), nil
}

func (s fernDienst) ListFunctions(ctx context.Context, r *connect.Request[v1.ListFunctionsRequest]) (*connect.Response[v1.ListFunctionsResponse], error) {
	als, err := s.person(ctx, r.Msg.Subject)
	if err != nil {
		return nil, err
	}
	auftrag := s.d.Auftrag
	if stand := s.d.stand(als); stand != "" {
		auftrag += "\n" + stand
	}
	res := &v1.ListFunctionsResponse{Name: s.d.Name, Instructions: auftrag, Drafts: s.d.Entwuerfe != nil}
	for _, f := range s.d.fern() {
		res.Functions = append(res.Functions, &v1.Function{Name: f.Name, Signature: f.Signatur, Doc: f.Doku})
	}
	return connect.NewResponse(res), nil
}

func (s fernDienst) CallFunction(ctx context.Context, r *connect.Request[v1.CallFunctionRequest]) (*connect.Response[v1.CallFunctionResponse], error) {
	als, err := s.person(ctx, r.Msg.Subject)
	if err != nil {
		return nil, err
	}
	l := s.d.fern()
	i := slices.IndexFunc(l, func(f Funktion) bool { return f.Name == r.Msg.Name })
	var args []any
	if i < 0 || json.Unmarshal([]byte(r.Msg.Arguments), &args) != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, Fehler("there is no such function"))
	}
	v, err := l[i].Aufruf(Aufruf{Context: als, args: args, Zeige: func(string, any) {}})
	var f Fehler
	if errors.As(err, &f) {
		return nil, connect.NewError(connect.CodeInvalidArgument, f)
	}
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	return connect.NewResponse(&v1.CallFunctionResponse{Result: string(b)}), nil
}

// FindEmptyPages prüft höchstens so viele Seiten, wie eine Antwort sinnvoll nennt.
func (s fernDienst) FindEmptyPages(ctx context.Context, r *connect.Request[v1.FindEmptyPagesRequest]) (*connect.Response[v1.FindEmptyPagesResponse], error) {
	als, err := s.person(ctx, r.Msg.Subject)
	if err != nil {
		return nil, err
	}
	if s.d.Leer == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("Diese App prüft ihre Seiten nicht."))
	}
	leer, err := leereSeiten(als, s.d.Leer, r.Msg.Paths)
	if err != nil {
		return nil, s.d.uebersetze(ctx, err)
	}
	return connect.NewResponse(&v1.FindEmptyPagesResponse{Paths: leer}), nil
}

// App ist eine andere App, deren Funktionen man für eine Person benutzt.
type App struct {
	ID         string // kurz und klein, steht in Verweisen: /ablage/d/…
	URL        string // unter der dieser Server sie erreicht
	Link       string // unter der Menschen sie öffnen
	Schluessel string
	Transport  http.RoundTripper // nil: der übliche
}

// Angebot ist, was eine App einer Person bietet.
type Angebot struct {
	App        App
	Name       string
	Auftrag    string
	Funktionen []Funktion
	Entwuerfe  bool // nimmt Entwürfe, siehe App.Ablegen

	leer func(ctx context.Context, pfade []string) ([]string, error) // siehe Config.Leer, die Pfade beginnen mit der App
}

func (a App) dienst() assistentv1connect.FunctionServiceClient {
	c := &http.Client{Timeout: time.Minute, Transport: a.Transport}
	return assistentv1connect.NewFunctionServiceClient(c, strings.TrimRight(a.URL, "/"), connect.WithReadMaxBytes(64<<20))
}

func ruf[T any](a App, x *T) *connect.Request[T] {
	r := connect.NewRequest(x)
	r.Header().Set("Authorization", "Bearer "+a.Schluessel)
	return r
}

// Fuer fragt die App, was sie der Person bietet. ErrKeinKonto heißt, sie hat dort keines.
func (a App) Fuer(ctx context.Context, subject string) (Angebot, error) {
	kurz, ende := context.WithTimeout(ctx, 5*time.Second)
	defer ende()
	r, err := a.dienst().ListFunctions(kurz, ruf(a, &v1.ListFunctionsRequest{Subject: subject}))
	if connect.CodeOf(err) == connect.CodeNotFound && connect.IsWireError(err) {
		return Angebot{App: a}, ErrKeinKonto
	}
	if err != nil {
		return Angebot{App: a}, err
	}
	// In ihren Texten sind Verweise Pfade in der App. Hier muss dabeistehen, in welcher.
	out := Angebot{App: a, Name: r.Msg.Name, Entwuerfe: r.Msg.Drafts, Auftrag: strings.ReplaceAll(r.Msg.Instructions, "](/", "](/"+a.ID+"/") +
		"\nFrom here you can only read: a function named above but not declared below does not exist."}
	out.leer = func(ctx context.Context, pfade []string) ([]string, error) {
		vorn := "/" + a.ID
		innen := make([]string, len(pfade))
		for i, p := range pfade {
			innen[i] = strings.TrimPrefix(p, vorn)
		}
		r, err := a.dienst().FindEmptyPages(ctx, ruf(a, &v1.FindEmptyPagesRequest{Subject: subject, Paths: innen}))
		if connect.CodeOf(err) == connect.CodeUnimplemented {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var l []string
		for _, p := range r.Msg.Paths {
			l = append(l, vorn+p)
		}
		return l, nil
	}
	for _, f := range r.Msg.Functions {
		out.Funktionen = append(out.Funktionen, Funktion{Name: f.Name, Signatur: f.Signature, Doku: f.Doc, Aufruf: func(x Aufruf) (any, error) {
			args, err := json.Marshal(append([]any{}, x.args...))
			if err != nil {
				return nil, err
			}
			r, err := a.dienst().CallFunction(x, ruf(a, &v1.CallFunctionRequest{Subject: subject, Name: f.Name, Arguments: string(args)}))
			var c *connect.Error
			if errors.As(err, &c) && c.Code() == connect.CodeInvalidArgument && connect.IsWireError(err) {
				return nil, Fehler(c.Message())
			}
			if err != nil {
				return nil, err
			}
			return json.RawMessage(r.Msg.Result), nil
		}})
	}
	return out, nil
}

// meldung macht aus einem Fehler der App den, den der Aufrufer versteht: ErrKeinKonto oder Fehler für die Person.
func meldung(err error) error {
	var c *connect.Error
	if !errors.As(err, &c) || !connect.IsWireError(err) {
		return err
	}
	switch c.Code() {
	case connect.CodeNotFound:
		return ErrKeinKonto
	case connect.CodeInvalidArgument, connect.CodeUnimplemented:
		return Fehler(c.Message())
	}
	return err
}

// Angaben fragt, was die Person zu einem Entwurf angeben kann.
func (a App) Angaben(ctx context.Context, subject string) (arten, rollen []string, err error) {
	r, err := a.dienst().GetDraftForm(ctx, ruf(a, &v1.GetDraftFormRequest{Subject: subject}))
	if err != nil {
		return nil, nil, meldung(err)
	}
	return r.Msg.Kinds, r.Msg.Roles, nil
}

// Ablegen legt einen Text der Person als Entwurf ab und liefert den Pfad in der App.
func (a App) Ablegen(ctx context.Context, subject string, e Entwurf) (pfad string, err error) {
	r, err := a.dienst().SaveDraft(ctx, ruf(a, &v1.SaveDraftRequest{Subject: subject, Title: e.Titel, Kind: e.Art, Text: e.Text, Roles: e.Rollen, Key: e.Schluessel}))
	if err != nil {
		return "", meldung(err)
	}
	return r.Msg.Path, nil
}
