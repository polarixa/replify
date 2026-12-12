// Package main demonstrates ServeFile with gzip: a full download is compressed (weak ETag, no
// Accept-Ranges), while Range (206), an unsatisfiable range (416), a conditional request (304) and HEAD are
// never compressed.
//
// Run:      go run ./examples/62_gzip_servefile
// Expected: the full GET is gzip with a W/ ETag; the Range request is a plain 206 with Content-Range; 416,
// 304 and HEAD have no Content-Encoding; Vary: Accept-Encoding is on the 304.
package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"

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
	dir, err := os.MkdirTemp("", "replify-gzip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(path, bytes.Repeat([]byte("served line\n"), 500), 0o600); err != nil {
		return err
	}

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		// ServeFile has the request, so WithRequest is not needed for gzip.
		replify.New().OK().File(path).WithGzip().ServeFile(rw, r)
	}))
	defer srv.Close()

	show := func(name, method string, h http.Header) (*exutil.GzipResult, error) {
		res, err := exutil.Fetch(method, srv.URL, h)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		slogger.Info(name, slogger.Int("status", res.Status), slogger.Bool("compressed", res.Compressed),
			slogger.Int("wire_bytes", len(res.Raw)), slogger.String("etag", res.Header.Get("ETag")),
			slogger.String("accept_ranges", res.Header.Get("Accept-Ranges")),
			slogger.String("content_range", res.Header.Get("Content-Range")),
			slogger.String("vary", res.Header.Get("Vary")))
		return res, nil
	}

	if _, err := show("plain download", http.MethodGet, nil); err != nil {
		return err
	}
	full, err := show("gzip download", http.MethodGet, exutil.AE("gzip"))
	if err != nil {
		return err
	}
	_ = full

	rangeH := exutil.AE("gzip")
	rangeH.Set("Range", "bytes=0-9")
	if _, err := show("range 0-9", http.MethodGet, rangeH); err != nil {
		return err
	}
	badRange := exutil.AE("gzip")
	badRange.Set("Range", "bytes=999999-")
	if _, err := show("unsatisfiable range", http.MethodGet, badRange); err != nil {
		return err
	}

	// A conditional request: take the strong ETag from a plain response, then send it back.
	plain, err := exutil.Fetch(http.MethodGet, srv.URL, nil)
	if err != nil {
		return err
	}
	cond := exutil.AE("gzip")
	cond.Set("If-None-Match", plain.Header.Get("ETag"))
	if _, err := show("conditional (304)", http.MethodGet, cond); err != nil {
		return err
	}
	_, err = show("HEAD", http.MethodHead, exutil.AE("gzip"))
	return err
}
