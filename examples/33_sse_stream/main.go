// Package main demonstrates Server-Sent Events with replify: a handler that streams tokens from a
// channel, and a small client that reads the stream.
//
// Run:      go run ./examples/33_sse_stream
// Expected: the initial "replify" envelope event, then four "token" events, then "stream closed".
//
// Notes: pass r.Context() to SSEStream so that a client disconnect stops the stream, and close the
// channel from the sender when it is done. A non-2xx wrapper never starts a stream; the normal replify
// JSON response is written instead.
package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/polarixa/replify"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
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
	fmt.Println("status:", resp.StatusCode, "content-type:", resp.Header.Get("Content-Type"))

	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		if line := sc.Text(); line != "" {
			fmt.Println(line)
		}
	}
	fmt.Println("stream closed")
	return sc.Err()
}

func handler(rw http.ResponseWriter, r *http.Request) {
	tokens := make(chan string)
	go func() {
		defer close(tokens)
		for _, t := range strings.Fields("Hello from replify SSE") {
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
		fmt.Fprintln(os.Stderr, "stream ended:", res.Cause())
	}
}
