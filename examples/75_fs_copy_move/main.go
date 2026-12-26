// Package main copies, moves, touches, truncates and removes files.
//
// Expected: successful operations, then 400 for copying a file onto itself and
// for copying a directory into itself.
//
// Run: go run ./examples/75_fs_copy_move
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
	at := func(name string) string { return filepath.Join(dir, name) }
	fsys := replify.FS

	if err := exutil.Done(fsys.CreateDir(at("src/nested"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(at("src/nested/data.txt"), "0123456789")); err != nil {
		return err
	}
	if err := exutil.Done(fsys.CopyFile(at("src/nested/data.txt"), at("copy.txt"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.CopyDir(at("src"), at("backup"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.Move(at("copy.txt"), at("moved.txt"))); err != nil {
		return err
	}
	if err := exutil.Done(fsys.TruncateFile(at("moved.txt"), 4)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.Touch(at("marker"))); err != nil {
		return err
	}
	moved, err := exutil.Value(fsys.ReadString(at("moved.txt")))
	if err != nil {
		return err
	}
	backed, err := exutil.Value(fsys.ReadString(at("backup/nested/data.txt")))
	if err != nil {
		return err
	}
	slogger.Info("done", slogger.String("truncated", moved), slogger.String("backup", backed))

	if err := exutil.Done(fsys.RemoveFileIfExist(at("marker"))); err != nil {
		return err
	}
	// Removing it again is still a success.
	if err := exutil.Done(fsys.RemoveFileIfExist(at("marker"))); err != nil {
		return err
	}

	ok, w := fsys.CopyFile(at("moved.txt"), at("moved.txt"))
	exutil.Show("CopyFile onto itself", ok, w)
	ok, w = fsys.CopyDir(at("src"), at("src/inside"))
	exutil.Show("CopyDir into itself", ok, w)
	ok, w = fsys.Move(at("missing"), at("anywhere"))
	exutil.Show("Move(missing)", ok, w)
	return nil
}
