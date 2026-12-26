// Package main is the smallest use of replify.FS: write a file, read it back
// and handle a failure. Every method returns its result and a response.
//
// Expected: the content, then a 404 for a missing file, matched with errors.Is.
//
// Run: go run ./examples/68_fs_quickstart
package main

import (
	"errors"
	"io/fs"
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
	path := filepath.Join(dir, "greeting.txt")

	if _, w := replify.FS.WriteString(path, "hello, replify\n"); w.IsError() {
		return w // the response is an error value
	}
	content, w := replify.FS.ReadString(path)
	if w.IsError() {
		return w
	}
	slogger.Info("read", slogger.String("content", content), slogger.Int("status", w.StatusCode()))

	_, w = replify.FS.ReadString(filepath.Join(dir, "missing.txt"))
	slogger.Info("missing file",
		slogger.Int("status", w.StatusCode()),
		slogger.Bool("not_exist", errors.Is(w, fs.ErrNotExist)),
		slogger.String("json", w.ReplyPtr().JSON())) // the path is not serialized
	return nil
}
