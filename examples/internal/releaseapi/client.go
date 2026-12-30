package releaseapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"

	"github.com/polarixa/replify/pkg/slogger"
)

// Client calls the deployment API.
type Client struct {
	Base, Token string
	HTTP        *http.Client
}

// Reply is a response. Message, Code and Data come from the JSON envelope of
// replify; a file of the site is only in Body.
type Reply struct {
	Status  int
	Body    []byte
	Message string
	Code    string
	Data    json.RawMessage
}

// Serve runs svc on an in-process server and returns a client for it. Close the
// server when done.
func Serve(svc Service) (*httptest.Server, Client) {
	srv := httptest.NewServer(NewHandler(svc, Token))
	return srv, Client{Base: srv.URL, Token: Token, HTTP: srv.Client()}
}

// Zip builds an archive in memory from names and contents.
func Zip(files map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range slices.Sorted(maps.Keys(files)) {
		f, err := w.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(f, files[name]); err != nil {
			return nil, err
		}
	}
	err := w.Close()
	return buf.Bytes(), err
}

// Do sends one request. A status of 400 or more is returned in Reply, not as an
// error.
func (c Client) Do(ctx context.Context, method, path string, body []byte, h http.Header) (reply Reply, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytes.NewReader(body))
	if err != nil {
		return reply, err
	}
	maps.Copy(req.Header, h)
	req.Header.Set("Authorization", "Bearer "+c.Token)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return reply, err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	reply.Status = res.StatusCode
	if reply.Body, err = io.ReadAll(res.Body); err != nil {
		return reply, err
	}
	isAPI := strings.HasPrefix(path, "/v1/") || res.StatusCode >= http.StatusBadRequest
	if isAPI && strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") {
		var envelope struct {
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
			Reason  struct {
				Code string `json:"code"`
			} `json:"reason"`
		}
		err = json.Unmarshal(reply.Body, &envelope)
		reply.Message, reply.Data, reply.Code = envelope.Message, envelope.Data, envelope.Reason.Code
	}
	return reply, err
}

// Publish uploads files as a release.
func (c Client) Publish(ctx context.Context, version string, files map[string]string) (Reply, error) {
	archive, err := Zip(files)
	if err != nil {
		return Reply{}, err
	}
	return c.Do(ctx, http.MethodPut, "/v1/releases/"+version, archive, nil)
}

// Activate switches to a release. expect may be "".
func (c Client) Activate(ctx context.Context, version, expect string) (Reply, error) {
	h := http.Header{}
	if expect != "" {
		h.Set("If-Match", `"`+expect+`"`)
	}
	return c.Do(ctx, http.MethodPost, "/v1/releases/"+version+"/activate", nil, h)
}

// Site fetches a file of the current release.
func (c Client) Site(ctx context.Context, name string) (Reply, error) {
	return c.Do(ctx, http.MethodGet, "/site/"+name, nil, nil)
}

// Log prints the outcome of a request.
func Log(call string, r Reply) {
	attrs := []slogger.Field{slogger.Int("status", r.Status), slogger.String("message", r.Message)}
	if r.Code != "" {
		attrs = append(attrs, slogger.String("code", r.Code))
	}
	if len(r.Data) > 0 {
		attrs = append(attrs, slogger.String("data", string(r.Data)))
	}
	slogger.Info(call, attrs...)
}
