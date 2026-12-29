// Package main compares files and stores uploads without overwriting. Unlike
// other predicates, FilesEqual answers false with a successful response when
// the files differ, so check w.IsError before using the answer.
//
// UniqueName reserves nothing: create the file with O_EXCL and ask again if
// someone else took the name.
//
// Expected: report.txt, report (1).txt, report (2).txt; true for equal files,
// false with status 200 for different ones and 404 for a missing one.
//
// Run: go run ./examples/91_fs_compare_unique
package main

import (
	"errors"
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
	wanted := filepath.Join(dir, "report.txt")

	var saved []string
	for _, content := range []string{"first", "second", "first"} {
		path, err := save(wanted, content)
		if err != nil {
			return err
		}
		saved = append(saved, path)
		slogger.Info("saved", slogger.String("name", filepath.Base(path)))
	}

	for _, other := range []string{saved[2], saved[1], filepath.Join(dir, "missing")} {
		equal, w := fsys.FilesEqual(saved[0], other)
		exutil.Show("FilesEqual(report.txt, "+filepath.Base(other)+")", equal, w)
	}
	return nil
}

// save writes content to path, or to the next free name.
func save(path, content string) (string, error) {
	for range 10 {
		name, err := exutil.Value(replify.FS.UniqueName(path))
		if err != nil {
			return "", err
		}
		f, w := replify.FS.OpenFile(name, replify.CW|replify.FileOpenFlags(os.O_EXCL), 0o600)
		if errors.Is(w, fs.ErrExist) {
			continue // lost the race for this name
		}
		if w.IsError() {
			return "", w
		}
		_, err = f.WriteString(content)
		return name, errors.Join(err, f.Close())
	}
	return "", errors.New("no free name after 10 attempts")
}
