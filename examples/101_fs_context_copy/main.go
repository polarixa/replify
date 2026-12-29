// Package main cancels long file operations with a context: StreamLinesContext,
// CopyFileContext and CopyDirContext. Cancellation is checked between lines,
// chunks and files, and a partial result can remain.
//
// Expected: two lines processed and 499, then 499 with the old destination
// untouched, 408 for an expired deadline, and complete copies with a live
// context.
//
// Run: go run ./examples/101_fs_context_copy
package main

import (
	"context"
	"errors"
	"path/filepath"
	"time"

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
	fsys := replify.FS
	src := filepath.Join(dir, "src")
	list := filepath.Join(src, "list.txt")
	backup := filepath.Join(dir, "backup.txt")
	if err := exutil.Done(fsys.CreateDir(src)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(list, "one\ntwo\nthree\n")); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(backup, "old")); err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []string
	ok, w := fsys.StreamLinesContext(ctx, list, func(line string) error {
		seen = append(seen, line)
		if line == "two" {
			cancel() // for example, enough results were found
		}
		return nil
	})
	exutil.Show("StreamLinesContext(cancelled)", ok, w)
	slogger.Info("processed", slogger.Any("lines", seen), slogger.Bool("Canceled", errors.Is(w, context.Canceled)))

	// A context that is already done does not touch the destination.
	ok, w = fsys.CopyFileContext(ctx, list, backup)
	exutil.Show("CopyFileContext(cancelled)", ok, w)
	content, err := exutil.Value(fsys.ReadString(backup))
	if err != nil {
		return err
	}
	slogger.Info("backup", slogger.String("content", content))

	expired, stop := context.WithTimeout(context.Background(), -time.Second)
	defer stop()
	ok, w = fsys.CopyDirContext(expired, src, filepath.Join(dir, "late"))
	exutil.Show("CopyDirContext(expired)", ok, w)

	live, done := context.WithTimeout(context.Background(), 5*time.Second)
	defer done()
	if err := exutil.Done(fsys.CopyFileContext(live, list, backup)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.CopyDirContext(live, src, filepath.Join(dir, "copy"))); err != nil {
		return err
	}
	equal, err := exutil.Value(fsys.FilesEqual(list, filepath.Join(dir, "copy", "list.txt")))
	if err != nil {
		return err
	}
	slogger.Info("copied", slogger.Bool("equal", equal))
	return nil
}
