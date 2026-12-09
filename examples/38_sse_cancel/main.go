// Package main demonstrates what happens to an SSE stream when the client leaves, and the
// non-generic SSEWriter.Stream form with a mapper that skips values.
//
// Run:      go run ./examples/38_sse_cancel
// Expected: a stream that ends with "context canceled" (status 499) after the client disconnects,
// then a stream of any values in which the mapper skips one.
//
// Notes: pass r.Context() to SSEStream so a disconnect stops the loop, and make the sender watch the
// same context so it never blocks on a send. SSEStream starts no goroutine of its own.
package main

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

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

// outcome is how a stream ended, as seen by the handler.
type outcome struct {
	code  int
	cause error
}

func run() error {
	ended := make(chan outcome, 1)

	// An endless stream: only a client disconnect can end it.
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ticks := make(chan int)
		go func() {
			for i := 1; ; i++ {
				select {
				case ticks <- i:
					time.Sleep(10 * time.Millisecond)
				case <-r.Context().Done():
					return
				}
			}
		}()
		res := replify.SSEStream(r.Context(), replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone), rw, ticks,
			func(i int) *replify.SSEEvent { return replify.NewSSEEvent().WithEvent("tick").WithData(i) })
		ended <- outcome{res.StatusCode(), res.Cause()}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			slogger.Warn("close response body", slogger.Err(err))
		}
	}()

	sc := bufio.NewScanner(resp.Body)
	for seen := 0; seen < 3 && sc.Scan(); {
		if sc.Text() != "" {
			slogger.Info("client got", slogger.String("line", sc.Text()))
			seen++
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	cancel() // the client leaves

	select {
	case e := <-ended:
		slogger.Warn("stream stopped", slogger.Int("status", e.code), slogger.Err(e.cause))
	case <-time.After(5 * time.Second):
		return errors.New("the stream did not stop after the client left")
	}

	// SSEWriter.Stream takes a channel of any values; a mapper that returns nil skips a value.
	vals := make(chan any, 3)
	vals <- "Hello"
	vals <- 42 // not a string: skipped by the mapper
	vals <- "World"
	close(vals)
	rec := httptest.NewRecorder()
	res := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone).Stream(context.Background(), rec, vals,
		func(v any) *replify.SSEEvent {
			if s, ok := v.(string); ok {
				return replify.NewSSEEvent().WithEvent("token").WithData(s)
			}
			return nil
		})
	if res.IsError() {
		return res.Cause()
	}
	slogger.Info("stream completed", slogger.Int("status", res.StatusCode()))
	logFields("stream body", rec.Body.String())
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
