// Package main uses gzip behind the Logger and Recovery middleware: the middleware wrappers expose Unwrap,
// so compression still works, and when a handler panics, Recovery answers with the normal (uncompressed)
// replify 500 response.
//
// Run:      go run ./examples/66_gzip_middleware
// Expected: "/ok" is gzip; "/panic" is a 500 JSON error, readable and not compressed (the panicking handler
// never reached its Write).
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
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(strings.Repeat("middleware ", 200)).WithGzip().Write(rw)
	})
	mux.HandleFunc("/panic", func(rw http.ResponseWriter, r *http.Request) {
		_ = replify.New().OK().WithRequest(r).WithGzip() // opted in, but the handler fails before writing
		panic("something went wrong")
	})
	srv := httptest.NewServer(replify.Logger()(replify.Recovery()(mux)))
	defer srv.Close()

	for _, path := range []string{"/ok", "/panic"} {
		res, err := exutil.Fetch(http.MethodGet, srv.URL+path, exutil.AE("gzip"))
		if err != nil {
			return err
		}
		slogger.Info("through middleware", slogger.String("path", path), slogger.Int("status", res.Status),
			slogger.Bool("compressed", res.Compressed), slogger.String("content_type", res.Header.Get("Content-Type")),
			slogger.Int("decoded_bytes", len(res.Body)))
	}
	return nil
}
