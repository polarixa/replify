// Package main saves a manifest as JSON with SnapshotResource, queries it with
// pkg/fj and loads it later to find what changed. A dot in a file name has to
// be escaped in an fj path.
//
// Keep the saved manifest outside the directory it describes, or it shows up as
// a change itself.
//
// Expected: snapshot.json of type application/json, size 5 for docs/a.txt, and
// later changed=[docs/a.txt].
//
// Run: go run ./examples/113_fs_snapshot_resource
package main

import (
	"encoding/json"
	"path/filepath"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/fj"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) (err error) {
	fsys := replify.FS
	docs := filepath.Join(dir, "site", "docs")
	saved := filepath.Join(dir, "snapshot.json")
	if err := exutil.Done(fsys.CreateDir(docs)); err != nil {
		return err
	}
	if err := exutil.Done(fsys.WriteString(filepath.Join(docs, "a.txt"), "hello")); err != nil {
		return err
	}

	res, err := exutil.Value(fsys.SnapshotResource(filepath.Join(dir, "site")))
	if err != nil {
		return err
	}
	defer func() {
		if cerr := res.Close(); err == nil {
			err = cerr
		}
	}()
	content, err := res.ReadAll()
	if err != nil {
		return err
	}
	slogger.Info("resource", slogger.String("name", res.Name()), slogger.String("type", res.ContentType()),
		slogger.Int64("size", fj.Get(content, `docs/a\.txt.size`).Int64()))
	if err := exutil.Done(fsys.WriteString(saved, content)); err != nil {
		return err
	}

	// Some time later, possibly in another process.
	if err := exutil.Done(fsys.WriteString(filepath.Join(docs, "a.txt"), "changed")); err != nil {
		return err
	}
	raw, err := exutil.Value(fsys.ReadBytes(saved))
	if err != nil {
		return err
	}
	var before replify.Manifest
	if err := json.Unmarshal(raw, &before); err != nil {
		return err
	}
	now, err := exutil.Value(fsys.SnapshotDir(filepath.Join(dir, "site")))
	if err != nil {
		return err
	}
	delta, err := exutil.Value(fsys.DiffSnapshots(before, now))
	if err != nil {
		return err
	}
	slogger.Info("since the saved manifest", slogger.Any("changed", delta.Changed))
	return nil
}
