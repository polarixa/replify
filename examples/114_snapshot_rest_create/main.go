// Package main takes snapshots through a REST API and reads them back. The
// client names a project, never a directory. The server, the Service interface
// behind it and the client are in examples/internal/snapshotapi. It runs
// in-process.
//
// Expected: 201 with a Location, two snapshots of 3 and 4 files in the list,
// and the size of static/app.js from the first one.
//
// Run: go run ./examples/114_snapshot_rest_create
package main

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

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

	reply, err := client.Do(ctx, http.MethodPost, "/snapshots", nil)
	if err != nil {
		return err
	}
	snapshotapi.Log("POST snapshots", reply)
	slogger.Info("created", slogger.String("location", reply.Header.Get("Location")))

	if err := snapshotapi.Write(app, map[string]string{"static/logo.svg": "<svg/>"}); err != nil {
		return err
	}
	if _, err := client.Create(ctx); err != nil {
		return err
	}
	list, err := client.List(ctx)
	if err != nil {
		return err
	}
	for _, info := range list {
		slogger.Info("listed", slogger.String("id", info.ID), slogger.Int("files", info.Files))
	}
	first, err := client.Get(ctx, list[0].ID)
	if err != nil {
		return err
	}
	slogger.Info("first", slogger.Int64("appJSBytes", first.Manifest["static/app.js"].Size))
	return nil
}
