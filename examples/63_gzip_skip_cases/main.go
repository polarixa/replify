// Package main lists every situation in which WithGzip leaves the response uncompressed even though the
// client accepts gzip: HEAD, 204, 304, an existing Content-Encoding, an already-compressed type, an empty
// body, and no request attached.
//
// Run:      go run ./examples/63_gzip_skip_cases
// Expected: "/json" is the only compressed response. Every other line has compressed=false; all of them
// except "no request" still carry Vary: Accept-Encoding.
package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"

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
	big := bytes.Repeat([]byte("x"), 2000)
	mux := http.NewServeMux()
	mux.HandleFunc("/json", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(map[string]string{"k": string(big)}).WithGzip().Write(rw)
	})
	mux.HandleFunc("/no-content", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().NoContent().WithRequest(r).WithGzip().Write(rw)
	})
	mux.HandleFunc("/not-modified", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().NotModified().WithRequest(r).WithGzip().Write(rw)
	})
	mux.HandleFunc("/already-encoded", func(rw http.ResponseWriter, r *http.Request) {
		// Something upstream (a handler, a proxy layer) already set the encoding: never compress twice.
		rw.Header().Set("Content-Encoding", "br")
		replify.New().OK().WithRequest(r).WithBody(big).Filename("data.bin").WithGzip().Write(rw)
	})
	mux.HandleFunc("/image", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(big).Filename("photo.jpg").WithGzip().Write(rw)
	})
	mux.HandleFunc("/empty", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody([]byte{}).Filename("empty.txt").WithGzip().Write(rw)
	})
	mux.HandleFunc("/no-request", func(rw http.ResponseWriter, r *http.Request) {
		// Without WithRequest the client's Accept-Encoding is unknown, so nothing is compressed.
		replify.New().OK().WithBody(map[string]string{"k": string(big)}).WithGzip().Write(rw)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	type probe struct{ name, method, path string }
	for _, p := range []probe{
		{"compressed (control)", "GET", "/json"},
		{"HEAD", "HEAD", "/json"},
		{"204 No Content", "GET", "/no-content"},
		{"304 Not Modified", "GET", "/not-modified"},
		{"existing Content-Encoding", "GET", "/already-encoded"},
		{"already-compressed type (jpg)", "GET", "/image"},
		{"empty body", "GET", "/empty"},
		{"no request attached", "GET", "/no-request"},
	} {
		res, err := exutil.Fetch(p.method, srv.URL+p.path, exutil.AE("gzip"))
		if err != nil {
			return err
		}
		slogger.Info(p.name, slogger.Int("status", res.Status), slogger.Bool("compressed", res.Compressed),
			slogger.String("content_encoding", res.Header.Get("Content-Encoding")),
			slogger.String("vary", res.Header.Get("Vary")), slogger.Int("body_bytes", len(res.Raw)))
	}
	return nil
}
