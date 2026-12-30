// Package main switches releases 100 times while clients keep loading the
// site. On Unix every request is answered, by the old release or by the new
// one. On Windows the switch is not atomic, so some requests may get 503.
//
// It needs symbolic links, which Windows may not allow.
//
// Expected on Linux and macOS: 100 switches and 0 failed requests. The number
// of requests varies.
//
// Run: go run -race ./examples/123_release_rest_zero_downtime
package main

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync"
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

const (
	readers  = 4
	switches = 100
)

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
	if _, err := client.Activate(ctx, "v1", ""); err != nil {
		return err
	}

	var (
		wg               sync.WaitGroup
		requests, failed atomic.Int64
		done             = make(chan struct{})
		errs             = make([]error, readers)
	)
	for i := range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
				}
				reply, err := client.Site(ctx, "")
				if err != nil {
					errs[i] = err
					return
				}
				requests.Add(1)
				body := string(reply.Body)
				if reply.Status != http.StatusOK || (body != "<h1>v1</h1>" && body != "<h1>v2</h1>") {
					failed.Add(1)
				}
			}
		}()
	}
	var switchErr error
	for i := range switches {
		if _, switchErr = client.Activate(ctx, []string{"v2", "v1"}[i%2], ""); switchErr != nil {
			break
		}
	}
	close(done)
	wg.Wait()
	if err := errors.Join(append(errs, switchErr)...); err != nil {
		return err
	}
	slogger.Info("done", slogger.Int("switches", switches), slogger.Int64("requests", requests.Load()),
		slogger.Int64("failed", failed.Load()))
	if failed.Load() > 0 && runtime.GOOS != "windows" {
		return errors.New("a request saw a half switched site")
	}
	return nil
}
