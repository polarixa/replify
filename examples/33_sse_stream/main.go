// Package main demonstrates Server-Sent Events with replify: a handler that streams tokens from a
// channel, and a small client that reads the stream.
//
// Run:      go run ./examples/33_sse_stream
// Expected: slogger lines ("<time> INFO  <message> key=value ...") for the response status and content
// type, the initial "replify" envelope event (event: sse:initial:envelope), four "token" events and
// "stream closed". The timestamps and the envelope's request_id differ on every run.
//
// Notes: pass r.Context() to SSEStream so that a client disconnect stops the stream, and close the
// channel from the sender when it is done. A non-2xx wrapper never starts a stream; the normal replify
// JSON response is written instead.
package main

import (
	"bufio"
	"net/http"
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
	srv := httptest.NewServer(http.HandlerFunc(handler))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	slogger.Info("response received",
		slogger.Int("status", resp.StatusCode),
		slogger.String("content_type", resp.Header.Get("Content-Type")))

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		// Split "data: {...}" into the SSE field and its value: a value that is valid JSON is
		// printed as-is by the text formatter, without quoting or escaping.
		if name, value, ok := strings.Cut(sc.Text(), ": "); ok {
			slogger.Info("sse field", slogger.String("field", name), slogger.String("value", value))
		}
	}
	slogger.Info("stream closed")
	return sc.Err()
}

func handler(rw http.ResponseWriter, r *http.Request) {
	tokens := make(chan string)
	go func() {
		defer close(tokens)
		for t := range strings.FieldsSeq("Hello from replify SSE") {
			select {
			case tokens <- t:
			case <-r.Context().Done(): // the client left: stop producing
				return
			}
		}
	}()

	// The default envelope mode sends the replify envelope once, as the first event.
	stream := replify.New().OK().WithMessage("Streaming AI response").SSE()
	res := replify.SSEStream(r.Context(), stream, rw, tokens, func(tok string) *replify.SSEEvent {
		return replify.NewSSEEvent().WithEvent("token").WithData(map[string]string{"content": tok})
	})
	if res.IsError() { // for example context.Canceled (499) when the client left
		slogger.Warn("stream ended", slogger.Err(res.Cause()))
	}
}
