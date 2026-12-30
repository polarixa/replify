package snapshotapi

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// Client calls the snapshot API for one project.
type Client struct {
	Base, Token, Project string
	HTTP                 *http.Client
}

// Reply is a response. Message, Code and Data are set for the JSON envelope of
// replify; a manifest or a file is only in Body.
type Reply struct {
	Status  int
	Header  http.Header
	Body    []byte
	Message string
	Code    string
	Data    json.RawMessage
}

// Serve runs svc on an in-process server and returns a client for project.
// Close the server when done.
func Serve(svc Service, project string) (*httptest.Server, Client) {
	srv := httptest.NewServer(NewHandler(svc, Token))
	return srv, Client{Base: srv.URL, Token: Token, Project: project, HTTP: srv.Client()}
}

// Do sends one request. path is relative to the project, such as "/snapshots".
// A status of 400 or more is returned in Reply, not as an error.
func (c Client) Do(ctx context.Context, method, path string, h http.Header) (reply Reply, err error) {
	target := c.Base + "/v1/projects/" + url.PathEscape(c.Project) + path
	req, err := http.NewRequestWithContext(ctx, method, target, nil)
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
	reply.Status, reply.Header = res.StatusCode, res.Header
	if reply.Body, err = io.ReadAll(res.Body); err != nil {
		return reply, err
	}
	isJSON := strings.HasPrefix(res.Header.Get("Content-Type"), "application/json")
	if isJSON && res.Header.Get("Content-Disposition") == "" {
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

// Create takes a snapshot.
func (c Client) Create(ctx context.Context) (Info, error) {
	return decode[Info](c.Do(ctx, http.MethodPost, "/snapshots", nil))
}

// List returns the stored snapshots.
func (c Client) List(ctx context.Context) ([]Info, error) {
	return decode[[]Info](c.Do(ctx, http.MethodGet, "/snapshots", nil))
}

// Get returns a snapshot with its manifest.
func (c Client) Get(ctx context.Context, id string) (Snapshot, error) {
	return decode[Snapshot](c.Do(ctx, http.MethodGet, "/snapshots/"+url.PathEscape(id), nil))
}

// Diff asks what changed from one snapshot to another, or to now if to is "".
func (c Client) Diff(ctx context.Context, from, to string) (replify.Delta, error) {
	query := url.Values{"from": {from}, "to": {to}}
	return decode[replify.Delta](c.Do(ctx, http.MethodGet, "/diff?"+query.Encode(), nil))
}

// File downloads one file.
func (c Client) File(ctx context.Context, name string) ([]byte, error) {
	parts := strings.Split(name, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	reply, err := c.Do(ctx, http.MethodGet, "/files/"+strings.Join(parts, "/"), nil)
	if err == nil && reply.Status != http.StatusOK {
		err = &Error{reply.Status, reply.Message}
	}
	return reply.Body, err
}

// Log prints the outcome of a request.
func Log(call string, r Reply) {
	slogger.Info(call,
		slogger.Int("status", r.Status),
		slogger.String("code", r.Code),
		slogger.String("message", r.Message))
}

// decode reads the data of a successful reply into T.
func decode[T any](reply Reply, err error) (v T, _ error) {
	if err != nil {
		return v, err
	}
	if reply.Status >= http.StatusBadRequest {
		return v, &Error{reply.Status, reply.Message}
	}
	return v, json.Unmarshal(reply.Data, &v)
}
