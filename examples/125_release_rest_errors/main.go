// Package main walks through the remaining failures of the deployment API and
// removes an old release. None of the responses holds a server path.
//
// Expected, in order: 401, 400 (version), 404, 404, 409 (release is served),
// 204, 404 (deleted), 404 (missing site file) and 400 (traversal).
//
// Run: go run ./examples/125_release_rest_errors
package main

import (
	"context"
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
	for _, version := range []string{"v1", "v2"} {
		if _, err := client.Publish(ctx, version, map[string]string{"index.html": "<h1>" + version + "</h1>"}); err != nil {
			return err
		}
	}
	if _, err := client.Activate(ctx, "v2", ""); err != nil {
		return err
	}
	anonymous := client
	anonymous.Token = "wrong"
	for _, r := range []struct {
		title, method, path string
		client              releaseapi.Client
	}{
		{"wrong token", "GET", "/v1/releases", anonymous},
		{"hidden version", "PUT", "/v1/releases/.staging-1", client},
		{"activate unknown", "POST", "/v1/releases/v9/activate", client},
		{"delete unknown", "DELETE", "/v1/releases/v9", client},
		{"delete active", "DELETE", "/v1/releases/v2", client},
		{"delete old", "DELETE", "/v1/releases/v1", client},
		{"activate deleted", "POST", "/v1/releases/v1/activate", client},
		{"missing file", "GET", "/site/nope.html", client},
		{"traversal", "GET", "/site/..%2F..%2Fcurrent", client},
	} {
		reply, err := r.client.Do(ctx, r.method, r.path, nil, nil)
		if err != nil {
			return err
		}
		releaseapi.Log(r.title, reply)
	}
	return nil
}
