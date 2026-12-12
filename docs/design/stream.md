# Design: streaming wrapper

|               |                                                                                                                              |
| ------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| **Status**    | Implemented in `stream.go`; this document records the behavior of replify v1.0.61 and the known deviations from its comments |
| **Date**      | 2026-12-12                                                                                                                   |
| **Version**   | Document v1.0, describes replify v1.0.61                                                                                     |
| **Audience**  | Maintainers of `stream.go`; users moving large bodies                                                                        |
| **Review**    | Not yet peer reviewed                                                                                                        |
| **Reference** | [API reference](../api/stream.md) · examples `21` to `32` · source `stream.go`, `type.go`, `constant.go`, `default.go`       |

## 1. Problem

A response body that is a file, an export or a download should move from a source to a destination in bounded memory, optionally compressed or rate limited, with progress, cancellation and a result in the standard replify response. `StreamingWrapper` provides this. It is a different feature from `wrapper.Stream()` (section 3.4) and from SSE.

## 2. Decisions

| #   | Decision                                                                                                      | Reason (as recorded in source, CHANGELOG and examples)                                                                                                                          |
| --- | ------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | Three strategies: `direct`, `buffered`, `chunked`.                                                            | `constant.go` comments: direct sends each piece as it arrives, buffered collects in an internal buffer and sends larger chunks, chunked divides data into chunks of a set size. |
| D2  | `WithStreaming` embeds the existing response wrapper and sets its message.                                    | The code copies the wrapper (`sw.wrapper = w`), so status, headers and debugging set before streaming are kept.                                                                 |
| D3  | Every setter and `Start` returns the response `*wrapper`, not the `*StreamingWrapper`.                        | `Start` documents "returns \*wrapper for consistency with replify API". The cost is that setters cannot be chained (example 21).                                                |
| D4  | An invalid setter value is rejected with 400 on the response wrapper and not applied.                         | Each setter checks its value and returns `WithStatusCode(400)` ... `BindCause()`; example 27 covers it.                                                                         |
| D5  | `Start` runs in the caller's goroutine, and refuses a second concurrent run with 409.                         | `Start` documents mutual exclusion through the `isStreaming` flag; the 409 message is "streaming already in progress".                                                          |
| D6  | A nil context passed to `Start` means the wrapper's own context.                                              | `Start` documents "If nil, uses sw.ctx". `Cancel` and `Close` cancel that context.                                                                                              |
| D7  | Per-chunk write and compression errors are recorded and the loop continues (`direct`, `chunked`, `buffered`). | `Start` documents that errors are accumulated and streaming continues "enabling partial success scenarios".                                                                     |
| D8  | A read error or a cancelled context ends the stream with 500, and the cause is wrapped with `%w`.             | `fmt.Errorf("read error: %w", err)` and `fmt.Errorf("streaming cancelled: %w", ctx.Err())`; example 26 and 27 check `errors.Is`.                                                |
| D9  | Progress and statistics are returned as copies, under the lock.                                               | `GetProgress` and `GetStats` copy the struct, so callers read a snapshot while a stream runs (example 24).                                                                      |
| D10 | Callback and hook run in their own goroutines, once per chunk.                                                | `updateProgress` calls `go sw.fireCallback(nil)` and `go sw.fireHook(...)`, so a slow callback never blocks the copy.                                                           |
| D11 | Each chunk is compressed on its own, as a complete gzip or flate stream.                                      | `compressChunk` creates a writer per chunk and closes it. A gzip result is therefore a series of members, which `gzip.Reader` reads as one stream (guide, case 1).              |
| D12 | The throttle sleeps after a chunk until `transferred / rate` seconds have passed.                             | Code in each strategy; example 25 checks the rate within 20 percent.                                                                                                            |
| D13 | `wrapper.Stream()` streams only the body.                                                                     | CHANGELOG v1.0.59: it used to stream the whole response, so a client saw the envelope twice.                                                                                    |

## 3. Design

### 3.1 Flow of `Start`

```mermaid
flowchart TD
    A[Start ctx] --> B{reader nil?}
    B -- yes --> E400[400 reader not set]
    B -- no --> C{already streaming?}
    C -- yes --> E409[409 in progress]
    C -- no --> D[isStreaming = true; ctx nil means own ctx]
    D --> F{IsReceiving?}
    F -- no --> G[streamDirect, streamBuffered or streamChunked]
    F -- yes --> H[streamReceive... same three strategies]
    G --> I{error returned?}
    H --> I
    I -- yes --> E500[500, error recorded]
    I -- no --> OK[200, percentage 100, debugging keys]
```

An unknown strategy produces an error inside the same switch, so it ends as 500 ("unknown streaming strategy").

### 3.2 One chunk (send direction)

```mermaid
sequenceDiagram
    participant R as Reader
    participant S as Strategy loop
    participant W as Writer
    participant C as Callback and hook
    S->>R: Read(buffer)
    R-->>S: n bytes
    S->>S: compress (if configured), checksum
    S->>W: Write(chunk data)
    S->>S: updateProgress (bytes, percentage, rate, stats)
    S-)C: go callback(nil), go hook
    S->>S: throttle sleep (if rate set)
```

The loop stops at `io.EOF`, on a read error, or when the context is done (checked before each read).

### 3.3 Strategies

| Strategy   | Goroutines                                 | Order of output | Notes                                                             |
| ---------- | ------------------------------------------ | --------------- | ----------------------------------------------------------------- |
| `direct`   | None (caller's)                            | In order        | A failed write or compression skips the chunk and continues.      |
| `chunked`  | None (caller's)                            | In order        | Same loop with a local chunk counter.                             |
| `buffered` | 1 reader and `MaxConcurrentChunks` workers | Not guaranteed  | Uses the buffer pool when one exists; workers write concurrently. |

### 3.4 `wrapper.Stream()` versus `StreamingWrapper`

| Aspect   | `wrapper.Stream()`                                                               | `StreamingWrapper`                      |
| -------- | -------------------------------------------------------------------------------- | --------------------------------------- |
| Shape    | Returns `<-chan []byte`                                                          | `Start` copies a reader to a writer     |
| Data     | The response body only: `[]byte` and `string` as is, others as one JSON encoding | Any reader                              |
| Chunking | Chunks of at most 1024 bytes                                                     | `ChunkSize` (64 KiB default)            |
| Extras   | None                                                                             | Compression, throttle, progress, cancel |

## 4. Known issues

The code is followed in this document. Each item below differs from a source comment, the CHANGELOG or what the name suggests. None is fixed by this documentation.

| #   | Observed (code and a run)                                                                                                                                                                                                                               | Comment or expectation                                                                           |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| K1  | With `direct` and `chunked`, a failing writer gives status 200, with `HasErrors()` true and `FailedChunks` counted (guide case 3).                                                                                                                      | The `Start` comment lists 500 for "streaming operation failed" and 200 only for success.         |
| K2  | `Cancel` has no effect when `Start` got a context; it cancels the wrapper's own context only (example 26).                                                                                                                                              | `Cancel` is documented as stopping streaming.                                                    |
| K3  | `ReadTimeout` and `WriteTimeout` are stored and never read by a strategy.                                                                                                                                                                               | The `WithReadTimeout` comment says a triggered timeout ends the stream and reaches the callback. |
| K4  | `StreamingCallback` is only ever called with a nil error.                                                                                                                                                                                               | Comments say errors reach the callback.                                                          |
| K5  | `CompressDeflate` falls to the default case and does not compress, yet `CompressedBytes` counts the bytes.                                                                                                                                              | The constant is documented as a compression algorithm.                                           |
| K6  | `TotalChunks` and `CurrentChunk`: 4 chunks give 3 with `direct`, 0 with `chunked`.                                                                                                                                                                      | The fields are documented as the number of chunks.                                               |
| K7  | A read error appears twice in `Errors()`.                                                                                                                                                                                                               | One error per failure would be expected.                                                         |
| K8  | `RetriedChunks`, `PeakBandwidth` and `AverageLatency` are never set.                                                                                                                                                                                    | Documented as statistics.                                                                        |
| K9  | `buffered` writes from several goroutines and updates progress and stats without ordering guarantees. `examples/README.md` records this as findings F1 and F2 and points to `docs/development/stream-refactor-plan.md`, which is not in the repository. | Output order is not guaranteed.                                                                  |
| K10 | Receiving compressed chunks does not re-frame the members, and a receive in which chunks fail to decompress can return 200 (`examples/README.md`, F5 and F11).                                                                                          | Receive mode is documented as the inverse of send.                                               |
| K11 | `WithBufferPooling` changes the flag only. The pool is created in `NewStreaming`, with the chunk size known at that time.                                                                                                                               | The comment describes enabling and disabling pooling.                                            |

The repository has no test file for `StreamingWrapper`; the evidence above is the code and the programs under `examples/21` to `32` and in the guide.

## 5. Consequences

- Check `HasErrors()` and `GetStats().FailedChunks` as well as the status code after `Start` (K1).
- Pass `nil` to `Start` to use `Cancel`; pass a context to use a deadline or request cancellation (K2). Both end with a 500 that wraps the context error.
- Use `StrategyDirect` when the order of the output matters (K9).
- Use `CompressGzip` or `CompressFlate`; a gzip result is a series of members (D11, K5).
- Do not read a callback's `progress` argument; count calls or read `GetProgress()` after `Start` (D10).
- `StreamingWrapper` bodies are not touched by the gzip response feature (CHANGELOG v1.0.61).

## 6. Operations

| Symptom                           | Check                                                                                |
| --------------------------------- | ------------------------------------------------------------------------------------ |
| 200 and a short destination       | A write failed (K1): `Errors()`, `FailedChunks`.                                     |
| Output chunks out of order        | The strategy is `buffered` (the default of `NewStreamConfig`). Set `StrategyDirect`. |
| `Cancel` does not stop the stream | `Start` was given a context (K2), or `Read` is blocked and has not returned.         |
| A stalled source hangs the stream | Timeouts are not enforced (K3). Pass a context with a deadline to `Start`.           |
| Compression ratio is 1            | `CompressDeflate` (K5), incompressible data, or no compression configured.           |
| Data race reported under `-race`  | Callback or hook read the live progress, or `StrategyBuffered` was used (D10, K9).   |
