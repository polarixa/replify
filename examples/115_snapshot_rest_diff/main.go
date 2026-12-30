// Package main asks a REST API what changed, between two stored snapshots and
// between a snapshot and the files as they are now. "Nothing changed" is a
// normal 200 answer with empty lists.
//
// Expected: empty lists first, then added=[static/new.css],
// removed=[static/old.css], changed=[config.yaml] against now and between the
// two snapshots, and the reverse from the second to the first.
//
// Run: go run ./examples/115_snapshot_rest_diff
package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/examples/internal/snapshotapi"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) error {
	app := filepath.Join(dir, "app")
	if err := snapshotapi.Write(app, map[string]string{
		"config.yaml": "port: 80\n", "static/app.js": "v1", "static/old.css": "body{}",
	}); err != nil {
		return err
	}
	svc := snapshotapi.NewFileService(map[string]string{"web": app})
	srv, client := snapshotapi.Serve(svc, "web")
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	first, err := client.Create(ctx)
	if err != nil {
		return err
	}
	show := func(title, from, to string) error {
		delta, err := client.Diff(ctx, from, to)
		if err != nil {
			return err
		}
		slogger.Info(title, slogger.Any("added", delta.Added), slogger.Any("removed", delta.Removed),
			slogger.Any("changed", delta.Changed))
		return nil
	}
	if err := show("nothing yet", first.ID, ""); err != nil {
		return err
	}
	if err := snapshotapi.Write(app, map[string]string{"config.yaml": "port: 8080\n", "static/new.css": "a{}"}); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.RemoveFileIfExist(filepath.Join(app, "static", "old.css"))); err != nil {
		return err
	}
	if err := show("against now", first.ID, ""); err != nil {
		return err
	}
	second, err := client.Create(ctx)
	if err != nil {
		return err
	}
	if err := show("first to second", first.ID, second.ID); err != nil {
		return err
	}
	return show("second to first", second.ID, first.ID)
}
