// Package main demonstrates AutoRelease: the Write method releases the wrapper and returns a
// small detached result with the outcome, for success, an error response and a failed write.
// It also shows that AutoRelease does nothing on a wrapper made by New.
//
// Run:      go run ./examples/44_pool_autorelease
// Expected: "success" (is_error=false) and "not found" (404, is_error=true) log lines, a "write
// failed" line with the error, then keeps_body=true for New and false for Acquire.
package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// brokenWriter is a ResponseWriter whose body write always fails, like a client that went away.
type brokenWriter struct{ h http.Header }

func (b *brokenWriter) Header() http.Header       { return b.h }
func (b *brokenWriter) WriteHeader(int)           {}
func (b *brokenWriter) Write([]byte) (int, error) { return 0, errors.New("client gone") }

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
	// Success: one chain, no defer. The wrapper is released when Write returns, so check the
	// returned result instead of the wrapper you wrote.
	rec := httptest.NewRecorder()
	res := replify.Acquire().OK().WithMessage("Success").WithBody("hello").AutoRelease().Write(rec)
	slogger.Info("success",
		slogger.Int("recorded", rec.Code),
		slogger.Int("status", res.StatusCode()),
		slogger.Bool("is_error", res.IsError()),
		slogger.String("message", res.Message()),
	)

	// Error response: the result carries the error, readable with IsError and Cause.
	rec = httptest.NewRecorder()
	res = replify.Acquire().NotFound().WithError("user not found").AutoRelease().Write(rec)
	slogger.Info("not found",
		slogger.Int("recorded", rec.Code),
		slogger.Int("status", res.StatusCode()),
		slogger.Bool("is_error", res.IsError()),
		slogger.Err(res.Cause()),
	)

	// Failed write: the wrapper is still released, and the failure shows on the result.
	res = replify.Acquire().OK().WithBody("x").AutoRelease().Write(&brokenWriter{h: http.Header{}})
	slogger.Info("write failed", slogger.Bool("is_error", res.IsError()), slogger.Err(res.Cause()))

	// New: AutoRelease does nothing, so Write returns the wrapper itself and the body is kept.
	// Acquire: the result is detached and carries the outcome only, so the body is gone.
	rec = httptest.NewRecorder()
	kept := replify.New().OK().WithBody("data").AutoRelease().Write(rec)
	slogger.Info("New", slogger.Bool("keeps_body", kept.Body() != nil))
	rec = httptest.NewRecorder()
	dropped := replify.Acquire().OK().WithBody("data").AutoRelease().Write(rec)
	slogger.Info("Acquire", slogger.Bool("keeps_body", dropped.Body() != nil))
	return nil
}
