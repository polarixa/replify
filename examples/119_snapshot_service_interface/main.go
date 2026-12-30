// Package main shows what the Service interface gives: a decorator adds a drift
// alert without touching the handlers or the storage, and a fake
// implementation tests the HTTP layer without files.
//
// Expected: an alert naming config.yaml when the diff is requested, then 200
// with the fake's answer and 500 "internal error" for a failure whose details
// stay in the server log.
//
// Run: go run ./examples/119_snapshot_service_interface
package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"slices"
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

// drift warns when a protected file has changed. The embedded Service provides
// the other methods.
type drift struct {
	snapshotapi.Service
	protected string
}

func (d drift) Diff(ctx context.Context, project, from, to string) (replify.Delta, error) {
	delta, err := d.Service.Diff(ctx, project, from, to)
	if err == nil && (slices.Contains(delta.Changed, d.protected) || slices.Contains(delta.Removed, d.protected)) {
		slogger.Warn("protected file changed", slogger.String("project", project), slogger.String("file", d.protected))
	}
	return delta, err
}

// fake implements only what the test calls.
type fake struct{ snapshotapi.Service }

func (fake) List(context.Context, string) ([]snapshotapi.Info, error) {
	return []snapshotapi.Info{{ID: "fixed", Files: 7}}, nil
}

func (fake) Create(context.Context, string) (snapshotapi.Info, error) {
	return snapshotapi.Info{}, errors.New("disk /dev/sda1 is failing")
}

func run(dir string) error {
	app := filepath.Join(dir, "app")
	if err := snapshotapi.Write(app, map[string]string{"config.yaml": "port: 80\n"}); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	files := snapshotapi.NewFileService(map[string]string{"web": app})
	srv, client := snapshotapi.Serve(drift{Service: files, protected: "config.yaml"}, "web")
	defer srv.Close()
	first, err := client.Create(ctx)
	if err != nil {
		return err
	}
	if err := snapshotapi.Write(app, map[string]string{"config.yaml": "debug: true\n"}); err != nil {
		return err
	}
	if _, err := client.Diff(ctx, first.ID, ""); err != nil {
		return err
	}

	fakeSrv, fakeClient := snapshotapi.Serve(fake{}, "any")
	defer fakeSrv.Close()
	list, err := fakeClient.List(ctx)
	if err != nil {
		return err
	}
	slogger.Info("GET snapshots (fake)", slogger.String("id", list[0].ID), slogger.Int("files", list[0].Files))
	reply, err := fakeClient.Do(ctx, http.MethodPost, "/snapshots", nil)
	if err != nil {
		return err
	}
	snapshotapi.Log("POST snapshots (fake)", reply)
	return nil
}
