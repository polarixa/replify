// Package main serves files over HTTP. FS methods do not confine paths, so the
// handler rejects names that are not local before using them. The server is
// in-process.
//
// Expected: 201 for an upload, 200 for the download, 404 for a missing file and
// 400 for a path traversal attempt.
//
// Run: go run ./examples/82_fs_http_service
package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

const maxUpload = 1 << 20

func run(dir string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /files", upload(dir))
	mux.HandleFunc("GET /files", download(dir))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, req := range []struct{ method, name, body string }{
		{http.MethodPut, "hello.txt", "hi there"},
		{http.MethodGet, "hello.txt", ""},
		{http.MethodGet, "missing.txt", ""},
		{http.MethodGet, "../../etc/passwd", ""},
	} {
		if err := call(srv, req.method, req.name, req.body); err != nil {
			return err
		}
	}
	return nil
}

// target returns the file for the requested name, or answers 400. It does not
// guard against symbolic links inside dir: use replify.FS.OpenRoot if users can
// create them (example 85).
func target(dir string, rw http.ResponseWriter, r *http.Request) (string, bool) {
	name := r.URL.Query().Get("name")
	if !filepath.IsLocal(name) {
		replify.New().BadRequest().WithMessage("invalid file name").WriteJSON(rw)
		return "", false
	}
	return filepath.Join(dir, name), true
}

func upload(dir string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		path, ok := target(dir, rw, r)
		if !ok {
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, maxUpload))
		if err != nil {
			replify.New().BadRequest().WithMessage("cannot read the body").WriteJSON(rw)
			return
		}
		if _, w := replify.FS.AtomicWriteBytes(path, data); w.IsError() {
			w.WriteJSON(rw) // safe to send: no paths
			return
		}
		replify.New().Created().WithMessage("stored").WriteJSON(rw)
	}
}

func download(dir string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		path, ok := target(dir, rw, r)
		if !ok {
			return
		}
		content, w := replify.FS.ReadString(path)
		if w.IsError() {
			w.WriteJSON(rw)
			return
		}
		w.WithBody(map[string]string{"content": content}).WriteJSON(rw)
	}
}

func call(srv *httptest.Server, method, name, body string) (err error) {
	endpoint := srv.URL + "/files?name=" + url.QueryEscape(name)
	req, err := http.NewRequest(method, endpoint, strings.NewReader(body))
	if err != nil {
		return err
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	payload, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	slogger.Info(method+" "+name, slogger.Int("status", res.StatusCode), slogger.String("body", string(payload)))
	return nil
}
