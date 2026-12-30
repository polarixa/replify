package snapshotapi

import (
	"path/filepath"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
)

// Write creates the files below dir, keyed by slash-separated names. It sets up
// the example projects; the names are trusted.
func Write(dir string, files map[string]string) error {
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := exutil.Done(replify.FS.CreateDir(filepath.Dir(path))); err != nil {
			return err
		}
		if err := exutil.Done(replify.FS.WriteString(path, content)); err != nil {
			return err
		}
	}
	return nil
}
