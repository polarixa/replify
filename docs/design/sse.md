# Design: Server-Sent Events (SSE) streaming

|               |                                                                            |
| ------------- | -------------------------------------------------------------------------- |
| **Status**    | Accepted; released in v1.0.60 (2026-12-10)                                 |
| **Date**      | 2026-12-12                                                                 |
| **Version**   | Document v1.0, describes replify v1.0.61                                   |
| **Audience**  | Maintainers of `sse.go`; users streaming tokens, progress or notifications |
| **Review**    | Not yet peer reviewed                                                      |
| **Reference** | [API reference](../api/sse.md) · examples `33` to `42` · source `sse.go`   |

## 1. Problem

Streaming handlers (LLM tokens, job progress, notifications) need the `text/event-stream` format, one flush per event, correct headers, cancellation when the client leaves, and a way to carry the replify envelope. Hand-written loops get the wire format, the flushing or the shutdown wrong. The change is additive and uses only the standard library.

## 2. Decisions

| #   | Decision                                                                                                                                | Reason (as recorded in source and CHANGELOG)                                                                                                                                              |
| --- | --------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | The stream status is always 200.                                                                                                        | EventSource accepts nothing else, and the status cannot change after the headers are flushed. A non-2xx or 204 wrapper gets the normal JSON response instead, with `ErrSSENotStreamable`. |
| D2  | `Open` fails with `ErrSSEFlushUnsupported` before writing anything when the writer cannot flush.                                        | The handler can still answer with a normal response.                                                                                                                                      |
| D3  | Events are flushed one by one through `http.ResponseController`; `Encode` builds the whole event in one buffer so one `Write` sends it. | An event must not be split across writes, and `Unwrap` chains keep working.                                                                                                               |
| D4  | `X-Accel-Buffering: no` is sent by default.                                                                                             | Tells nginx not to buffer the stream.                                                                                                                                                     |
| D5  | `Connection: keep-alive` is opt-in.                                                                                                     | The header is connection-specific and forbidden in HTTP/2, where Go's server drops it; HTTP/1.1 connections are persistent anyway.                                                        |
| D6  | Unless `WithWriteTimeout` is set, `Open` clears the server's `WriteTimeout` for this response.                                          | A long-lived stream must not be cut off by the server's write deadline.                                                                                                                   |
| D7  | The envelope mode is `SSEEnvelopeInitial` by default (once, as the first event). `SSEEnvelopeNone` and `SSEEnvelopeEach` are opt-in.    | Keeps per-token overhead at zero while still delivering header, meta and debug. `Each` costs one envelope serialization per event.                                                        |
| D8  | An event name or id containing a line break, an id containing NUL, or an event with no fields is rejected with `ErrSSEInvalidField`.    | Prevents injecting another field or event into the stream.                                                                                                                                |
| D9  | `WithRetry` ignores zero and negative values.                                                                                           | The spec accepts only non-negative digits, and a zero delay would make clients reconnect in a tight loop.                                                                                 |
| D10 | Transliteration to ASCII is opt-in (`WithTransliteration`).                                                                             | The stream is UTF-8 and clients decode it fine.                                                                                                                                           |
| D11 | `SSEStream` and `Stream` run in the caller's goroutine and start none. They check the context again before every send.                  | Nothing can leak, and no event is sent after cancellation even when the channel and the context are ready together.                                                                       |
| D12 | Every SSE function reports its outcome as a `*wrapper` (`Encode` returns `([]byte, *wrapper)`).                                         | Matches the library's error style: the error and a matching status travel inside the wrapper.                                                                                             |
| D13 | Keep-alives use comments, not empty events.                                                                                             | A client does not dispatch an event whose data is empty.                                                                                                                                  |

## 3. Design

### 3.1 Stream lifecycle

```mermaid
sequenceDiagram
    participant H as Handler
    participant S as SSEWriter
    participant R as ResponseWriter
    participant C as Client
    H->>S: wrapper.SSE()
    H->>S: Open(rw)
    S->>S: wrapper 2xx and not 204? writer can flush?
    S->>R: headers, WriteHeader(200), Flush
    S->>R: envelope event (default mode)
    loop each value
        H->>S: Send(event)
        S->>R: Write(one buffer), Flush
        R-->>C: event
    end
    Note over H,S: stop on channel close, context done, or write error
```

### 3.2 Event wire format

Fields are written in the order comment, id, event, retry, data, and the event ends with a blank line. Multi-line values are split on `\n`, `\r\n` and `\r`, one `data:` line each. Invalid UTF-8 becomes U+FFFD.

### 3.3 Stopping

```mermaid
flowchart TD
    L[SSEStream loop] --> Q{context done?}
    Q -- yes --> E1[wrapper with ctx.Err: 499 canceled, 408 deadline]
    Q -- no --> M{channel closed?}
    M -- yes --> OK[wrapper 200]
    M -- no --> N[map value to event]
    N --> W{write or encode error?}
    W -- yes --> E2[wrapper with that error]
    W -- no --> L
```

## 4. Consequences

- The wrapper stays in use for the whole stream. Release it only after the stream ends; `AutoRelease` does not cover SSE.
- SSE is never compressed (see [gzip](gzip.md), D9).
- The envelope passes through the scrubber when one is attached (see [scrubber](scrubber.md)).
- Concurrent `Send` calls on one `SSEWriter` are serialized by its mutex.

## 5. Operations

| Symptom                                          | Check                                                                                                                  |
| ------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------- |
| `Open` returns 415 with `ErrSSEFlushUnsupported` | A middleware wraps the writer without `Flush` or `Unwrap`.                                                             |
| Events arrive in one burst                       | A proxy buffers the stream; keep `X-Accel-Buffering` on, and check the proxy's own buffering and compression settings. |
| The stream ends after a fixed time               | The server's `WriteTimeout` applies; leave `WithWriteTimeout` unset, or set a deadline that fits.                      |
| The client never receives an event               | The event has empty data; send a comment for keep-alives.                                                              |
| `Open` writes JSON instead of a stream           | The wrapper is not 2xx, or is 204: `ErrSSENotStreamable`.                                                              |
