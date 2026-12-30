// Package main walks through the failures of the snapshot API. None of the
// responses holds a server path. The traversal name is stopped by RootFS.
//
// Expected, in order: 401, 404 (project), 404 (project), 404 (snapshot), 400,
// 404 (file), 400, 403 where symbolic links can be created, and 404 once the
// project directory is gone.
//
// Run: go run ./examples/118_snapshot_rest_errors
package main

import (
	"context"
	"net/http"
	"os"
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

	if err := snapshotapi.Write(dir, map[string]string{"secret.txt": "not yours"}); err != nil {
		return err
	}
	stranger, anonymous := client, client
	stranger.Project = "../.."
	anonymous.Token = "wrong"
	call := func(title string, c snapshotapi.Client, method, path string) error {
		reply, err := c.Do(ctx, method, path, nil)
		if err != nil {
			return err
		}
		snapshotapi.Log(title, reply)
		return nil
	}
	for _, r := range []struct {
		title, method, path string
		client              snapshotapi.Client
	}{
		{"wrong token", "GET", "/snapshots", anonymous},
		{"unknown project", "POST", "/snapshots", stranger},
		{"unknown project", "GET", "/manifest", stranger},
		{"unknown snapshot", "GET", "/snapshots/s9", client},
		{"diff without from", "GET", "/diff", client},
		{"missing file", "GET", "/files/nope.txt", client},
		{"traversal", "GET", "/files/..%2Fsecret.txt", client},
	} {
		if err := call(r.title, r.client, r.method, r.path); err != nil {
			return err
		}
	}
	if err := os.Symlink(filepath.Join(dir, "secret.txt"), filepath.Join(app, "leak")); err != nil {
		slogger.Warn("symbolic links are not available", slogger.Err(err))
	} else if err := call("link out of the project", client, "GET", "/files/leak"); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.RemoveDir(app)); err != nil {
		return err
	}
	return call("project directory gone", client, http.MethodPost, "/snapshots")
}
