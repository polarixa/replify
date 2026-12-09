// Package main demonstrates the SSE failure paths and how to tell them apart with errors.Is and
// the status code of the returned wrapper.
//
// Run:      go run ./examples/37_sse_errors
// Expected: one line per case with the status code and the matched sentinel error.
//
// Notes: Open never starts a stream for a non-2xx (or 204) wrapper: it writes the normal replify
// JSON response instead. A writer that cannot flush is rejected before anything is written, so the
// handler can still answer normally. A nil SSEWriter is safe to use.
package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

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

// noFlush is a ResponseWriter without Flush, like some middleware wrappers.
type noFlush struct{ h http.Header }

func (n noFlush) Header() http.Header         { return n.h }
func (n noFlush) Write(b []byte) (int, error) { return len(b), nil }
func (n noFlush) WriteHeader(int)             {}

func report(title string, res interface {
	StatusCode() int
	Cause() error
}, sentinel error) {
	slogger.Info("failure path",
		slogger.String("case", title),
		slogger.Int("status", res.StatusCode()),
		slogger.Bool("matches", errors.Is(res.Cause(), sentinel)))
}

func run() error {
	// 1. A failed wrapper: JSON is written, no stream is started.
	rec := httptest.NewRecorder()
	res := replify.New().WithStatusCode(http.StatusNotFound).WithMessage("no such job").SSE().Open(rec)
	report("non-2xx wrapper", res, replify.ErrSSENotStreamable)
	slogger.Info("response written instead",
		slogger.Int("status", rec.Code),
		slogger.String("content_type", rec.Header().Get("Content-Type")))

	// 2. A writer that cannot flush.
	res = replify.New().OK().SSE().Open(noFlush{h: http.Header{}})
	report("writer cannot flush", res, replify.ErrSSEFlushUnsupported)

	// 3. A nil SSEWriter is safe to use.
	var nilWriter *replify.SSEWriter
	res = nilWriter.Open(httptest.NewRecorder())
	report("nil SSEWriter", res, replify.ErrSSENotStreamable)

	// 4. Send before Open.
	res = replify.New().OK().SSE().Send(replify.NewSSEEvent().WithData("x"))
	report("send before open", res, replify.ErrSSENotOpen)

	// 5. An event that cannot be encoded stops the stream.
	s := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
	if res := s.Open(httptest.NewRecorder()); res.IsError() {
		return res.Cause()
	}
	res = s.Send(replify.NewSSEEvent().WithID("a\nb").WithData("x"))
	report("invalid event id", res, replify.ErrSSEInvalidField)

	// 6. SSEStream argument and context checks.
	mapper := func(string) *replify.SSEEvent { return replify.NewSSEEvent().WithData("x") }
	res = replify.SSEStream(context.Background(), replify.New().OK().SSE(), httptest.NewRecorder(), nil, mapper)
	slogger.Info("failure path", slogger.String("case", "nil channel"), slogger.Int("status", res.StatusCode()))

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec = httptest.NewRecorder()
	res = replify.SSEStream(ctx, replify.New().OK().SSE(), rec, make(chan string), mapper)
	report("context already cancelled", res, context.Canceled)
	slogger.Info("nothing written", slogger.Int("bytes", rec.Body.Len()))
	return nil
}
