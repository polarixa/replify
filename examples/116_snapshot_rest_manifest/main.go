// Package main downloads the current manifest as snapshot.json and polls it
// with If-None-Match, so an unchanged tree costs no transfer. The server still
// reads every file to build the manifest.
//
// The ETag covers the whole JSON, so a new modification time changes it too,
// although a diff reports no change.
//
// Expected: 200 as an attachment, the hash of config.yaml, 304, then 200 after
// a touch.
//
// Run: go run ./examples/116_snapshot_rest_manifest
package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/examples/internal/snapshotapi"
	"github.com/polarixa/replify/pkg/fj"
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

	reply, err := client.Do(ctx, http.MethodGet, "/manifest", nil)
	if err != nil {
		return err
	}
	etag := reply.Header.Get("ETag")
	slogger.Info("GET manifest", slogger.Int("status", reply.Status),
		slogger.String("disposition", reply.Header.Get("Content-Disposition")))
	slogger.Info("config.yaml", slogger.String("sha256", fj.GetBytes(reply.Body, `config\.yaml.sha256`).String()))

	cached := http.Header{}
	cached.Set("If-None-Match", etag)
	poll := func(title string) error {
		reply, err := client.Do(ctx, http.MethodGet, "/manifest", cached)
		if err != nil {
			return err
		}
		slogger.Info(title, slogger.Int("status", reply.Status), slogger.Int("bytes", len(reply.Body)))
		return nil
	}
	if err := poll("unchanged"); err != nil {
		return err
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(app, "config.yaml"), later, later); err != nil {
		return err
	}
	return poll("after a touch")
}
