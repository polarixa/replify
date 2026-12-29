// Package main reads parts of a file, and reads a whole file only if it is
// small enough, so untrusted input cannot exhaust memory.
//
// Expected: "BCD", a short "HIJ", an empty result past the end, the last four
// bytes, 413 above the limit, 400 for a negative offset and 404 for TailBytes
// on a missing file even when asking for zero bytes.
//
// Run: go run ./examples/93_fs_partial_reads
package main

import (
	"errors"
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
	fsys := replify.FS
	path := filepath.Join(dir, "data")
	if err := exutil.Done(fsys.WriteString(path, "ABCDEFGHIJ")); err != nil {
		return err
	}

	for _, r := range []struct{ offset, n int64 }{{1, 3}, {7, 100}, {50, 5}} {
		part, err := exutil.Value(fsys.ReadRange(path, r.offset, r.n))
		if err != nil {
			return err
		}
		slogger.Info("ReadRange", slogger.Int64("offset", r.offset), slogger.Int64("n", r.n),
			slogger.String("data", string(part)))
	}
	tail, err := exutil.Value(fsys.TailBytes(path, 4))
	if err != nil {
		return err
	}
	slogger.Info("TailBytes", slogger.String("data", string(tail)))

	whole, err := exutil.Value(fsys.ReadBytesLimited(path, 10))
	if err != nil {
		return err
	}
	slogger.Info("ReadBytesLimited(10)", slogger.Int("bytes", len(whole)))

	large, w := fsys.ReadBytesLimited(path, 9)
	exutil.Show("ReadBytesLimited(9)", len(large), w)
	slogger.Info("limit", slogger.Bool("ErrFileTooLarge", errors.Is(w, replify.ErrFileTooLarge)))

	bad, w := fsys.ReadRange(path, -1, 1)
	exutil.Show("ReadRange(negative)", len(bad), w)
	none, w := fsys.TailBytes(filepath.Join(dir, "missing"), 0)
	exutil.Show("TailBytes(missing, 0)", len(none), w)
	return nil
}
