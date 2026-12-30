// Package main rolls back a bad release and uses If-Match so that two
// deployers do not overwrite each other: activate only if the current release
// is still the one that was looked at.
//
// Expected: v1, v2, a rollback to v1, 412 for a deploy that still expects v2,
// 200 for one that expects v1, and 409 when there is nothing left to go back to.
//
// Run: go run ./examples/122_release_rest_rollback
package main

import (
	"context"
	"net/http"
	"time"

	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/examples/internal/releaseapi"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := exutil.InTempDir(run); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run(dir string) error {
	svc, err := releaseapi.NewFileService(dir)
	if err != nil {
		return err
	}
	srv, client := releaseapi.Serve(svc)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, version := range []string{"v1", "v2", "v3"} {
		if _, err := client.Publish(ctx, version, map[string]string{"index.html": "<h1>" + version + "</h1>"}); err != nil {
			return err
		}
	}

	show := func(title string, reply releaseapi.Reply, err error) error {
		if err == nil {
			releaseapi.Log(title, reply)
		}
		return err
	}
	rollback := func() (releaseapi.Reply, error) {
		return client.Do(ctx, http.MethodPost, "/v1/rollback", nil, nil)
	}
	reply, err := client.Activate(ctx, "v1", "")
	if err := show("activate v1", reply, err); err != nil {
		return err
	}
	reply, err = client.Activate(ctx, "v2", "v1")
	if err := show("activate v2", reply, err); err != nil {
		return err
	}
	reply, err = rollback()
	if err := show("v2 is broken: rollback", reply, err); err != nil {
		return err
	}
	reply, err = client.Activate(ctx, "v3", "v2")
	if err := show("second deployer, stale", reply, err); err != nil {
		return err
	}
	reply, err = client.Activate(ctx, "v3", "v1")
	if err := show("second deployer, retried", reply, err); err != nil {
		return err
	}
	for range 2 {
		reply, err = rollback()
		if err := show("rollback", reply, err); err != nil {
			return err
		}
	}
	return nil
}
