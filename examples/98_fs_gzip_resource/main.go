// Package main serves a compressed download from GzipResource, which holds the
// data in a temporary file until it is closed. Its name contains the whole
// path, so only the base name is sent to the client. The server is in-process.
//
// Expected: 200 with the file name report.csv.gz, the original content after
// decompression, and 404 for a missing report.
//
// Run: go run ./examples/98_fs_gzip_resource
package main

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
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

func run(dir string) error {
	report := filepath.Join(dir, "report.csv")
	content := strings.Repeat("id,name\n", 500)
	if err := exutil.Done(replify.FS.WriteString(report, content)); err != nil {
		return err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /report", download(report))
	mux.HandleFunc("GET /missing", download(filepath.Join(dir, "missing.csv")))
	srv := httptest.NewServer(mux)
	defer srv.Close()

	if err := fetch(srv, "/report", content); err != nil {
		return err
	}
	return fetch(srv, "/missing", content)
}

func download(path string) http.HandlerFunc {
	return func(rw http.ResponseWriter, _ *http.Request) {
		res, w := replify.FS.GzipResource(path)
		if w.IsError() {
			w.WriteJSON(rw) // safe to send: no paths
			return
		}
		defer func() {
			if err := res.Close(); err != nil {
				slogger.Error("close resource", slogger.Err(err))
			}
		}()

		rw.Header().Set("Content-Type", res.ContentType())
		rw.Header().Set("Content-Disposition",
			mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(res.Name())}))
		if _, w := replify.FS.ResourceCopyTo(res, rw); w.IsError() {
			slogger.Error("send resource", slogger.Err(w)) // the status is already sent
		}
	}
}

func fetch(srv *httptest.Server, path, want string) (err error) {
	res, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	if res.StatusCode != http.StatusOK {
		slogger.Info("GET "+path, slogger.Int("status", res.StatusCode))
		return nil
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		return err
	}
	data, err := io.ReadAll(zr)
	if err != nil {
		return err
	}
	_, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
	if err != nil {
		return err
	}
	slogger.Info("GET "+path, slogger.Int("status", res.StatusCode),
		slogger.String("filename", params["filename"]), slogger.Bool("contentEqual", string(data) == want))
	return zr.Close()
}
