// Package main detects media types from file content and compares them with
// the guess made from the file name. Use the content for uploads, where the
// name is chosen by the sender. Detection reads at most 512 bytes and is a
// hint, not a validation of the file.
//
// Expected: the PNG named "photo.txt" is image/png, the text named
// "fake.png" is text/plain, an empty file is text/plain, and a missing file
// is 404.
//
// Run: go run ./examples/84_fs_mime_content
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
	files := []struct{ name, content string }{
		{"photo.txt", "\x89PNG\r\n\x1a\n"},
		{"fake.png", "just some text"},
		{"empty.bin", ""},
		{"blob", "\x00\x01\x02"},
	}
	for _, f := range files {
		path := filepath.Join(dir, f.name)
		if err := exutil.Done(fsys.WriteString(path, f.content)); err != nil {
			return err
		}
		byContent, err := exutil.Value(fsys.MimeFromContent(path))
		if err != nil {
			return err
		}
		byName, err := exutil.Value(fsys.MimeFromName(f.name))
		if err != nil {
			return err
		}
		slogger.Info(f.name, slogger.String("content", byContent), slogger.String("name", byName))
	}

	ct, w := fsys.MimeFromContent(filepath.Join(dir, "missing"))
	exutil.Show("MimeFromContent(missing)", ct, w)
	return nil
}
