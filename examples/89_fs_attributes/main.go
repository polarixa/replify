// Package main changes the mode, times and owner of a file. On Windows only the
// owner's write bit of a mode has an effect, and Chown is not supported.
//
// Expected on Linux and macOS: mode -rw-r-----, the given time, a successful
// Chown that changes nothing, and 404 for a missing file.
//
// Run: go run ./examples/89_fs_attributes
package main

import (
	"errors"
	"path/filepath"
	"time"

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
	path := filepath.Join(dir, "report.txt")
	if err := exutil.Done(fsys.WriteString(path, "data")); err != nil {
		return err
	}

	if err := exutil.Done(fsys.Chmod(path, 0o640)); err != nil {
		return err
	}
	mode, err := exutil.Value(fsys.FileMode(path))
	if err != nil {
		return err
	}
	slogger.Info("mode", slogger.String("value", mode.String()))

	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := exutil.Done(fsys.Chtimes(path, when, when)); err != nil {
		return err
	}
	modified, err := exutil.Value(fsys.FileModTime(path))
	if err != nil {
		return err
	}
	slogger.Info("modified", slogger.String("value", modified.UTC().Format(time.RFC3339)))

	// -1 leaves an id as it is; a real change usually needs privileges.
	ok, w := fsys.Chown(path, -1, -1)
	exutil.Show("Chown", ok, w)
	if errors.Is(w, sysx.ErrChownUnsupported) {
		slogger.Info("this system has no numeric owners")
	}

	ok, w = fsys.Chmod(filepath.Join(dir, "missing"), 0o600)
	exutil.Show("Chmod(missing)", ok, w)
	return nil
}
