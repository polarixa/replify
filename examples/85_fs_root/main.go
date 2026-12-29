// Package main confines file access to one directory with FS.OpenRoot, for
// names that come from untrusted input. FS.SafeJoin only checks the name
// itself; it does not see symbolic links.
//
// Expected: files are written, read, listed and removed inside the root;
// "../secret" and an absolute name are 400; a link that leaves the root is
// 403; the file outside keeps its content.
//
// Creating links may need extra rights on Windows; that step is then skipped.
//
// Run: go run ./examples/85_fs_root
package main

import (
	"errors"
	"os"
	"path/filepath"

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

func run(dir string) (err error) {
	fsys := replify.FS
	base := filepath.Join(dir, "uploads")
	secret := filepath.Join(dir, "secret")
	if err := exutil.Done(fsys.CreateDir(base)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(secret, "keep me")); err != nil {
		return err
	}

	root, err := exutil.Value(fsys.OpenRoot(base))
	if err != nil {
		return err
	}
	defer func() {
		if cerr := exutil.Done(root.Close()); err == nil {
			err = cerr
		}
	}()

	if err := exutil.Done(root.WriteFile("note.txt", []byte("hello"), 0o600)); err != nil {
		return err
	}
	data, err := exutil.Value(root.ReadFile("note.txt"))
	if err != nil {
		return err
	}
	names, err := exutil.Value(root.ListDir("."))
	if err != nil {
		return err
	}
	slogger.Info("inside", slogger.String("content", string(data)), slogger.Any("entries", names))

	for _, name := range []string{"../secret", secret} {
		_, w := root.ReadFile(name)
		exutil.Show("ReadFile(unsafe name)", errors.Is(w, sysx.ErrUnsafePath), w)
	}

	if err := os.Symlink(filepath.Join("..", "secret"), filepath.Join(base, "leak")); err != nil {
		slogger.Warn("cannot create a link, skipping", slogger.Err(err))
	} else {
		ok, w := root.WriteFile("leak", []byte("overwritten"), 0o600)
		exutil.Show("WriteFile(link out of root)", ok, w)
		slogger.Info("escape", slogger.Bool("ErrPathEscape", errors.Is(w, sysx.ErrPathEscape)))
		// Remove deletes the link itself, not its target.
		if err := exutil.Done(root.Remove("leak")); err != nil {
			return err
		}
	}

	if err := exutil.Done(root.Remove("note.txt")); err != nil {
		return err
	}
	ok, w := root.Remove(".")
	exutil.Show("Remove(root)", ok, w)

	// SafeJoin builds a path for trusted trees without opening anything.
	joined, w := fsys.SafeJoin(base, "a/b.txt")
	rel, err := filepath.Rel(dir, joined)
	if err != nil || w.IsError() {
		return errors.Join(err, w)
	}
	exutil.Show("SafeJoin", filepath.ToSlash(rel), w)
	bad, w := fsys.SafeJoin(base, "a/../../secret")
	exutil.Show("SafeJoin(dot dot)", bad, w)

	content, err := exutil.Value(fsys.ReadString(secret))
	if err != nil {
		return err
	}
	slogger.Info("outside", slogger.String("secret", content))
	return nil
}
