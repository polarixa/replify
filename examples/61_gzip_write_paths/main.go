// Package main shows that gzip works on every write path: Write/WriteJSON, WriteBinary, WriteFile, an error
// response and a signed JSON response.
//
// Run:      go run ./examples/61_gzip_write_paths
// Expected: one line per path with the status, compressed=true, the Content-Type of the plain data and the
// decoded size; the error response (500) is compressed and still readable; the PNG-named binary is not.
// Note: replify never sets Content-Length on a compressed response; the value logged is the true compressed
// length that net/http adds itself for a small buffered body.
package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	dir, err := os.MkdirTemp("", "replify-gzip-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	report := filepath.Join(dir, "report.txt")
	if err := os.WriteFile(report, bytes.Repeat([]byte("quarterly report line\n"), 400), 0o600); err != nil {
		return err
	}
	sigConfig := replify.NewSignatureConfig("example-secret")

	mux := http.NewServeMux()
	mux.HandleFunc("/json", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(strings.Split(strings.Repeat("a,b,c,", 300), ",")).WithGzip().Write(rw)
	})
	mux.HandleFunc("/binary", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(bytes.Repeat([]byte("binary "), 500)).Filename("data.txt").WithGzip().Write(rw)
	})
	mux.HandleFunc("/png", func(rw http.ResponseWriter, r *http.Request) {
		// Already-compressed types are left alone: gzip would waste CPU.
		replify.New().OK().WithRequest(r).WithBody(bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 500)).Filename("logo.png").WithGzip().Write(rw)
	})
	mux.HandleFunc("/file", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).FileAttachment(report, "report.txt").WithGzip().Write(rw)
	})
	mux.HandleFunc("/error", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().InternalServerError().WithRequest(r).WithMessage("database is unavailable").WithGzip().Write(rw)
	})
	mux.HandleFunc("/signed", func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(map[string]string{"order": "A-1001"}).WithGzip().WriteJSONSignature(rw, sigConfig)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/json", "/binary", "/png", "/file", "/error", "/signed"} {
		res, err := exutil.Fetch(http.MethodGet, srv.URL+path, exutil.AE("gzip"))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		slogger.Info("write path", slogger.String("path", path), slogger.Int("status", res.Status),
			slogger.Bool("compressed", res.Compressed), slogger.String("content_type", res.Header.Get("Content-Type")),
			slogger.Int("wire_bytes", len(res.Raw)), slogger.Int("decoded_bytes", len(res.Body)),
			slogger.String("content_length", res.Header.Get("Content-Length")))
		if path == "/error" && !bytes.Contains(res.Body, []byte("database is unavailable")) {
			return fmt.Errorf("error message lost after compression")
		}
	}
	return nil
}
