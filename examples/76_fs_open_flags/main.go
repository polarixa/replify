// Package main opens files with the predefined flags. OpenFile is a plain
// open; AtomicOpenFile also takes a lock that Close releases.
//
// Do not call AtomicOpenFile again for a file you hold with a write lock: it
// deadlocks.
//
// Expected: every flag opens the file; the content after the writes.
//
// Run: go run ./examples/76_fs_open_flags
package main

import (
	"errors"
	"io"
	"os"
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
	path := filepath.Join(dir, "state")

	// write opens path with flags, writes s and closes the file.
	write := func(flags replify.FileOpenFlags, s string) (err error) {
		f, err := exutil.Value(replify.FS.OpenFile(path, flags, 0o600))
		if err != nil {
			return err
		}
		defer func() { err = errors.Join(err, f.Close()) }()
		_, err = f.WriteString(s)
		return err
	}
	// The C flags create the file; CWT also truncates, CWA appends.
	if err := write(replify.CWT, "one "); err != nil {
		return err
	}
	if err := write(replify.CWA, "two "); err != nil {
		return err
	}
	if err := write(replify.AW, "three"); err != nil {
		return err
	}

	for _, flags := range []replify.FileOpenFlags{
		replify.RO, replify.RW, replify.CW, replify.CRW, replify.CRWA, replify.ARW,
	} {
		f, err := exutil.Value(replify.FS.OpenFile(path, flags, 0o600))
		if err != nil {
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		slogger.Info("opened", slogger.String("flags", flags.String()))
	}
	content, err := exutil.Value(replify.FS.ReadString(path))
	if err != nil {
		return err
	}
	slogger.Info("content", slogger.String("value", content))

	// The truncating flags discard the content.
	for _, flags := range []replify.FileOpenFlags{replify.TW, replify.TRW, replify.TARW, replify.CRWT} {
		if err := write(flags, flags.String()); err != nil {
			return err
		}
	}
	if err := locked(path); err != nil {
		return err
	}

	f, w := replify.FS.OpenFile(filepath.Join(dir, "missing"), replify.RO, 0)
	exutil.Show("OpenFile(missing)", f != nil, w)
	return nil
}

// locked reads under a shared lock.
func locked(path string) (err error) {
	f, err := exutil.Value(replify.FS.AtomicOpenFile(path, replify.RO, os.FileMode(0)))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	slogger.Info("read under lock", slogger.String("content", string(data)))
	return nil
}
