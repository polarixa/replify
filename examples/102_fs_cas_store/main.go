// Package main stores content under its SHA-256 with PutCAS, so equal uploads
// are kept once, and detects damage with VerifyFile. PutCAS trusts a file that
// is already there, so verify it when integrity matters.
//
// Unlike FilesEqual, a mismatch from VerifyFile is a failure with 400.
//
// Expected: the same path twice, a different one for other content, a
// successful check, then 400 after the file is damaged and 404 when missing.
//
// Run: go run ./examples/102_fs_cas_store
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
	fsys := replify.FS
	store := filepath.Join(dir, "store")

	first, err := exutil.Value(fsys.PutCAS(store, []byte("invoice 42")))
	if err != nil {
		return err
	}
	again, err := exutil.Value(fsys.PutCAS(store, []byte("invoice 42")))
	if err != nil {
		return err
	}
	other, err := exutil.Value(fsys.PutCAS(store, []byte("invoice 43")))
	if err != nil {
		return err
	}
	slogger.Info("stored", slogger.String("path", first),
		slogger.Bool("deduplicated", first == again), slogger.Bool("otherDiffers", first != other))

	path := filepath.Join(store, first)
	digest := strings.ReplaceAll(first, "/", "") // the path is the digest
	ok, w := fsys.VerifyFile(path, digest)
	exutil.Show("VerifyFile", ok, w)

	if err := exutil.Done(fsys.WriteString(path, "tampered")); err != nil {
		return err
	}
	ok, w = fsys.VerifyFile(path, digest)
	exutil.Show("VerifyFile(damaged)", ok, w)
	ok, w = fsys.VerifyFile(path+".missing", digest)
	exutil.Show("VerifyFile(missing)", ok, w)
	return nil
}
