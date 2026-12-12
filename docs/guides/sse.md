# Server-Sent Events (SSE)

> Stream events to a client over one HTTP response in the `text/event-stream` format, with one flush per event, cancellation when the client leaves, and an optional replify envelope.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

## Prerequisites

- Go 1.24 or later.
- Standard library only.
- A `http.ResponseWriter` that can flush (directly or through `Unwrap`). Otherwise `Open` returns `ErrSSEFlushUnsupported` before writing anything.

## Install

```bash
go mod init example
go get github.com/polarixa/replify
```

## Quickstart

Save as `main.go`, then run `go run .`:

```go
package main

import (
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func main() {
	rw := httptest.NewRecorder()

	s := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
	if res := s.Open(rw); res.IsError() {
		panic(res.Cause())
	}
	for _, tok := range []string{"Hello", "World"} {
		ev := replify.NewSSEEvent().WithEvent("token").WithData(tok)
		if res := s.Send(ev); res.IsError() {
			panic(res.Cause())
		}
	}

	fmt.Println("Content-Type:", rw.Header().Get("Content-Type"))
	fmt.Print(rw.Body.String())
}
```

Output:

```text
Content-Type: text/event-stream; charset=utf-8
event: token
data: Hello

event: token
data: World

```

## Usage

### Stream from a channel (recommended)

`SSEStream` opens the stream, forwards every value as an event, flushes after each one, and stops when the channel closes or the context is done. It runs in your goroutine and starts none.

```go
func handler(rw http.ResponseWriter, r *http.Request) {
	tokens := generate(r.Context()) // <-chan string, closed when done
	res := replify.SSEStream(r.Context(), replify.New().OK().SSE(), rw, tokens,
		func(tok string) *replify.SSEEvent {
			return replify.NewSSEEvent().WithEvent("token").WithData(tok)
		})
	_ = res // res.Cause() is context.Canceled when the client left
}
```

The sender closes the channel, and should also watch the context so it never blocks on a send. A mapper that returns nil skips the value.

### Send a fixed list of events

```go
replify.New().OK().WriteSSE(rw,
	replify.NewSSEEvent().WithEvent("token").WithID("msg-1").WithData("Hello").WithRetry(3000))
```

### Keep-alives

Use a comment. A client does not dispatch an event whose data is empty.

```go
s.Send(replify.NewSSEEvent().WithComment("keep-alive"))
```

## The replify envelope

| Mode                           | Behavior                                                                                  |
| ------------------------------ | ----------------------------------------------------------------------------------------- |
| `SSEEnvelopeInitial` (default) | The envelope is sent once, as the first event (`sse:initial:envelope`), then raw payloads |
| `SSEEnvelopeNone`              | Raw payloads only; metadata still goes out as HTTP headers                                |
| `SSEEnvelopeEach`              | Every event's payload is wrapped in the full envelope (one serialization per event)       |

## Options

| Method                    | Purpose                                                                                      |
| ------------------------- | -------------------------------------------------------------------------------------------- |
| `WithKeepAliveHeader()`   | Also send `Connection: keep-alive` (off by default; forbidden in HTTP/2)                     |
| `WithoutAccelBuffering()` | Do not send `X-Accel-Buffering: no`                                                          |
| `WithEnvelope(mode)`      | Envelope mode                                                                                |
| `WithWriteTimeout(d)`     | Deadline before every event. Unset: the server's `WriteTimeout` is cleared for this response |

## Behavior to know

- The status is always 200. A wrapper that is not 2xx, or is 204, gets the normal JSON response and `ErrSSENotStreamable`.
- An event name or id with a line break, an id with NUL, or an event with no fields is rejected with `ErrSSEInvalidField`.
- SSE is never compressed, even with `WithGzip()`.
- Release a pooled wrapper only after the stream ends.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (programs marked **race** were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. A token stream that stops when the client leaves (race)

The shape of an LLM chat endpoint. The client reads three tokens and cancels. The request context is cancelled, `SSEStream` returns with `context.Canceled`, and the producer goroutine exits because it watches the same context.

```go
// A token stream (the shape of an LLM chat endpoint). The client reads three tokens and leaves; the
// request context is cancelled, SSEStream stops, and the producer goroutine exits. Nothing leaks.
package main

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/polarixa/replify"
)

func main() {
	stopped := make(chan error, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		tokens := make(chan string)
		go func() { // the producer watches the request context, so it never blocks on a send
			defer close(tokens)
			for i := 0; ; i++ {
				select {
				case tokens <- fmt.Sprintf("tok-%d", i):
					time.Sleep(5 * time.Millisecond)
				case <-r.Context().Done():
					return
				}
			}
		}()

		res := replify.SSEStream(r.Context(), replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone), rw, tokens,
			func(tok string) *replify.SSEEvent {
				return replify.NewSSEEvent().WithEvent("token").WithData(tok)
			})
		stopped <- res.Cause() // context.Canceled when the client left
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}

	var got []string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() && len(got) < 3 {
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
			got = append(got, data)
		}
	}
	cancel() // the user closed the chat
	res.Body.Close()

	fmt.Println("client received:", got)
	select {
	case err := <-stopped:
		fmt.Println("server stopped because:", err)
	case <-time.After(3 * time.Second):
		fmt.Println("server did not stop")
	}
}
```

Output:

```text
client received: [tok-0 tok-1 tok-2]
server stopped because: context canceled
```

Take-away: pass `r.Context()` to `SSEStream`, and make the producer watch it too, so it never blocks on a send.

### 2. Job progress that resumes after a dropped connection (race)

Every event has an `id`. When the connection drops, a browser `EventSource` reconnects with `Last-Event-ID`, and the server continues after that id. `WithRetry` tells the client how long to wait before it reconnects.

```go
// Job progress with resume. Every event has an id; when the connection drops, the browser (EventSource)
// reconnects with Last-Event-ID, and the server continues after that id instead of starting over.
package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"

	"github.com/polarixa/replify"
)

var steps = []string{"queued", "fetching", "parsing", "indexing", "done"}

func progress(rw http.ResponseWriter, r *http.Request) {
	after, _ := strconv.Atoi(r.Header.Get("Last-Event-ID")) // 0 when the client is new

	s := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
	if res := s.Open(rw); res.IsError() {
		return
	}
	for i := after; i < len(steps); i++ {
		ev := replify.NewSSEEvent().WithID(strconv.Itoa(i + 1)).WithEvent("progress").WithData(steps[i])
		if i == after {
			ev.WithRetry(2000) // tell the client how long to wait before it reconnects
		}
		if res := s.Send(ev); res.IsError() {
			return // the client is gone
		}
	}
}

// read returns up to max events as "id:data" and stops reading after that, like a dropped connection.
func read(url, lastEventID string, max int) []string {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()

	var events []string
	var id, data string
	sc := bufio.NewScanner(res.Body)
	for sc.Scan() && len(events) < max {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "": // a blank line ends the event
			if data != "" {
				events = append(events, id+":"+data)
			}
			id, data = "", ""
		}
	}
	return events
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(progress))
	defer srv.Close()

	fmt.Println("first connection (drops after 2):", read(srv.URL, "", 2))
	fmt.Println("reconnect with Last-Event-ID 2:  ", read(srv.URL, "2", 10))
}
```

Output:

```text
first connection (drops after 2): [1:queued 2:fetching]
reconnect with Last-Event-ID 2:   [3:parsing 4:indexing 5:done]
```

Take-away: the server owns the resume logic; `SSEEvent.WithID` and the `Last-Event-ID` header are all the protocol needs.

### 3. Authentication in front of a stream (race)

A caller without a valid token gets no stream: `Open` sees a wrapper that is not 2xx and writes the normal replify JSON error (here 401) instead, so an ordinary HTTP client can read the reason.

```go
// Authentication in front of a stream. A caller without a valid token never gets a stream: Open writes the
// normal replify JSON error (401) instead, so an ordinary HTTP client can read the reason.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func notifications(rw http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer example-token" {
		// The wrapper is not a 2xx response, so no stream is started and the JSON error is written.
		replify.New().Unauthorized().WithMessage("a valid token is required").SSE().Open(rw)
		return
	}
	s := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
	if res := s.Open(rw); res.IsError() {
		return
	}
	s.Send(replify.NewSSEEvent().WithEvent("notice").WithData("welcome back"))
}

func call(url, token string) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	fmt.Printf("status=%d type=%q\n", res.StatusCode, res.Header.Get("Content-Type"))

	if strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if sc.Text() != "" {
				fmt.Println("  ", sc.Text())
			}
		}
		return
	}
	raw, _ := io.ReadAll(res.Body)
	var out struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &out)
	fmt.Println("   message:", out.Message)
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(notifications))
	defer srv.Close()

	call(srv.URL, "")
	call(srv.URL, "example-token")
}
```

Output:

```text
status=401 type="application/json; charset=utf-8"
   message: a valid token is required
status=200 type="text/event-stream; charset=utf-8"
   event: notice
   data: welcome back
```

Take-away: the error path needs no special code; build the error wrapper, call `SSE().Open(rw)`, and return.

## Troubleshooting

| Symptom                                          | Check                                                                                                     |
| ------------------------------------------------ | --------------------------------------------------------------------------------------------------------- |
| `Open` returns 415 with `ErrSSEFlushUnsupported` | A middleware wraps the writer without `Flush` or `Unwrap`.                                                |
| Events arrive in one burst                       | A proxy buffers the stream. Keep `X-Accel-Buffering` on, and check the proxy's buffering and compression. |
| The stream ends after a fixed time               | The server's `WriteTimeout` applies; leave `WithWriteTimeout` unset or set a fitting deadline.            |
| The client never receives an event               | The event has empty data; send a comment instead.                                                         |
| JSON is written instead of a stream              | The wrapper is not 2xx, or is 204.                                                                        |

## More

- [API reference](../api/sse.md) · [Design](../design/sse.md)
- Runnable examples: `examples/33_sse_stream` to `examples/42_sse_notifications`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
