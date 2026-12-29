package uploadapi

import (
	"net/http/httptest"

	"github.com/polarixa/replify/pkg/slogger"
)

// Serve runs svc on an in-process server and returns a client for it. Close the
// server when done.
func Serve(svc Service, maxChunk int) (*httptest.Server, Client) {
	srv := httptest.NewServer(NewHandler(svc, Token, maxChunk))
	return srv, Client{Base: srv.URL, Token: Token, HTTP: srv.Client()}
}

// Log prints the outcome of a request.
func Log(call string, r Reply) {
	slogger.Info(call,
		slogger.Int("status", r.Status),
		slogger.String("code", r.Reason.Code),
		slogger.String("message", r.Message))
}
