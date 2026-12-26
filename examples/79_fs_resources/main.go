// Package main uses a Resource: a named, seekable payload from memory or from
// a file.
//
// ResourceCopyTo and ResourceDrain read from the current position, so rewind
// before reading again.
//
// Expected: the payload read several ways, then two 400 responses.
//
// Run: go run ./examples/79_fs_resources
package main

import (
	"errors"
	"io"
	"os"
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

func run(dir string) (err error) {
	// In memory. NewMemBlob wraps a slice without copying it.
	blob, err := exutil.Value(replify.FS.NewMemBlob([]byte("in a blob")))
	if err != nil {
		return err
	}
	res, err := exutil.Value(replify.FS.NewResource())
	if err != nil {
		return err
	}
	res.WithName("users.csv").WithContentType(replify.MimeCSV).WithContent(blob).WithSize(blob.Len())
	defer func() { err = errors.Join(err, res.Close()) }()

	var sb strings.Builder
	n, err := exutil.Value(replify.FS.ResourceCopyTo(res, &sb))
	if err != nil {
		return err
	}
	again, w := replify.FS.ResourceCopyTo(res, io.Discard)
	exutil.Show("ResourceCopyTo without rewind", again, w)
	if err := exutil.Done(replify.FS.ResourceRewind(res)); err != nil {
		return err
	}
	drained, err := exutil.Value(replify.FS.ResourceDrain(res))
	if err != nil {
		return err
	}
	text, err := exutil.Value(replify.FS.ResourceReadAll(res)) // rewinds itself
	if err != nil {
		return err
	}
	data, err := exutil.Value(replify.FS.ResourceReadAllBytes(res))
	if err != nil {
		return err
	}
	slogger.Info("memory resource", slogger.Int64("copied", n), slogger.Int64("drained", drained),
		slogger.String("text", text), slogger.Int("bytes", len(data)), slogger.String("type", res.ContentType()))

	return fromDisk(filepath.Join(dir, "doc.sql"))
}

// fromDisk adopts a file, by handle and by path. Close keeps the file.
func fromDisk(path string) (err error) {
	if err := exutil.Done(replify.FS.WriteString(path, "SELECT 1;")); err != nil {
		return err
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	byHandle, err := exutil.Value(replify.FS.ResourceFromFile(newResource(), file))
	if err != nil {
		return errors.Join(err, file.Close())
	}
	defer func() { err = errors.Join(err, byHandle.Close()) }() // closes file

	// Pass false: with true the file is closed at once and cannot be read.
	byPath, err := exutil.Value(replify.FS.ResourceFromPath(newResource(), path, false))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, byPath.Close()) }()

	for _, res := range []*replify.Resource{byHandle, byPath} {
		text, err := exutil.Value(replify.FS.ResourceReadAll(res))
		if err != nil {
			return err
		}
		slogger.Info("file resource", slogger.String("name", res.Name()),
			slogger.Int64("size", res.Size()), slogger.String("text", text))
	}

	_, w := replify.FS.ResourceFromPath(newResource(), "", false)
	exutil.Show("ResourceFromPath(empty)", nil, w)
	_, w = replify.FS.ResourceFromFile(nil, nil)
	exutil.Show("ResourceFromFile(nil)", nil, w)
	return nil
}

// newResource returns an empty resource; NewResource never fails.
func newResource() *replify.Resource {
	res, _ := replify.FS.NewResource()
	return res
}
