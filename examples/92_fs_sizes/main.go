// Package main measures a directory tree and the file system that holds it.
// DirSize adds up file lengths and neither follows nor counts links.
//
// Expected: a tree of 1300 bytes, 400 for a file passed as a directory, and
// plausible disk figures (they differ per machine, so only checks are shown).
//
// Run: go run ./examples/92_fs_sizes
package main

import (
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
	fsys := replify.FS
	tree := filepath.Join(dir, "tree")
	if err := exutil.Done(fsys.CreateDir(filepath.Join(tree, "sub"))); err != nil {
		return err
	}
	for name, size := range map[string]int{"a.bin": 1000, "sub/b.bin": 300, "empty": 0} {
		if err := exutil.Done(fsys.WriteString(filepath.Join(tree, name), strings.Repeat("x", size))); err != nil {
			return err
		}
	}

	size, err := exutil.Value(fsys.DirSize(tree))
	if err != nil {
		return err
	}
	human, err := exutil.Value(fsys.HumanizeBytes(size))
	if err != nil {
		return err
	}
	slogger.Info("tree", slogger.Int64("bytes", size), slogger.String("size", human))

	bad, w := fsys.DirSize(filepath.Join(tree, "a.bin"))
	exutil.Show("DirSize(file)", bad, w)

	var usage replify.Usage
	usage, w = fsys.DiskUsage(tree)
	if w.IsError() {
		exutil.Show("DiskUsage", usage, w) // 501 on unsupported systems
		return nil
	}
	slogger.Info("disk",
		slogger.Bool("hasSize", usage.Total > 0),
		slogger.Bool("freeWithinTotal", usage.Free <= usage.Total),
		slogger.Bool("roomForTree", usage.Free > uint64(size)))
	return nil
}
