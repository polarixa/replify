// Package main creates temporary files. Close removes them.
//
// Expected: three files, their sizes, and none left after Close.
//
// Run: go run ./examples/78_fs_temp_files
package main

import (
	"errors"
	"io"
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

func run(dir string) (err error) {
	system, err := exutil.Value(replify.FS.NewTempFile())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, system.Close()) }()

	here, err := exutil.Value(replify.FS.NewTempFileAt(dir, "upload-*.part"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, here.Close()) }()

	named, err := exutil.Value(replify.FS.NewTempFilename("report-*.csv"))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, named.Close()) }()

	for _, temp := range []*replify.TempFile{system, here, named} {
		if _, err := io.WriteString(temp, "payload"); err != nil {
			return err
		}
		info, err := exutil.Value(replify.FS.TempFileStat(temp))
		if err != nil {
			return err
		}
		slogger.Info("temp file", slogger.String("name", filepath.Base(temp.Path())),
			slogger.Int64("size", info.Size()), slogger.String("mode", info.Mode().String()))
	}

	if err := here.Close(); err != nil {
		return err
	}
	ok, w := replify.FS.FileExists(here.Path())
	exutil.Show("FileExists after Close", ok, w)

	info, w := replify.FS.TempFileStat(nil)
	exutil.Show("TempFileStat(nil)", info, w)
	return nil
}
