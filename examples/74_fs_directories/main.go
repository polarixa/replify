// Package main creates, lists and removes directories. The Remove and Clear
// methods delete recursively; here only inside a temporary directory.
//
// Expected: sorted listings, then an empty directory and finally none.
//
// Run: go run ./examples/74_fs_directories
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
	root := filepath.Join(dir, "project")
	at := func(name string) string { return filepath.Join(root, name) }
	fsys := replify.FS

	if err := exutil.Done(fsys.CreateDir(root)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.CreateDirs(0o750, at("logs"), at("cache/img"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.CreateSubDirs(0o750, root, "cmd", "pkg")); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(at("README.md"), "# project")); err != nil {
		return err
	}

	all, err := exutil.Value(fsys.ListDir(root))
	if err != nil {
		return err
	}
	files, err := exutil.Value(fsys.ListDirFiles(root))
	if err != nil {
		return err
	}
	dirs, err := exutil.Value(fsys.ListDirDirs(root))
	if err != nil {
		return err
	}
	slogger.Info("listing", slogger.Any("all", all), slogger.Any("files", files), slogger.Any("dirs", dirs))

	// A directory with content is not removed by the single-entry method.
	ok, w := fsys.RemoveFileIfExist(at("cache"))
	exutil.Show("RemoveFileIfExist(non-empty)", ok, w)

	if err := exutil.Done(fsys.RemoveDirIfExist(at("cache"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.ClearDir(root)); err != nil { // keeps root
		return err
	}
	empty, w := fsys.IsDirEmpty(root)
	exutil.Show("IsDirEmpty after ClearDir", empty, w)

	if err := exutil.Done(fsys.RemoveDir(root)); err != nil {
		return err
	}
	exists, w := fsys.DirExists(root)
	exutil.Show("DirExists after RemoveDir", exists, w)

	ok, w = fsys.CreateSubDirs(0o750, "", "x")
	exutil.Show("CreateSubDirs(empty parent)", ok, w)
	return nil
}
