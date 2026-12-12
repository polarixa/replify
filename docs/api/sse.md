# Server-Sent Events (SSE) API

Streaming of events to a client over one HTTP response, in the `text/event-stream` format.

**Source:** `sse.go` · **Examples:** `examples/33_sse_stream` to `examples/42_sse_notifications`

## Public symbols

### Events: `SSEEvent`

Build with `NewSSEEvent()`. Setters are nil-safe and chainable; getters return zero values on nil.

| Symbol                                    | Description                                                                                                                                                                                  |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NewSSEEvent() *SSEEvent`                 | Empty event                                                                                                                                                                                  |
| `WithID(id string)`                       | Event id; the client echoes it as `Last-Event-ID`. Must not contain CR, LF or NUL                                                                                                            |
| `WithEvent(name string)`                  | Event type; clients dispatch it under this name instead of `message`. Must not contain CR or LF                                                                                              |
| `WithData(v any)`                         | Payload: a string or `[]byte` is written as-is, `nil` writes no data field, anything else is JSON-encoded. Multi-line payloads are split on `\n`, `\r\n` and `\r` into one `data:` line each |
| `WithRetry(ms int)`                       | Client reconnection delay in ms. Zero or negative is ignored (no field written)                                                                                                              |
| `WithComment(text string)`                | A comment line (`:`), ignored by clients; use it for keep-alives. Multi-line text becomes one line each                                                                                      |
| `WithTransliteration()`                   | Opt in to 7-bit ASCII for event name, id, comment and string or `[]byte` data. JSON-encoded data and the envelope are not transliterated                                                     |
| `ID`, `Event`, `Data`, `Retry`, `Comment` | Getters                                                                                                                                                                                      |
| `Encode() ([]byte, *wrapper)`             | Renders the wire format ending with a blank line. Field order: comment, id, event, retry, data. Invalid UTF-8 becomes U+FFFD                                                                 |

An event must have at least one field. An empty data string is written as a single `data:` line, which clients do not dispatch.

### Writer: `SSEWriter`

| Symbol                                                                         | Description                                                                                                                                                                                                                 |
| ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `(*wrapper).SSE() *SSEWriter`                                                  | Streams on behalf of the wrapper: its status decides whether a stream may start, and its metadata headers are sent. Returns nil for an unavailable wrapper (a nil writer is safe: its methods return `ErrSSENotStreamable`) |
| `WithKeepAliveHeader()`                                                        | Also send `Connection: keep-alive` (off by default; forbidden in HTTP/2)                                                                                                                                                    |
| `WithoutAccelBuffering()`                                                      | Do not send `X-Accel-Buffering: no`                                                                                                                                                                                         |
| `WithEnvelope(mode SSEEnvelope)`                                               | How the replify envelope is carried; default `SSEEnvelopeInitial`                                                                                                                                                           |
| `WithWriteTimeout(d time.Duration)`                                            | Deadline applied before every event, via `http.ResponseController.SetWriteDeadline`. Unset: `Open` clears the server's `WriteTimeout` for this response. Writers without deadline support are ignored                       |
| `Open(rw) *wrapper`                                                            | Validates, sets headers, writes status 200 and flushes                                                                                                                                                                      |
| `Send(ev) *wrapper`                                                            | Encodes one event, writes it with a single `Write`, and flushes                                                                                                                                                             |
| `Stream(ctx, rw, ch <-chan any, mapper func(any) *SSEEvent) *wrapper`          | Non-generic stream from a channel                                                                                                                                                                                           |
| `SSEStream[T any](ctx, s, rw, ch <-chan T, mapper func(T) *SSEEvent) *wrapper` | Generic stream from a channel                                                                                                                                                                                               |
| `(*wrapper).WriteSSE(rw, events ...*SSEEvent) *wrapper`                        | One-shot: open, send each non-nil event, one flush per event                                                                                                                                                                |

### Envelope modes

| Constant                       | Behavior                                                                                                                                               |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `SSEEnvelopeInitial` (default) | The envelope (without `data`) is sent once as the first event, named `SSEEnvelopeEvent` (`"sse:initial:envelope"`), then raw payloads                  |
| `SSEEnvelopeNone`              | Raw payloads only; metadata still goes out as HTTP headers                                                                                             |
| `SSEEnvelopeEach`              | Every event's payload is wrapped in the full envelope as `data`, at one serialization per event. Events without data (comments, pings) are not wrapped |

### Errors

| Error                    | Meaning                                                                                                                   |
| ------------------------ | ------------------------------------------------------------------------------------------------------------------------- |
| `ErrSSEInvalidField`     | An event cannot be encoded safely: line break in name or id, NUL in id, nil event, or no fields                           |
| `ErrSSEFlushUnsupported` | The `ResponseWriter` (and anything it wraps through `Unwrap`) cannot flush. Returned by `Open` before anything is written |
| `ErrSSENotStreamable`    | The wrapper is not a successful response; the normal JSON response was written instead                                    |
| `ErrSSENotOpen`          | `Send` before `Open` succeeded                                                                                            |

## Open

Headers: `Content-Type: text/event-stream; charset=utf-8`, `Cache-Control: no-cache`, `X-Accel-Buffering: no` (unless disabled), optionally `Connection: keep-alive`, plus the wrapper's metadata headers. `Content-Length` is never set. The status is always 200 (EventSource accepts nothing else, and it cannot change after the headers are flushed). Opening an open stream is a no-op.

If the wrapper is not 2xx, or is 204, `Open` writes the normal replify JSON response instead and returns a wrapper carrying `ErrSSENotStreamable`.

### Returned wrapper

| Situation                | Result                                                            |
| ------------------------ | ----------------------------------------------------------------- |
| Stream open / event sent | 200                                                               |
| Not streamable           | Original status plus `ErrSSENotStreamable`; JSON response written |
| Writer cannot flush      | 415 plus `ErrSSEFlushUnsupported`; nothing written                |
| Invalid event            | 400 plus `ErrSSEInvalidField`; stream untouched                   |
| `Send` before `Open`     | 500 plus `ErrSSENotOpen`                                          |
| Write or flush failure   | 500 with the error (usually the client has gone)                  |

Inspect with `IsError` and `Cause`.

## Streaming from a channel

`SSEStream` and `Stream` open the stream if needed and forward every value as an event built by `mapper`, flushing after each. They run in the caller's goroutine and start none. A mapper returning nil skips the value. The sender closes the channel and should also watch `ctx`, so it never blocks on a send.

| Ends because                       | Result                                                                       |
| ---------------------------------- | ---------------------------------------------------------------------------- |
| Channel closed                     | 200                                                                          |
| `ctx` done (pass `r.Context()`)    | Wrapper carrying `ctx.Err()`: 499 for `context.Canceled`, 408 for a deadline |
| Stream cannot be opened            | The wrapper from `Open`                                                      |
| Event cannot be encoded or written | A wrapper carrying that error                                                |
| Nil channel or mapper              | 400                                                                          |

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

## Notes

- **Pooling:** an `SSEWriter` keeps its wrapper for the whole stream. Call `Release` only after the stream has ended; `AutoRelease` does not cover SSE. See [pool.md](pool.md).
- **Gzip:** SSE is never compressed; `WithGzip` has no effect on it. See [gzip.md](gzip.md).
- **Scrubber:** the envelope is serialized through the wrapper, so a scrubber applies to it. See [scrubber.md](scrubber.md).
