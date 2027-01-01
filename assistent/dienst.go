package assistent

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"

	v1 "github.com/mind-vm/thinkit/assistent/gen/assistent/v1"
	"github.com/mind-vm/thinkit/assistent/gen/assistent/v1/assistentv1connect"
)

// Handler bedient die Seitenleiste. Angemeldet und vor fremden Seiten geschützt sein muss die Anfrage schon.
func (d *Dienst) Handler(opt ...connect.HandlerOption) (string, http.Handler) {
	return assistentv1connect.NewAssistantServiceHandler(dienst{d}, opt...)
}

type dienst struct{ d *Dienst }

func antwort[T any](d *Dienst, ctx context.Context, x *T, err error) (*connect.Response[T], error) {
	if err != nil {
		return nil, d.uebersetze(ctx, err)
	}
	return connect.NewResponse(x), nil
}

func (d *Dienst) uebersetze(ctx context.Context, err error) error {
	var f Fehler
	switch {
	case errors.Is(err, errUnbekannt):
		return connect.NewError(connect.CodeNotFound, err)
	case errors.As(err, &f):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case ctx.Err() != nil:
		return connect.NewError(connect.CodeCanceled, ctx.Err())
	}
	d.Log.ErrorContext(ctx, "Assistent", "err", err)
	return connect.NewError(connect.CodeInternal, errors.New("Das hat nicht geklappt. Der Fehler steht im Log."))
}

// wer liefert die Person oder einen Fehler für den Browser.
func (s dienst) wer(ctx context.Context) (string, error) {
	if w := s.d.Wer(ctx); w != "" {
		return w, nil
	}
	return "", connect.NewError(connect.CodeUnauthenticated, errors.New("Bitte melde dich an."))
}

func (s dienst) GetAssistant(ctx context.Context, _ *connect.Request[v1.GetAssistantRequest]) (*connect.Response[v1.GetAssistantResponse], error) {
	if _, err := s.wer(ctx); err != nil {
		return nil, err
	}
	res := &v1.GetAssistantResponse{Examples: s.d.Beispiele}
	if s.d.Modell != nil {
		res.Enabled, res.Notice = true, s.d.Modell.Hinweis
	}
	return connect.NewResponse(res), nil
}

func (s dienst) ListConversations(ctx context.Context, _ *connect.Request[v1.ListConversationsRequest]) (*connect.Response[v1.ListConversationsResponse], error) {
	w, err := s.wer(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.d.gespraeche(ctx, w)
	return antwort(s.d, ctx, res, err)
}

func (s dienst) GetConversation(ctx context.Context, r *connect.Request[v1.GetConversationRequest]) (*connect.Response[v1.GetConversationResponse], error) {
	w, err := s.wer(ctx)
	if err != nil {
		return nil, err
	}
	res, err := s.d.lesen(ctx, w, r.Msg.Id)
	return antwort(s.d, ctx, res, err)
}

func (s dienst) DeleteConversation(ctx context.Context, r *connect.Request[v1.DeleteConversationRequest]) (*connect.Response[v1.DeleteConversationResponse], error) {
	w, err := s.wer(ctx)
	if err != nil {
		return nil, err
	}
	return antwort(s.d, ctx, &v1.DeleteConversationResponse{}, s.d.loeschen(ctx, w, r.Msg.Id))
}

func (s dienst) Ask(ctx context.Context, r *connect.Request[v1.AskRequest], st *connect.ServerStream[v1.AskResponse]) error {
	w, err := s.wer(ctx)
	if err != nil {
		return err
	}
	if err := s.d.fragen(ctx, w, r.Msg, st.Send); err != nil {
		return s.d.uebersetze(ctx, err)
	}
	return nil
}
