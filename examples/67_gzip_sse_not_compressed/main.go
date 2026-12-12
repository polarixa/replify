// Package main documents a limitation: SSE writes outside the gzip-aware write methods, so WithGzip has no
// effect on a Server-Sent Events stream. The stream stays plain, which is what proxies and EventSource
// clients expect.
//
// Run:      go run ./examples/67_gzip_sse_not_compressed
// Expected: Content-Type text/event-stream, no Content-Encoding and no Vary, and readable events.
package main

import (
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		res := replify.New().OK().WithRequest(r).WithGzip().
			WriteSSE(rw, replify.NewSSEEvent().WithEvent("tick").WithData("hello"))
		if res.IsError() {
			slogger.Error("sse failed", slogger.Err(res.Cause()))
		}
	}))
	defer srv.Close()

	res, err := exutil.Fetch(http.MethodGet, srv.URL, exutil.AE("gzip"))
	if err != nil {
		return err
	}
	slogger.Info("sse response", slogger.Int("status", res.Status), slogger.String("content_type", res.Header.Get("Content-Type")),
		slogger.Bool("compressed", res.Compressed), slogger.String("vary", res.Header.Get("Vary")),
		slogger.Bool("has_event", strings.Contains(string(res.Body), "event: tick")))
	return nil
}
