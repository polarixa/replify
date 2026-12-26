// Package main handles failures: status, reason code and category for clients,
// and the original error for server code.
//
// Expected: one line per failure kind, errors.Is and errors.As working, and no
// file system path in the serialized responses. The permission case assumes
// Linux or macOS and a user that is not root.
//
// Run: go run ./examples/81_fs_errors
package main

import (
	"errors"
	"io/fs"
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

func run(dir string) error {
	file := filepath.Join(dir, "secret.txt")
	full := filepath.Join(dir, "full")
	if err := exutil.Done(replify.FS.WriteString(file, "s3cr3t")); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.AtomicWriteBytes(filepath.Join(full, "x"), nil)); err != nil {
		return err
	}
	if err := os.Chmod(file, 0o000); err != nil {
		return err
	}

	_, notFound := replify.FS.ReadString(filepath.Join(dir, "nope"))
	_, denied := replify.FS.ReadString(file)
	_, notEmpty := replify.FS.RemoveFileIfExist(full)
	_, invalid := replify.FS.ReadString(dir)
	_, tooLong := replify.FS.FileSize(filepath.Join(dir, strings.Repeat("n", 500)))

	for _, w := range []exutil.Response{notFound, denied, notEmpty, invalid, tooLong} {
		// Error gives the root cause, without the path.
		exutil.Show("failure", w.Error(), w)
	}

	// Clients branch on the reason code; a path never reaches them.
	slogger.Info("for clients",
		slogger.String("code", string(denied.Reason().Code())),
		slogger.String("category", string(denied.Reason().Category())),
		slogger.Bool("path_leaked", strings.Contains(denied.ReplyPtr().JSON(), dir)))

	// Server code gets the original error.
	var pathErr *fs.PathError
	if errors.As(denied, &pathErr) {
		slogger.Info("for server logs", slogger.String("op", pathErr.Op),
			slogger.String("file", filepath.Base(pathErr.Path)),
			slogger.Bool("permission", errors.Is(denied, fs.ErrPermission)))
	}

	// A response is never nil, so test IsError, not nil.
	_, ok := replify.FS.FileSize(dir)
	slogger.Info("success", slogger.Bool("is_error", ok.IsError()), slogger.Int("status", ok.StatusCode()))
	return os.Chmod(file, 0o600)
}
