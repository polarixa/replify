// Package main keeps a local mirror equal to a server project: diff the local
// manifest with the server's, download what is added or changed, verify each
// file and delete what is gone.
//
// Manifest keys come from the server, so each one is checked with SafeJoin
// before it touches the disk. That check is lexical: the mirror must be a
// directory that only this client writes to. Empty directories are left behind.
//
// Expected: 3 downloads, then 2 downloads and 1 deletion, then nothing to do.
//
// Run: go run ./examples/117_snapshot_rest_sync
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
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
	mirror := filepath.Join(dir, "mirror")
	if err := exutil.Done(replify.FS.CreateDir(mirror)); err != nil {
		return err
	}
	if err := sync(ctx, client, mirror); err != nil {
		return err
	}
	if err := snapshotapi.Write(app, map[string]string{"config.yaml": "port: 8080\n", "static/new.css": "a{}"}); err != nil {
		return err
	}
	if err := exutil.Done(replify.FS.RemoveFileIfExist(filepath.Join(app, "static", "old.css"))); err != nil {
		return err
	}
	if err := sync(ctx, client, mirror); err != nil {
		return err
	}
	return sync(ctx, client, mirror)
}

func sync(ctx context.Context, client snapshotapi.Client, mirror string) error {
	reply, err := client.Do(ctx, http.MethodGet, "/manifest", nil)
	if err != nil {
		return err
	}
	if reply.Status != http.StatusOK {
		return errors.New("manifest: " + reply.Message)
	}
	var remote replify.Manifest
	if err := json.Unmarshal(reply.Body, &remote); err != nil {
		return err
	}
	local, err := exutil.Value(replify.FS.SnapshotDir(mirror))
	if err != nil {
		return err
	}
	delta, err := exutil.Value(replify.FS.DiffSnapshots(local, remote))
	if err != nil {
		return err
	}
	wanted := append(delta.Added, delta.Changed...)
	for _, name := range wanted {
		path, err := exutil.Value(replify.FS.SafeJoin(mirror, name))
		if err != nil {
			return err
		}
		data, err := client.File(ctx, name)
		if err != nil {
			return err
		}
		if err := exutil.Done(replify.FS.CreateDir(filepath.Dir(path))); err != nil {
			return err
		}
		if err := exutil.Done(replify.FS.WriteBytes(path, data)); err != nil {
			return err
		}
		// Fails if the file changed on the server since the manifest was made.
		if err := exutil.Done(replify.FS.VerifyFile(path, remote[name].SHA256)); err != nil {
			return err
		}
	}
	for _, name := range delta.Removed {
		path, err := exutil.Value(replify.FS.SafeJoin(mirror, name))
		if err != nil {
			return err
		}
		if err := exutil.Done(replify.FS.RemoveFileIfExist(path)); err != nil {
			return err
		}
	}
	slogger.Info("synced", slogger.Int("downloaded", len(wanted)), slogger.Int("deleted", len(delta.Removed)))
	return nil
}
