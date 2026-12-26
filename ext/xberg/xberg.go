// Package xberg reads documents with xberg (https://docs.xberg.io), a service
// of its own: what a broken file does to a parser happens there. It is a reader
// for ext.DocumentsPack.
package xberg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/mind-vm/thinkit/ext"
)

// timeout is for a scan of many pages.
const timeout = 2 * time.Minute

// maxReply bounds what the service may answer.
const maxReply = 32 << 20

// Client talks to one xberg service.
type Client struct {
	// Token is sent as a bearer token if the service asks for one.
	Token string

	url, languages string
	http           *http.Client
}

// New returns a client for the service at url, "http://127.0.0.1:8000".
// languages are those of text recognition as Tesseract names them, "deu+eng"
// if empty: without the right one it finds no text on a picture.
func New(url, languages string) *Client {
	if languages == "" {
		languages = "deu+eng"
	}
	return &Client{url: strings.TrimRight(url, "/"), languages: languages, http: &http.Client{Timeout: timeout}}
}

var pictures = []string{".png", ".jpg", ".jpeg", ".heic", ".webp", ".tif", ".tiff", ".bmp"}

// config turns off both caches: by default xberg keeps results, and the text of
// scans in a second place that use_cache alone does not reach.
func (c *Client) config(name string) (string, error) {
	layout := 3 // a page
	if slices.Contains(pictures, strings.ToLower(path.Ext(name))) {
		layout = 11 // whatever is on a picture
	}
	b, err := json.Marshal(map[string]any{"use_cache": false, "ocr": map[string]any{"language": c.languages,
		"tesseract_config": map[string]any{"use_cache": false, "language": c.languages, "psm": layout}}})
	return string(b), err
}

// Read gives the text of a document as Markdown, or ext.ErrNoText.
func (c *Client) Read(ctx context.Context, name string, data []byte) (string, error) {
	cfg, err := c.config(name)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	f, err := w.CreateFormFile("files", path.Base(name))
	if err == nil {
		_, err = f.Write(data)
	}
	if err = errors.Join(err, w.WriteField("config", cfg), w.WriteField("output_format", "markdown"), w.Close()); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/extract", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("the service that reads documents does not answer")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxReply))
	if err != nil {
		return "", fmt.Errorf("xberg: %w", err)
	}
	// A file it cannot read is an answer with status 200, too.
	var out struct {
		Results []struct{ Content string }
		Errors  []struct{ Message string }
	}
	if err := json.Unmarshal(b, &out); err != nil || res.StatusCode != http.StatusOK || len(out.Results) == 0 {
		if len(out.Errors) > 0 {
			return "", fmt.Errorf("xberg: %s", out.Errors[0].Message)
		}
		return "", fmt.Errorf("xberg: status %d", res.StatusCode)
	}
	text := strings.TrimSpace(out.Results[0].Content)
	if text == "" {
		return "", ext.ErrNoText
	}
	return text, nil
}
