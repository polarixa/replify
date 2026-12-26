// Package main loads payloads that may be large: from a reader, which spills
// to a temporary file above a threshold, and from a producer function.
//
// Expected: a small payload stays in memory, a large one is on disk, and a
// failing producer is reported with its error.
//
// Run: go run ./examples/80_fs_resource_streaming
package main

import (
	"errors"
	"io"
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

var errProducer = errors.New("producer failed")

func run(dir string) error {
	slogger.Info("default threshold", slogger.Int64("bytes", int64(replify.DefaultSpillThreshold)))

	for _, size := range []int{100, 10_000} {
		if err := load(dir, size); err != nil {
			return err
		}
	}
	if err := generated(dir); err != nil {
		return err
	}

	res, err := exutil.Value(replify.FS.NewResource())
	if err != nil {
		return err
	}
	_, w := replify.FS.ResourceFromTempFile(res, func(io.Writer) error { return errProducer })
	slogger.Info("failed producer", slogger.Int("status", w.StatusCode()),
		slogger.Bool("is_producer_error", errors.Is(w, errProducer)))
	_, w = replify.FS.ResourceFromReader(res, nil)
	exutil.Show("ResourceFromReader(nil)", nil, w)
	return res.Close()
}

// load streams size bytes, keeping at most 1 KiB in memory.
func load(dir string, size int) (err error) {
	res, err := exutil.Value(replify.FS.NewResource())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Close()) }() // removes the spill file
	res.WithSpillThreshold(1024).WithTempDir(dir)

	src := strings.NewReader(strings.Repeat("x", size))
	if _, err := exutil.Value(replify.FS.ResourceFromReader(res, src)); err != nil {
		return err
	}
	slogger.Info("from reader", slogger.Int64("size", res.Size()), slogger.Bool("on_disk", res.ActualPath() != ""))
	return nil
}

// generated lets a function write the payload into a temporary file.
func generated(dir string) (err error) {
	res, err := exutil.Value(replify.FS.NewResource())
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, res.Close()) }()
	res.WithName("export.json").WithTempDir(dir)

	if _, err := exutil.Value(replify.FS.ResourceFromTempFile(res, func(out io.Writer) error {
		_, err := io.WriteString(out, `{"ok":true}`)
		return err
	})); err != nil {
		return err
	}
	text, err := exutil.Value(replify.FS.ResourceReadAll(res))
	if err != nil {
		return err
	}
	slogger.Info("generated", slogger.String("type", res.ContentType()), slogger.String("text", text))
	return nil
}
