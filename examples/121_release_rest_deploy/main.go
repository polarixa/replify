// Package main deploys a static site through a REST API: upload a zip,
// activate it, then upload and activate the next version. Uploading does not
// change what is served. The server, the Service interface behind it and the
// client are in examples/internal/releaseapi. It runs in-process.
//
// It needs symbolic links, which Windows may not allow.
//
// Expected: 503 before the first activation, then v1, still v1 after uploading
// v2, then v2, and a list with v2 active.
//
// Run: go run ./examples/121_release_rest_deploy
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

	site := func(title string) error {
		reply, err := client.Site(ctx, "")
		if err != nil {
			return err
		}
		if reply.Status == http.StatusOK {
			slogger.Info(title, slogger.Int("status", reply.Status), slogger.String("body", string(reply.Body)))
		} else {
			releaseapi.Log(title, reply)
		}
		return nil
	}
	if err := site("before any deploy"); err != nil {
		return err
	}
	for _, version := range []string{"v1", "v2"} {
		reply, err := client.Publish(ctx, version, map[string]string{"index.html": "<h1>" + version + "</h1>"})
		if err != nil {
			return err
		}
		releaseapi.Log("PUT release", reply)
		if err := site("uploaded, not active"); err != nil {
			return err
		}
		if reply, err = client.Activate(ctx, version, ""); err != nil {
			return err
		}
		releaseapi.Log("POST activate", reply)
		if err := site("after activate"); err != nil {
			return err
		}
	}
	reply, err := client.Do(ctx, http.MethodGet, "/v1/releases", nil, nil)
	if err != nil {
		return err
	}
	releaseapi.Log("GET releases", reply)
	return nil
}
