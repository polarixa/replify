// Package main shows what the Service interface gives: a decorator adds a smoke
// test and a deploy freeze without touching the handlers or the storage, and a
// fake implementation tests the HTTP layer without files or links.
//
// Expected: 422 for a release without index.html, 200 for a good one, 423
// during the freeze, then from the fake 200 and 500 "internal error", whose
// details stay in the server log.
//
// Run: go run ./examples/126_release_service_interface
package main

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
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

// guard checks a release before it goes live. The embedded Service provides the
// other methods.
type guard struct {
	releaseapi.Service
	frozen atomic.Bool
}

func (g *guard) Activate(ctx context.Context, version, expect string) (releaseapi.Deployment, error) {
	if g.frozen.Load() {
		return releaseapi.Deployment{}, &releaseapi.Error{Status: http.StatusLocked, Message: "deploys are frozen"}
	}
	if _, err := g.File(ctx, version, "index.html"); err != nil {
		slogger.Warn("smoke test failed", slogger.String("version", version))
		return releaseapi.Deployment{}, &releaseapi.Error{
			Status: http.StatusUnprocessableEntity, Message: "release has no index.html"}
	}
	return g.Service.Activate(ctx, version, expect)
}

// fake implements only what the test calls.
type fake struct{ releaseapi.Service }

func (fake) List(context.Context) ([]releaseapi.Release, error) {
	return []releaseapi.Release{{Version: "fixed", Active: true}}, nil
}

func (fake) Rollback(context.Context) (releaseapi.Deployment, error) {
	return releaseapi.Deployment{}, errors.New("load balancer 10.0.0.7 is unreachable")
}

func run(dir string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	files, err := releaseapi.NewFileService(dir)
	if err != nil {
		return err
	}
	guarded := &guard{Service: files}
	srv, client := releaseapi.Serve(guarded)
	defer srv.Close()
	for version, name := range map[string]string{"empty": "readme.txt", "good": "index.html"} {
		if _, err := client.Publish(ctx, version, map[string]string{name: "hello"}); err != nil {
			return err
		}
	}
	for _, step := range []struct {
		title, version string
		frozen         bool
	}{{"no index.html", "empty", false}, {"good release", "good", false}, {"during a freeze", "good", true}} {
		guarded.frozen.Store(step.frozen)
		reply, err := client.Activate(ctx, step.version, "")
		if err != nil {
			return err
		}
		releaseapi.Log(step.title, reply)
	}

	fakeSrv, fakeClient := releaseapi.Serve(fake{})
	defer fakeSrv.Close()
	for _, r := range [][2]string{{"GET", "/v1/releases"}, {"POST", "/v1/rollback"}} {
		reply, err := fakeClient.Do(ctx, r[0], r[1], nil, nil)
		if err != nil {
			return err
		}
		releaseapi.Log(r[0]+" (fake)", reply)
	}
	return nil
}
