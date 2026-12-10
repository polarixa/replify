// Package main demonstrates Acquire and Release: a pooled wrapper in an HTTP handler, the same
// response as New produces, and the safe cases of Release (called twice, called on New).
//
// Run:      go run ./examples/43_pool_acquire_release
// Expected: two "response" log lines (New and Acquire) with the same body apart from the request
//
//	ID and time, then "release twice" and "release on New" with ok=true.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// viaNew builds the response the usual way: a new wrapper per request, collected by the GC.
func viaNew(rw http.ResponseWriter, _ *http.Request) {
	replify.New().OK().WithMessage("Success").WithBody(map[string]string{"id": "1"}).WriteJSON(rw)
}

// viaAcquire builds the same response from a pooled wrapper. defer Release gives the wrapper back
// once the response is written; the wrapper must not be used after that.
func viaAcquire(rw http.ResponseWriter, _ *http.Request) {
	w := replify.Acquire()
	defer w.Release()
	w.OK().WithMessage("Success").WithBody(map[string]string{"id": "1"}).WriteJSON(rw)
}

func main() {
	// Development logger: text formatter on stdout. Use slogger.NewJSONFormatter() in production.
	slogger.SetGlobalLogger(slogger.New(
		slogger.WithOutput(os.Stdout),
		slogger.WithLevel(slogger.DebugLevel),
	))
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run() error {
	mux := http.NewServeMux()
	mux.HandleFunc("/new", viaNew)
	mux.HandleFunc("/acquire", viaAcquire)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/new", "/acquire"} {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			return fmt.Errorf("get %s: %w", path, err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		slogger.Info("response",
			slogger.String("path", path),
			slogger.Int("status", resp.StatusCode),
			slogger.String("body", string(body)),
		)
	}

	// Release is safe to repeat: the second call finds the wrapper already released and does
	// nothing, so one wrapper can never sit in the pool twice.
	w := replify.Acquire()
	w.Release()
	w.Release()
	slogger.Info("release twice", slogger.Bool("ok", true))

	// A wrapper made by New is never recycled; Release does nothing and it stays usable.
	n := replify.New().OK().WithMessage("still here")
	n.Release()
	if n.Message() != "still here" {
		return fmt.Errorf("Release changed a wrapper made by New: %q", n.Message())
	}
	slogger.Info("release on New", slogger.Bool("ok", true))
	return nil
}
