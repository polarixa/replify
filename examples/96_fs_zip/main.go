// Package main archives a directory with ZipDir and extracts it with Unzip.
// Symbolic links are skipped without an error, so do not rely on an archive to
// carry them. For archives from others, see example 97.
//
// Expected: the extracted files are docs/guide.md, readme.txt and the empty
// directory cache; the link is not in the archive.
//
// Creating links may need extra rights on Windows; the output is the same.
//
// Run: go run ./examples/96_fs_zip
package main

import (
	"io/fs"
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
	fsys := replify.FS
	site := filepath.Join(dir, "site")
	for _, sub := range []string{"docs", "cache"} {
		if err := exutil.Done(fsys.CreateDir(filepath.Join(site, sub))); err != nil {
			return err
		}
	}
	for name, content := range map[string]string{"readme.txt": "hello", "docs/guide.md": "# guide"} {
		if err := exutil.Done(fsys.WriteString(filepath.Join(site, name), content)); err != nil {
			return err
		}
	}
	if err := os.Symlink("readme.txt", filepath.Join(site, "latest")); err != nil {
		slogger.Warn("cannot create a link", slogger.Err(err))
	}

	archive := filepath.Join(dir, "site.zip")
	if err := exutil.Done(fsys.ZipDir(site, archive)); err != nil {
		return err
	}
	out := filepath.Join(dir, "out")
	if err := exutil.Done(fsys.Unzip(archive, out, 1<<20)); err != nil {
		return err
	}

	var entries []string
	err := exutil.Done(fsys.WalkDir(out, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == out {
			return err
		}
		name, err := filepath.Rel(out, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			name += "/"
		}
		entries = append(entries, filepath.ToSlash(name))
		return nil
	}))
	if err != nil {
		return err
	}
	slogger.Info("extracted", slogger.Any("entries", entries))

	ok, w := fsys.ZipDir(filepath.Join(site, "readme.txt"), archive)
	exutil.Show("ZipDir(file)", ok, w)
	return nil
}
