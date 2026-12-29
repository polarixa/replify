// Package main searches a directory tree with WalkDir, Glob and FindFiles.
// Names are printed relative to the temporary directory.
//
// Expected: the walk skips "vendor"; Glob matches one level only; FindFiles
// matches base names at any depth; a malformed pattern is 400 and a missing
// root 404.
//
// Run: go run ./examples/83_fs_walk_find
package main

import (
	"io/fs"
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
	for _, name := range []string{"main.go", "pkg/a.go", "pkg/deep/b.go", "pkg/notes.txt", "vendor/c.go"} {
		path := filepath.Join(dir, name)
		if err := exutil.Done(fsys.CreateDir(filepath.Dir(path))); err != nil {
			return err
		}
		if err := exutil.Done(fsys.WriteString(path, name)); err != nil {
			return err
		}
	}

	var walked []string
	err := exutil.Done(fsys.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "vendor" {
				return fs.SkipDir
			}
			return nil
		}
		walked = append(walked, path)
		return nil
	}))
	if err != nil {
		return err
	}
	if err := show("WalkDir", dir, walked); err != nil {
		return err
	}

	matched, err := exutil.Value(fsys.Glob(filepath.Join(dir, "pkg", "*.go")))
	if err != nil {
		return err
	}
	if err := show("Glob pkg/*.go", dir, matched); err != nil {
		return err
	}

	found, err := exutil.Value(fsys.FindFiles(dir, "*.go"))
	if err != nil {
		return err
	}
	if err := show("FindFiles *.go", dir, found); err != nil {
		return err
	}

	// No match is a success with nothing in it.
	none, err := exutil.Value(fsys.Glob(filepath.Join(dir, "*.rs")))
	if err != nil {
		return err
	}
	slogger.Info("Glob without a match", slogger.Int("count", len(none)))

	bad, w := fsys.Glob("[")
	exutil.Show("Glob(malformed)", bad, w)
	missing, w := fsys.FindFiles(filepath.Join(dir, "missing"), "*")
	exutil.Show("FindFiles(missing root)", missing, w)
	return nil
}

// show logs paths relative to dir, with forward slashes.
func show(call, dir string, paths []string) error {
	names := make([]string, 0, len(paths))
	for _, path := range paths {
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		names = append(names, filepath.ToSlash(name))
	}
	slogger.Info(call, slogger.Any("files", names))
	return nil
}
