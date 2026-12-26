// Package main reads a log file whole, by line, from either end, and as a
// stream that stops early.
//
// Expected: 4 lines; head, tail and the count; the stream stops at the first
// ERROR line, and errors.Is finds the handler's error.
//
// Run: go run ./examples/72_fs_reading
package main

import (
	"errors"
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

var errFound = errors.New("found an error line")

func run(dir string) error {
	path := filepath.Join(dir, "app.log")
	lines := []string{"INFO start", "INFO listening", "ERROR disk full", "INFO stop"}
	if err := exutil.Done(replify.FS.WriteLines(path, lines)); err != nil {
		return err
	}

	raw, err := exutil.Value(replify.FS.ReadBytes(path))
	if err != nil {
		return err
	}
	text, err := exutil.Value(replify.FS.ReadString(path))
	if err != nil {
		return err
	}
	all, err := exutil.Value(replify.FS.ReadLines(path))
	if err != nil {
		return err
	}
	head, err := exutil.Value(replify.FS.Head(path, 2))
	if err != nil {
		return err
	}
	tail, err := exutil.Value(replify.FS.Tail(path, 2))
	if err != nil {
		return err
	}
	count, err := exutil.Value(replify.FS.CountLines(path))
	if err != nil {
		return err
	}
	slogger.Info("read", slogger.Int("bytes", len(raw)), slogger.Int("chars", len(text)),
		slogger.Int("lines", len(all)), slogger.Any("head", head), slogger.Any("tail", tail),
		slogger.Int("count", count))

	// StreamLines holds one line at a time: use it for large files.
	_, w := replify.FS.StreamLines(path, func(line string) error {
		if strings.HasPrefix(line, "ERROR") {
			return errFound
		}
		return nil
	})
	if !errors.Is(w, errFound) {
		return errors.New("the handler's error was not reported")
	}
	slogger.Info("stream stopped", slogger.Int("status", w.StatusCode()))

	// A line over 64 KiB cannot be scanned; ReadString still works for it.
	long := filepath.Join(dir, "long.txt")
	if err := exutil.Done(replify.FS.WriteString(long, strings.Repeat("x", 70_000))); err != nil {
		return err
	}
	got, w := replify.FS.ReadLines(long)
	exutil.Show("ReadLines(long line)", len(got), w)
	return nil
}
