// Package main shows the ways to write: replace, replace atomically, and
// append. It ends with a write into a missing directory.
//
// Expected: each file's content, then a 404.
//
// Run: go run ./examples/73_fs_writing
package main

import (
	"path/filepath"
	"strings"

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
	at := func(name string) string { return filepath.Join(dir, name) }
	fsys := replify.FS

	steps := []func() error{
		// Replace the whole file. Parent directories must exist.
		func() error { return exutil.Done(fsys.WriteBytes(at("a"), []byte("bytes"))) },
		func() error { return exutil.Done(fsys.WriteString(at("b"), "string")) },
		func() error { return exutil.Done(fsys.WriteLines(at("c"), []string{"one", "two"})) },
		// Serialized per path within this process.
		func() error { return exutil.Done(fsys.WriteBytesWithLocked(at("d"), []byte("locked"))) },
		// Readers see the old or the new content, never part of it.
		func() error { return exutil.Done(fsys.AtomicWriteBytes(at("conf/e"), []byte("atomic"))) },
		// Append.
		func() error { return exutil.Done(fsys.AppendBytes(at("a"), []byte("+more"))) },
		func() error { return exutil.Done(fsys.AppendString(at("b"), "+more")) },
		// Append with a separator between entries; creates parent directories.
		func() error { return exutil.Done(fsys.AppendOrWriteBytes(at("log/f"), []byte("first"), []byte("\n"))) },
		func() error {
			return exutil.Done(fsys.AppendOrCopyFrom(at("log/f"), strings.NewReader("second"), []byte("\n")))
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	for _, name := range []string{"a", "b", "c", "d", "conf/e", "log/f"} {
		content, err := exutil.Value(fsys.ReadString(at(name)))
		if err != nil {
			return err
		}
		slogger.Info("file", slogger.String("name", name), slogger.String("content", content))
	}

	ok, w := fsys.WriteString(at("no/such/dir"), "x")
	exutil.Show("WriteString(missing parent)", ok, w)
	return nil
}
