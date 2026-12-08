// Package main demonstrates SSEEvent: the chainable builder and Encode, which produces the exact
// bytes of one Server-Sent Events message.
//
// Run:      go run ./examples/34_sse_event
// Expected: the encoded form of a full event, a JSON payload, a multi-line payload, a keep-alive
// comment, opt-in ASCII transliteration, and the ErrSSEInvalidField rejection of a line break.
//
// Notes: a string or []byte payload is written as-is, nil writes no data field and anything else
// is JSON-encoded. A line break in the event name or id is rejected instead of being emitted, so
// a value can never inject another field. A zero or negative retry is not written.
package main

import (
	"errors"
	"fmt"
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

func encode(title string, ev *replify.SSEEvent) error {
	b, res := ev.Encode()
	if res.IsError() {
		return fmt.Errorf("%s: %w", title, res.Cause())
	}
	logFields(title, string(b))
	return nil
}

func run() error {
	full := replify.NewSSEEvent().
		WithID("42").
		WithEvent("token").
		WithRetry(3000).
		WithData("Hello")
	if err := encode("all standard fields", full); err != nil {
		return err
	}
	slogger.Info("getters",
		slogger.String("id", full.ID()),
		slogger.String("event", full.Event()),
		slogger.Int("retry", full.Retry()),
		slogger.String("data", fmt.Sprint(full.Data())))

	if err := encode("JSON payload", replify.NewSSEEvent().WithEvent("token").
		WithData(map[string]string{"content": "Hello"})); err != nil {
		return err
	}
	if err := encode("multi-line payload", replify.NewSSEEvent().WithData("line one\nline two")); err != nil {
		return err
	}
	if err := encode("keep-alive comment", replify.NewSSEEvent().WithComment("ping")); err != nil {
		return err
	}
	if err := encode("transliteration (opt-in)", replify.NewSSEEvent().
		WithTransliteration().WithData("xin chào")); err != nil {
		return err
	}

	// A line break in the event name would let a caller inject another field: it is rejected.
	_, res := replify.NewSSEEvent().WithEvent("a\nb").WithData("x").Encode()
	slogger.Warn("invalid event name rejected",
		slogger.Int("status", res.StatusCode()),
		slogger.Bool("invalid_field", errors.Is(res.Cause(), replify.ErrSSEInvalidField)))
	return nil
}

// logFields logs every field of raw SSE text as its own line. A value that is valid JSON is
// printed as-is by the text formatter, without quoting or escaping.
func logFields(title, raw string) {
	for line := range strings.SplitSeq(raw, "\n") {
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
