// Package main shares one SafeFileWriter between goroutines, then replaces the
// file atomically. Writers are coordinated only when they are the same value.
//
// Expected: 50 complete lines, then "compacted"; a 400 for a nil writer.
// Run with -race to check.
//
// Run: go run ./examples/77_fs_safe_writer
package main

import (
	"errors"
	"path/filepath"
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
	path := filepath.Join(dir, "events.log")
	writer, err := exutil.Value(replify.FS.NewSafeFileWriter(path))
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	errs := make([]error, 50)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				errs[i] = exutil.Done(replify.FS.SafeWriterWriteString(writer, "event\n"))
				return
			}
			errs[i] = exutil.Done(replify.FS.SafeWriterWriteBytes(writer, []byte("event\n")))
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	count, err := exutil.Value(replify.FS.CountLines(path))
	if err != nil {
		return err
	}
	slogger.Info("appended concurrently", slogger.Int("lines", count))

	if err := exutil.Done(replify.FS.SafeWriterOverwrite(writer, []byte("compacted"))); err != nil {
		return err
	}
	content, err := exutil.Value(replify.FS.ReadString(path))
	if err != nil {
		return err
	}
	slogger.Info("overwritten", slogger.String("content", content))

	ok, w := replify.FS.SafeWriterWriteString(nil, "x")
	exutil.Show("SafeWriterWriteString(nil)", ok, w)
	slogger.Info("sentinel", slogger.Bool("is_nil_resource", errors.Is(w, replify.ErrNilResource)))
	return nil
}
