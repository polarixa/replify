// Package main extracts archives that come from others. Unzip refuses names
// that leave the directory before writing anything, and maxBytes stops a small
// archive that expands to a huge one. The number of entries is not limited, so
// also limit the size of the upload.
//
// Expected: 400 for "../evil" with nothing extracted, 413 above the limit, 400
// for a broken archive, and nothing outside the target directory.
//
// Run: go run ./examples/97_fs_unzip_untrusted
package main

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"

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

const limit = 1 << 10

func run(dir string) error {
	fsys := replify.FS
	out := filepath.Join(dir, "out")
	slip := filepath.Join(dir, "slip.zip")
	bomb := filepath.Join(dir, "bomb.zip")
	broken := filepath.Join(dir, "broken.zip")

	if err := makeZip(slip, entry{"ok.txt", "fine"}, entry{"../evil", "pwned"}); err != nil {
		return err
	}
	if err := makeZip(bomb, entry{"zeros", strings.Repeat("\x00", 1<<20)}); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(broken, "not a zip")); err != nil {
		return err
	}

	for _, archive := range []string{slip, bomb, broken} {
		ok, w := fsys.Unzip(archive, out, limit)
		exutil.Show("Unzip("+filepath.Base(archive)+")", ok, w)
		slogger.Info("cause",
			slogger.Bool("unsafeName", errors.Is(w, sysx.ErrUnsafePath)),
			slogger.Bool("tooLarge", errors.Is(w, replify.ErrFileTooLarge)),
			slogger.Bool("corrupt", errors.Is(w, sysx.ErrCorruptArchive)))
	}

	for _, path := range []string{out, filepath.Join(dir, "evil")} {
		found, w := fsys.FileExists(path)
		exutil.Show("FileExists("+filepath.Base(path)+")", found, w)
	}
	return nil
}

type entry struct{ name, content string }

// makeZip writes an archive with the standard library, which accepts any name.
func makeZip(path string, entries ...entry) (err error) {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()

	zw := zip.NewWriter(f)
	for _, e := range entries {
		w, err := zw.Create(e.name)
		if err != nil {
			return err
		}
		if _, err := w.Write([]byte(e.content)); err != nil {
			return err
		}
	}
	return zw.Close()
}
