// Package main works with path strings and the process directories. Only the
// last group touches the file system.
//
// Expected: the parts of a path; 400 for a result that is empty.
//
// Run: go run ./examples/71_fs_paths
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
	path := filepath.Join(dir, "archive", "report.final.csv")
	show := exutil.Show

	v, w := replify.FS.BaseName(path)
	show("BaseName", v, w)
	v, w = replify.FS.DirName(path)
	show("DirName", v, w)
	v, w = replify.FS.Ext(path)
	show("Ext", v, w)
	v, w = replify.FS.Extname(path)
	show("Extname", v, w)
	v, w = replify.FS.PathNoExt(path)
	show("PathNoExt", v, w)
	v, w = replify.FS.NameNoExt(path)
	show("NameNoExt", v, w)
	v, w = replify.FS.JoinPath("a", "b", "../c")
	show("JoinPath", v, w)
	v, w = replify.FS.CleanPath("a//b/./c/..")
	show("CleanPath", v, w)
	ok, w := replify.FS.IsAbsPath(path)
	show("IsAbsPath(absolute)", ok, w)

	// SplitPath returns a replify.PathSplit.
	split, w := replify.FS.SplitPath(path)
	show("SplitPath", split, w)

	// Failures: nothing meaningful can be returned.
	v, w = replify.FS.Ext("Makefile")
	show("Ext(no extension)", v, w)
	ok, w = replify.FS.IsAbsPath("relative/path")
	show("IsAbsPath(relative)", ok, w)

	// These ask the operating system.
	v, w = replify.FS.AbsPath(".")
	show("AbsPath", v, w)
	v, w = replify.FS.WorkingDir()
	show("WorkingDir", v, w)
	v, w = replify.FS.HomeDir()
	show("HomeDir", v, w)
	v, w = replify.FS.TempDir()
	show("TempDir", v, w)
	return nil
}
