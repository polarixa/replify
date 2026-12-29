// Package main uses SaveChunk and MergeChunks without HTTP: chunks arrive out
// of order, one is missing at first, and the merge happens once all are there.
// MergeChunks deletes the chunks afterwards.
//
// Expected: 409 ErrChunksIncomplete with no destination file, then 200 with the
// content "one two three", no chunk directory, and 400 for a bad upload ID.
//
// Run: go run ./examples/105_fs_chunk_basics
package main

import (
	"errors"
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
	chunks := filepath.Join(dir, "chunks")
	dst := filepath.Join(dir, "result.txt")
	parts := []string{"one ", "two ", "three"}

	for _, i := range []int{2, 0} {
		if err := exutil.Done(fsys.SaveChunk(chunks, "upload-1", i, []byte(parts[i]))); err != nil {
			return err
		}
	}
	ok, w := fsys.MergeChunks(chunks, "upload-1", dst, len(parts))
	exutil.Show("MergeChunks", ok, w)
	exists, _ := fsys.FileExists(dst) // false is also the answer for a missing file
	slogger.Info("incomplete", slogger.Bool("ErrChunksIncomplete", errors.Is(w, replify.ErrChunksIncomplete)),
		slogger.Bool("dstExists", exists))

	if err := exutil.Done(fsys.SaveChunk(chunks, "upload-1", 1, []byte(parts[1]))); err != nil {
		return err
	}
	ok, w = fsys.MergeChunks(chunks, "upload-1", dst, len(parts))
	exutil.Show("MergeChunks", ok, w)
	content, err := exutil.Value(fsys.ReadString(dst))
	if err != nil {
		return err
	}
	left, _ := fsys.DirExists(filepath.Join(chunks, "upload-1"))
	slogger.Info("merged", slogger.String("content", content), slogger.Bool("chunksLeft", left))

	ok, w = fsys.SaveChunk(chunks, "../escape", 0, []byte("x"))
	exutil.Show("SaveChunk(../escape)", ok, w)
	return nil
}
