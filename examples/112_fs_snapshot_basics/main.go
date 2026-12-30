// Package main compares a directory with an earlier state of itself using
// SnapshotDir and DiffSnapshots. Files are compared by content, so a new
// modification time alone is not a change, and a rename is a removal plus an
// addition. Symbolic links are skipped; where they cannot be created, the
// example says so and goes on.
//
// Expected: 3 files, no change after a touch, then added=[c.txt d.txt],
// removed=[b.txt], changed=[a.txt], and 404 for a missing directory.
//
// Run: go run ./examples/112_fs_snapshot_basics
package main

import (
	"os"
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
	data := filepath.Join(dir, "data")
	join := func(name string) string { return filepath.Join(data, name) }
	if err := exutil.Done(fsys.CreateDir(filepath.Join(data, "sub"))); err != nil {
		return err
	}
	for _, name := range []string{"a.txt", "b.txt", "sub/same.txt"} {
		if err := exutil.Done(fsys.WriteString(join(name), name)); err != nil {
			return err
		}
	}
	if err := os.Symlink("a.txt", join("link")); err != nil {
		slogger.Warn("symbolic links are not available", slogger.Err(err))
	}
	before, err := exutil.Value(fsys.SnapshotDir(data))
	if err != nil {
		return err
	}
	slogger.Info("snapshot", slogger.Int("files", len(before)))

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(join("a.txt"), later, later); err != nil {
		return err
	}
	if err := report("after a touch", data, before); err != nil {
		return err
	}

	if err := exutil.Done(fsys.WriteString(join("a.txt"), "edited")); err != nil {
		return err
	}
	if err := exutil.Done(fsys.Move(join("b.txt"), join("c.txt"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(join("d.txt"), "new")); err != nil {
		return err
	}
	if err := report("after edits", data, before); err != nil {
		return err
	}
	m, w := fsys.SnapshotDir(join("missing"))
	exutil.Show("SnapshotDir(missing)", m, w)
	return nil
}

func report(title, dir string, before replify.Manifest) error {
	now, err := exutil.Value(replify.FS.SnapshotDir(dir))
	if err != nil {
		return err
	}
	delta, err := exutil.Value(replify.FS.DiffSnapshots(before, now))
	if err != nil {
		return err
	}
	slogger.Info(title, slogger.Any("added", delta.Added), slogger.Any("removed", delta.Removed),
		slogger.Any("changed", delta.Changed))
	return nil
}
