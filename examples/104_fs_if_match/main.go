// Package main stops a client from overwriting changes it has not seen, with
// ETag, If-Match and WriteIfMatch. WriteIfMatch checks and then writes, so the
// handler holds a mutex around it; that covers one process only. The server is
// in-process.
//
// Expected: 204 for the first update, 412 for a second one with the old ETag,
// 428 without If-Match, 404 for a missing document, and the content of the
// first update.
//
// Run: go run ./examples/104_fs_if_match
package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"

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

func run(dir string) error {
	doc := filepath.Join(dir, "doc.txt")
	if err := exutil.Done(replify.FS.WriteString(doc, "draft")); err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /doc", update(doc))
	mux.HandleFunc("PUT /gone", update(filepath.Join(dir, "gone.txt")))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	// Two clients read the same version.
	etag, err := exutil.Value(replify.FS.FileETag(doc))
	if err != nil {
		return err
	}
	for _, r := range []struct{ path, ifMatch, body string }{
		{"/doc", etag, "first editor's text"},
		{"/doc", etag, "second"},
		{"/doc", "", "blind write"},
		{"/gone", etag, "x"},
	} {
		if err := put(srv, r.path, r.ifMatch, r.body); err != nil {
			return err
		}
	}
	content, err := exutil.Value(replify.FS.ReadString(doc))
	if err != nil {
		return err
	}
	slogger.Info("document", slogger.String("content", content))
	return nil
}

func update(path string) http.HandlerFunc {
	var mu sync.Mutex
	return func(rw http.ResponseWriter, r *http.Request) {
		etag := r.Header.Get("If-Match")
		if etag == "" {
			replify.New().PreconditionRequired().
				WithMessage("If-Match is required").WriteJSON(rw)
			return
		}
		data, err := io.ReadAll(http.MaxBytesReader(rw, r.Body, 1<<20))
		if err != nil {
			replify.New().BadRequest().WithMessage("cannot read the body").WriteJSON(rw)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if _, w := replify.FS.WriteIfMatch(path, data, etag); w.IsError() {
			w.WriteJSON(rw) // 412 or 404, without paths
			return
		}
		rw.WriteHeader(http.StatusNoContent)
	}
}

func put(srv *httptest.Server, path, ifMatch, body string) (err error) {
	req, err := http.NewRequest(http.MethodPut, srv.URL+path, strings.NewReader(body))
	if err != nil {
		return err
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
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
	slogger.Info("PUT "+path, slogger.Bool("ifMatch", ifMatch != ""), slogger.Int("status", res.StatusCode))
	return nil
}
