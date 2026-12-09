// Package main demonstrates SSEWriter: Open writes the stream headers, Send writes one event and
// flushes, and wrapper.WriteSSE does both for a fixed list of events.
//
// Run:      go run ./examples/35_sse_writer
// Expected: the stream headers, the stream body, the same body from WriteSSE, and the options that
// add "Connection: keep-alive" and remove "X-Accel-Buffering".
//
// Notes: the status of a stream is always 200. Send before a successful Open reports
// ErrSSENotOpen. Opening an open stream is a no-op.
package main

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"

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

func tokenEvent(id, tok string) *replify.SSEEvent {
	return replify.NewSSEEvent().WithID(id).WithEvent("token").WithData(tok)
}

func headers(rec *httptest.ResponseRecorder) {
	for _, k := range []string{"Content-Type", "Cache-Control", "X-Accel-Buffering", "Connection"} {
		slogger.Info("header", slogger.String("name", k), slogger.String("value", rec.Header().Get(k)))
	}
}

func run() error {
	// 1. Open, then Send one event at a time.
	rec := httptest.NewRecorder()
	s := replify.New().OK().WithMessage("Streaming").SSE().WithEnvelope(replify.SSEEnvelopeNone)

	if res := s.Send(tokenEvent("1", "early")); res.IsError() {
		slogger.Warn("send before open", slogger.Bool("not_open", errors.Is(res.Cause(), replify.ErrSSENotOpen)))
	}
	if res := s.Open(rec); res.IsError() {
		return res.Cause()
	}
	for i, tok := range []string{"Hello", "World"} {
		if res := s.Send(tokenEvent(fmt.Sprint(i+1), tok)); res.IsError() {
			return res.Cause()
		}
	}
	slogger.Info("stream opened", slogger.Int("status", rec.Code))
	headers(rec)
	logFields("stream body", rec.Body.String())

	// 2. WriteSSE: open the stream and write all events in one call.
	rec2 := httptest.NewRecorder()
	res := replify.New().OK().WriteSSE(rec2, tokenEvent("1", "Hello"), nil, tokenEvent("2", "World")) // nil is skipped
	if res.IsError() {
		return res.Cause()
	}
	slogger.Info("WriteSSE done (envelope + events)", slogger.Int("bytes", rec2.Body.Len()), slogger.Int("status", rec2.Code))

	// 3. Options.
	rec3 := httptest.NewRecorder()
	opt := replify.New().OK().SSE().WithKeepAliveHeader().WithoutAccelBuffering().WithEnvelope(replify.SSEEnvelopeNone)
	if res := opt.Open(rec3); res.IsError() {
		return res.Cause()
	}
	slogger.Info("with options")
	headers(rec3)
	return nil
}

// logFields logs every field of raw SSE text as its own line. A value that is valid JSON is
// printed as-is by the text formatter, without quoting or escaping.
func logFields(title, raw string) {
	for _, line := range strings.Split(raw, "\n") {
		name, value, ok := strings.Cut(line, ": ")
		if !ok {
			continue
		}
		if name == "" {
			name = "comment"
		}
		slogger.Info("sse field", slogger.String("case", title), slogger.String("field", name), slogger.String("value", value))
	}
}
