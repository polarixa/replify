// Package main compresses a file with GzipFile and restores it with GunzipFile.
// The destination is replaced only on success. GunzipFile does not limit the
// size of its result, so do not use it on untrusted data without a check.
//
// Expected: the compressed file is smaller, the restored content is equal, a
// file that is not gzip gives 400 and leaves the destination alone, and
// compressing a file onto itself gives 400.
//
// Run: go run ./examples/95_fs_gzip
package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
	"github.com/polarixa/replify/pkg/sysx"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) error {
	fsys := replify.FS
	log := filepath.Join(dir, "app.log")
	packed := log + ".gz"
	restored := filepath.Join(dir, "restored.log")

	if err := exutil.Done(fsys.WriteString(log, strings.Repeat("request handled\n", 1000))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.GzipFile(log, packed)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.GunzipFile(packed, restored)); err != nil {
		return err
	}
	before, err := exutil.Value(fsys.FileSize(log))
	if err != nil {
		return err
	}
	after, err := exutil.Value(fsys.FileSize(packed))
	if err != nil {
		return err
	}
	equal, err := exutil.Value(fsys.FilesEqual(log, restored))
	if err != nil {
		return err
	}
	slogger.Info("round trip", slogger.Bool("smaller", after < before), slogger.Bool("equal", equal))

	ok, w := fsys.GunzipFile(log, restored) // log is plain text
	exutil.Show("GunzipFile(not gzip)", ok, w)
	slogger.Info("error", slogger.Bool("ErrCorruptArchive", errors.Is(w, sysx.ErrCorruptArchive)))

	equal, err = exutil.Value(fsys.FilesEqual(log, restored))
	if err != nil {
		return err
	}
	slogger.Info("destination untouched", slogger.Bool("equal", equal))

	ok, w = fsys.GzipFile(log, log)
	exutil.Show("GzipFile(onto itself)", ok, w)
	return nil
}
