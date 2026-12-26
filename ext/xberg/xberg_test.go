package xberg

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/mind-vm/thinkit/ext"
)

func TestRead(t *testing.T) {
	status, reply, auth, cfg := 200, "", "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, cfg = r.Header.Get("Authorization"), r.FormValue("config")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, reply)
	}))
	defer srv.Close()
	c := New(srv.URL+"/", "eng")
	c.Token = "tok"
	for _, x := range []struct {
		status            int
		reply, text, fail string
	}{
		{200, `{"results":[{"content":" # Hi \n"}]}`, "# Hi", ""},
		{200, `{"results":[{"content":"  "}]}`, "", ext.ErrNoText.Error()},
		{200, `{"results":[],"errors":[{"message":"broken file"}]}`, "", "broken file"},
		{500, `oops`, "", "status 500"},
	} {
		status, reply = x.status, x.reply
		text, err := c.Read(context.Background(), "a/scan.PNG", []byte("x"))
		if text != x.text || (err == nil) != (x.fail == "") || err != nil && !strings.Contains(err.Error(), x.fail) {
			t.Errorf("%s: %q, %v", x.reply, text, err)
		}
	}
	if auth != "Bearer tok" || !strings.Contains(cfg, `"language":"eng"`) || !strings.Contains(cfg, `"psm":11`) || strings.Count(cfg, `"use_cache":false`) != 2 {
		t.Errorf("sent %q, %s", auth, cfg)
	}
	srv.Close()
	if _, err := c.Read(context.Background(), "a", []byte("x")); err == nil || strings.Contains(err.Error(), "127.0.0.1") {
		t.Errorf("a service that is gone: %v", err)
	}
}

// THINKIT_TEST_XBERG=http://127.0.0.1:24006, after "make dienste ALLE=1".
func TestService(t *testing.T) {
	url := os.Getenv("THINKIT_TEST_XBERG")
	if url == "" {
		t.Skip("needs xberg")
	}
	c := New(url, "")
	text, err := c.Read(context.Background(), "a.html", []byte("<h1>Rechnung</h1><p>Betrag: <b>12,34 €</b></p>"))
	if err != nil || !strings.Contains(text, "# Rechnung") || !strings.Contains(text, "12,34 €") {
		t.Errorf("%q, %v", text, err)
	}
	if _, err := c.Read(context.Background(), "a.pdf", []byte("no pdf")); err == nil || errors.Is(err, ext.ErrNoText) {
		t.Errorf("a broken file: %v", err)
	}
}
