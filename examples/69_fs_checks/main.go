// Package main asks questions about files. A false answer is a failed
// response whose status says why.
//
// Expected: true answers with 200; false answers with 400, 403, 404 or 409.
// The permission results assume Linux or macOS and a user that is not root.
//
// Run: go run ./examples/69_fs_checks
package main

import (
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
	file := filepath.Join(dir, "notes.txt")
	binary := filepath.Join(dir, "data.bin")
	link := filepath.Join(dir, "link")
	missing := filepath.Join(dir, "missing")
	if err := exutil.Done(replify.FS.WriteString(file, "plain text")); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.WriteBytes(binary, []byte{0, 1, 2})); err != nil {
		return err
	}
	if err := os.Symlink(file, link); err != nil {
		slogger.Info("symbolic links are not available here", slogger.Err(err))
	}

	show := exutil.Show
	ok, w := replify.FS.FileExists(file)
	show("FileExists(file)", ok, w)
	ok, w = replify.FS.FileExists(missing)
	show("FileExists(missing)", ok, w)
	ok, w = replify.FS.DirExists(dir)
	show("DirExists(dir)", ok, w)
	ok, w = replify.FS.IsDir(file)
	show("IsDir(file)", ok, w)
	ok, w = replify.FS.IsFile(file)
	show("IsFile(file)", ok, w)
	ok, w = replify.FS.IsSymlink(link)
	show("IsSymlink(link)", ok, w)
	ok, w = replify.FS.IsBinary(binary)
	show("IsBinary(binary)", ok, w)
	ok, w = replify.FS.IsBinary(file)
	show("IsBinary(text)", ok, w)
	ok, w = replify.FS.IsDirEmpty(dir)
	show("IsDirEmpty(dir with files)", ok, w)
	ok, w = replify.FS.IsSafeDirEmpty(missing)
	show("IsSafeDirEmpty(missing)", ok, w)

	// These three are advisory: prefer doing the operation and checking it.
	if err := os.Chmod(file, 0o400); err != nil {
		return err
	}
	ok, w = replify.FS.IsReadable(file)
	show("IsReadable(mode 0400)", ok, w)
	ok, w = replify.FS.IsWritable(file)
	show("IsWritable(mode 0400)", ok, w)
	ok, w = replify.FS.IsExecutable(file)
	show("IsExecutable(mode 0400)", ok, w)
	return os.Chmod(file, 0o600)
}
