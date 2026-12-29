// Package main serves one directory over HTTP with RootFS.FS, so no request
// and no symbolic link can reach a file outside it. The server is in-process.
//
// Expected: 200 for a file and for a subdirectory file, 404 for a missing one
// and 403 for a link that leaves the directory.
//
// Creating links may need extra rights on Windows; that request then gets 404.
//
// Run: go run ./examples/86_fs_root_fileserver
package main

import (
	"io"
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
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) (err error) {
	fsys := replify.FS
	public := filepath.Join(dir, "public")
	if err := exutil.Done(fsys.CreateDir(filepath.Join(public, "docs"))); err != nil {
		return err
	}
	for name, content := range map[string]string{
		"secret":               "keep me",
		"public/hello.txt":     "hello",
		"public/docs/page.txt": "page",
	} {
		if err := exutil.Done(fsys.WriteString(filepath.Join(dir, name), content)); err != nil {
			return err
		}
	}
	if err := os.Symlink(filepath.Join("..", "secret"), filepath.Join(public, "leak")); err != nil {
		slogger.Warn("cannot create a link", slogger.Err(err))
	}

	root, err := exutil.Value(fsys.OpenRoot(public))
	if err != nil {
		return err
	}
	defer func() {
		if cerr := exutil.Done(root.Close()); err == nil {
			err = cerr
		}
	}()

	srv := httptest.NewServer(http.FileServer(http.FS(root.FS())))
	defer srv.Close() // runs before the root is closed

	for _, path := range []string{"/hello.txt", "/docs/page.txt", "/missing.txt", "/leak"} {
		if err := get(srv, path); err != nil {
			return err
		}
	}
	return nil
}

func get(srv *httptest.Server, path string) (err error) {
	res, err := srv.Client().Get(srv.URL + path)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := res.Body.Close(); err == nil {
			err = cerr
		}
	}()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	slogger.Info("GET "+path, slogger.Int("status", res.StatusCode), slogger.String("body", strings.TrimSpace(string(body))))
	return nil
}
