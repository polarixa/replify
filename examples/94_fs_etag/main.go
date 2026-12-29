// Package main answers a conditional request before doing any work: FileETag
// gives the same validator that ServeFile sends. With gzip enabled ServeFile
// sends the weak form, "W/...", which this strict comparison does not match.
// The server is in-process.
//
// Expected: 200 with the body, then 304 for the same ETag, then 200 again
// after the file changes.
//
// Run: go run ./examples/94_fs_etag
package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"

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
	path := filepath.Join(dir, "page.txt")
	if err := exutil.Done(replify.FS.WriteString(path, "version one")); err != nil {
		return err
	}
	srv := httptest.NewServer(serve(path))
	defer srv.Close()

	etag, err := get(srv, "")
	if err != nil {
		return err
	}
	current, err := exutil.Value(replify.FS.FileETag(path))
	if err != nil {
		return err
	}
	slogger.Info("validators", slogger.Bool("headerEqualsFileETag", etag == current))

	if _, err := get(srv, etag); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.WriteString(path, "version two, longer")); err != nil {
		return err
	}
	_, err = get(srv, etag)
	return err
}

func serve(path string) http.HandlerFunc {
	return func(rw http.ResponseWriter, r *http.Request) {
		etag, w := replify.FS.FileETag(path)
		if w.IsError() {
			w.WriteJSON(rw) // safe to send: no paths
			return
		}
		if r.Header.Get("If-None-Match") == etag {
			rw.Header().Set("ETag", etag)
			rw.WriteHeader(http.StatusNotModified)
			return
		}
		replify.New().OK().File(path).ServeFile(rw, r)
	}
}

// get requests the file and returns the ETag of the response.
func get(srv *httptest.Server, ifNoneMatch string) (etag string, err error) {
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		return "", err
	}
	if ifNoneMatch != "" {
		req.Header.Set("If-None-Match", ifNoneMatch)
	}
	res, err := srv.Client().Do(req)
	if err != nil {
		return "", err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return "", err
	}
	slogger.Info("GET", slogger.Bool("conditional", ifNoneMatch != ""),
		slogger.Int("status", res.StatusCode), slogger.String("body", string(body)))
	return res.Header.Get("ETag"), nil
}
