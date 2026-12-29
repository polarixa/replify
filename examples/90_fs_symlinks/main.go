// Package main creates, reads and resolves symbolic links. ReadLink returns the
// stored target; EvalSymlinks follows it and fails if it does not exist.
// Resolving a link does not confine it: use FS.OpenRoot (example 85).
//
// Expected: target "data.txt", resolved name data.txt, 409 for an existing
// link, 400 for ReadLink on a regular file and 404 for a dangling link.
//
// Creating links may need extra rights on Windows.
//
// Run: go run ./examples/90_fs_symlinks
package main

import (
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
	data := filepath.Join(dir, "data.txt")
	link := filepath.Join(dir, "current")
	if err := exutil.Done(fsys.WriteString(data, "v1")); err != nil {
		return err
	}

	// A relative target is resolved from the directory of the link.
	if err := exutil.Done(fsys.CreateSymlink("data.txt", link)); err != nil {
		return err
	}
	target, err := exutil.Value(fsys.ReadLink(link))
	if err != nil {
		return err
	}
	resolved, err := exutil.Value(fsys.EvalSymlinks(link))
	if err != nil {
		return err
	}
	slogger.Info("link", slogger.String("target", target), slogger.String("resolved", filepath.Base(resolved)))

	ok, w := fsys.CreateSymlink("data.txt", link)
	exutil.Show("CreateSymlink(existing)", ok, w)
	got, w := fsys.ReadLink(data)
	exutil.Show("ReadLink(regular file)", got, w)

	dangling := filepath.Join(dir, "dangling")
	if err := exutil.Done(fsys.CreateSymlink("nowhere", dangling)); err != nil {
		return err
	}
	stored, err := exutil.Value(fsys.ReadLink(dangling))
	if err != nil {
		return err
	}
	slogger.Info("dangling", slogger.String("target", stored))
	gone, w := fsys.EvalSymlinks(dangling)
	exutil.Show("EvalSymlinks(dangling)", gone, w)
	return nil
}
