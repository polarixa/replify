// Package main demonstrates the three ways SSE carries the replify envelope: SSEEnvelopeInitial
// (the default), SSEEnvelopeNone and SSEEnvelopeEach.
//
// Run:      go run ./examples/36_sse_envelope
// Expected: for each mode, how many envelope events the stream has and how the token events look.
//
// Notes: Initial sends the envelope once, as the first event named replify.SSEEnvelopeEvent, then raw
// payloads (the cheapest for token streaming). None sends raw payloads only. Each wraps every
// event that has data in the envelope, with the payload as its "data".
package main

import (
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

func run() error {
	modes := []struct {
		name string
		mode replify.SSEEnvelope
	}{
		{"SSEEnvelopeInitial", replify.SSEEnvelopeInitial},
		{"SSEEnvelopeNone", replify.SSEEnvelopeNone},
		{"SSEEnvelopeEach", replify.SSEEnvelopeEach},
	}
	for _, m := range modes {
		rec := httptest.NewRecorder()
		s := replify.New().OK().WithMessage("Streaming AI response").SSE().WithEnvelope(m.mode)
		res := s.Open(rec)
		if res.IsError() {
			return res.Cause()
		}
		for _, tok := range []string{"Hello", "World"} {
			if res := s.Send(replify.NewSSEEvent().WithEvent("token").WithData(tok)); res.IsError() {
				return res.Cause()
			}
		}
		if res := s.Send(replify.NewSSEEvent().WithComment("ping")); res.IsError() { // no data: never wrapped
			return res.Cause()
		}
		body := rec.Body.String()
		slogger.Info("envelope mode",
			slogger.String("mode", m.name),
			slogger.Int("envelope_events", strings.Count(body, "event: "+replify.SSEEnvelopeEvent)),
			slogger.Int("wrapped_events", strings.Count(body, "event: token\ndata: {")))
		for _, block := range strings.Split(strings.TrimSpace(body), "\n\n") {
			if strings.HasPrefix(block, "event: token") {
				logFields(m.name, block)
				break
			}
		}
	}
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
