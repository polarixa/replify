// Package main demonstrates the smallest use of opt-in gzip compression: attach the request with
// WithRequest, call WithGzip, and the response is compressed for clients that accept gzip.
//
// Run:      go run ./examples/58_gzip_quickstart
// Expected: a plain response, a gzip response that is several times smaller (Content-Encoding: gzip,
// Vary: Accept-Encoding, no replify Content-Length) that decodes to the same JSON, and a transparent
// decode by net/http's default client.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func users(n int) []map[string]any {
	out := make([]map[string]any, n)
	for i := range out {
		out[i] = map[string]any{"id": i + 1, "name": fmt.Sprintf("user-%03d", i+1), "role": "member", "active": true}
	}
	return out
}

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().
			WithRequest(r). // gzip reads Accept-Encoding from the request
			WithMessage("users").
			WithBody(users(200)).
			WithGzip(). // opt in; without it the response is never compressed
			Write(rw)
	}))
	defer srv.Close()

	plain, err := exutil.Fetch(http.MethodGet, srv.URL, nil) // the client does not ask for gzip
	if err != nil {
		return err
	}
	gz, err := exutil.Fetch(http.MethodGet, srv.URL, exutil.AE("gzip"))
	if err != nil {
		return err
	}
	slogger.Info("plain response",
		slogger.Int("status", plain.Status), slogger.Bool("compressed", plain.Compressed),
		slogger.Int("bytes", len(plain.Raw)), slogger.String("vary", plain.Header.Get("Vary")))
	slogger.Info("gzip response",
		slogger.Int("status", gz.Status), slogger.Bool("compressed", gz.Compressed),
		slogger.Int("wire_bytes", len(gz.Raw)), slogger.Int("decoded_bytes", len(gz.Body)),
		slogger.String("content_encoding", gz.Header.Get("Content-Encoding")),
		slogger.String("vary", gz.Header.Get("Vary")))
	if !gz.Compressed || len(gz.Raw) >= len(plain.Raw) {
		return fmt.Errorf("expected a smaller gzip response, got %d vs %d bytes", len(gz.Raw), len(plain.Raw))
	}

	// net/http's default client sends Accept-Encoding: gzip itself and decodes the body for you.
	res, err := http.Get(srv.URL)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	slogger.Info("transparent client", slogger.Bool("uncompressed_by_net_http", res.Uncompressed),
		slogger.Bool("valid_json", bytes.HasPrefix(body, []byte("{"))))
	return nil
}
