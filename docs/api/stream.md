# Streaming API

Chunked copy from an `io.Reader` to an `io.Writer` with compression, throttling, progress and cancellation, reported through a replify response.

**Source:** `stream.go`, `type.go`, `constant.go`, `default.go` · **Examples:** `examples/21_stream_quickstart` to `32_stream_lifecycle`

`StreamingWrapper` is not `wrapper.Stream()` (a channel of the response body, see below) and not SSE (see [sse.md](sse.md)).

## Constructors

| Symbol                     | Signature                                                    | Description                                                                                                                                                                        |
| -------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `NewStreamConfig`          | `() *StreamConfig`                                           | Defaults: 64 KiB chunks, `StrategyBuffered`, `CompressNone`, buffer pool on, 4 concurrent chunks, 30 s read and write timeouts, no throttle.                                       |
| `NewStreaming`             | `(reader io.Reader, config *StreamConfig) *StreamingWrapper` | New wrapper with its own cancellable context. A nil config means the defaults. Creates a `BufferPool` (64 KiB chunk size at construction, 4 buffers) when `UseBufferPool` is true. |
| `NewBufferPool`            | `(bufferSize int64, poolSize int) *BufferPool`               | Pool of reusable byte buffers.                                                                                                                                                     |
| `(*wrapper).WithStreaming` | `(reader io.Reader, config *StreamConfig) *StreamingWrapper` | Streaming wrapper that embeds this response wrapper; sets its message to "Streaming mode enabled". A nil config means the defaults.                                                |
| `(*wrapper).AsStreaming`   | `(reader io.Reader) *StreamingWrapper`                       | `WithStreaming` with the default configuration.                                                                                                                                    |

## Configuration (`StreamConfig`)

| Field                 | Type                | Default    | Description                                                         |
| --------------------- | ------------------- | ---------- | ------------------------------------------------------------------- |
| `ChunkSize`           | `int64`             | 65536      | Bytes read per chunk.                                               |
| `IsReceiving`         | `bool`              | false      | Receive direction: decompress incoming data instead of compressing. |
| `Strategy`            | `StreamingStrategy` | `buffered` | `StrategyDirect`, `StrategyBuffered`, `StrategyChunked`.            |
| `Compression`         | `CompressionType`   | `none`     | `CompressNone`, `CompressGzip`, `CompressDeflate`, `CompressFlate`. |
| `UseBufferPool`       | `bool`              | true       | Buffer pooling, used by `StrategyBuffered` only.                    |
| `MaxConcurrentChunks` | `int`               | 4          | Worker goroutines and channel size of `StrategyBuffered`.           |
| `ReadTimeout`         | `time.Duration`     | 30 s       | Stored; not enforced.                                               |
| `WriteTimeout`        | `time.Duration`     | 30 s       | Stored; not enforced.                                               |
| `ThrottleRate`        | `int64`             | 0          | Bytes per second; 0 is unlimited.                                   |

`StreamConfig`, `StreamingStats` and `StreamProgress` have a `JSON() string` method.

## Setters (`*StreamingWrapper`)

Every setter returns the **response wrapper** (`*wrapper`), not the `*StreamingWrapper`, so setters cannot be chained. On a nil receiver each returns a 400 wrapper with the message "invalid streaming wrapper: nil reference provided.". A rejected value is not applied and sets the response wrapper to 400 with the message shown.

| Method                    | Signature                         | Rejects (400)                                                          |
| ------------------------- | --------------------------------- | ---------------------------------------------------------------------- |
| `WithReceiveMode`         | `(isReceiving bool)`              |                                                                        |
| `WithWriter`              | `(writer io.Writer)`              |                                                                        |
| `WithCallback`            | `(StreamingCallback)`             |                                                                        |
| `WithHook`                | `(StreamingHook)`                 |                                                                        |
| `WithTotalBytes`          | `(totalBytes int64)`              | Nothing; sets the progress `TotalBytes` and `TotalChunks` (rounded up) |
| `WithStreamingStrategy`   | `(StreamingStrategy)`             | Empty value                                                            |
| `WithCompressionType`     | `(CompressionType)`               | Empty value                                                            |
| `WithChunkSize`           | `(size int64)`                    | `size <= 0`                                                            |
| `WithThrottleRate`        | `(bytesPerSecond int64)`          | Negative value                                                         |
| `WithMaxConcurrentChunks` | `(count int)`                     | `count <= 0`                                                           |
| `WithBufferPooling`       | `(enabled bool)`                  |                                                                        |
| `WithReadTimeout`         | `(timeout int64)` in milliseconds | `timeout <= 0`                                                         |
| `WithWriteTimeout`        | `(timeout int64)` in milliseconds | `timeout <= 0`                                                         |

`WithBufferPooling` changes the flag only; the pool itself is created in `NewStreaming`.

Types: `StreamingCallback = func(progress *StreamProgress, err error)`, `StreamingHook = func(progress *StreamProgress, wrap *R)`.

## Lifecycle

| Method   | Signature                        | Description                                                                                                                               |
| -------- | -------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `Start`  | `(ctx context.Context) *wrapper` | Runs the stream in the calling goroutine and returns the response wrapper. A nil `ctx` means the wrapper's own context.                   |
| `Cancel` | `() *wrapper`                    | Cancels the wrapper's own context and sets the message "Streaming cancelled". Effective only for a stream started with `Start(nil)`.      |
| `Close`  | `() *wrapper`                    | Cancels the wrapper's context and closes the reader and the writer when they implement `io.Closer`. A close error sets the status to 500. |

### `Start` results

| Condition                                        | Status | Message                                                          |
| ------------------------------------------------ | ------ | ---------------------------------------------------------------- |
| Nil `*StreamingWrapper`                          | 400    | "invalid streaming wrapper: nil reference provided."             |
| Reader is nil                                    | 400    | "reader not set for streaming"                                   |
| Already streaming                                | 409    | "streaming already in progress"                                  |
| Unknown strategy                                 | 500    | "unknown streaming strategy: ..."                                |
| Context cancelled or deadline exceeded           | 500    | The error wraps `ctx.Err()`; `errors.Is` works on `Cause()`.     |
| Read error                                       | 500    | The error wraps the reader's error ("read error: ...").          |
| Write or compression error (`Direct`, `Chunked`) | 200    | Recorded in `Errors()` and `FailedChunks`; the stream continues. |
| Completed                                        | 200    | "Streaming completed successfully"                               |

On success the progress percentage is set to 100, and the debugging map gets `total_chunks`, `total_bytes`, `compressed_bytes`, `duration_ms`, `started_at_ms` and `completed_at_ms`.

## Observation

| Method                                | Signature            | Description                                                                                            |
| ------------------------------------- | -------------------- | ------------------------------------------------------------------------------------------------------ |
| `GetProgress`, `GetStreamingProgress` | `() *StreamProgress` | Copy of the progress. Safe while streaming.                                                            |
| `GetStats`, `GetStreamingStats`       | `() *StreamingStats` | Copy of the statistics; `CompressionRatio` is `CompressedBytes / TotalBytes`, or 1.0 when either is 0. |
| `Errors`                              | `() []error`         | Errors recorded so far.                                                                                |
| `HasErrors`                           | `() bool`            | Whether any error was recorded.                                                                        |
| `IsStreaming`                         | `() bool`            | True while `Start` runs.                                                                               |
| `GetWrapper`                          | `() *wrapper`        | The response wrapper.                                                                                  |
| `StreamingContext`                    | `() context.Context` | The wrapper's own context.                                                                             |

A read error is recorded twice in `Errors()` (once where it happens, once by `Start`).

## Data types

| Type             | Fields                                                                                                                                                                                                           |
| ---------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `StreamProgress` | `TotalBytes`, `TransferredBytes`, `Percentage`, `CurrentChunk`, `TotalChunks`, `ElapsedTime`, `EstimatedTimeRemaining`, `TransferRate`, `LastUpdate`                                                             |
| `StreamingStats` | `StartTime`, `EndTime`, `TotalBytes`, `CompressedBytes`, `CompressionRatio`, `AverageChunkSize`, `TotalChunks`, `FailedChunks`, `RetriedChunks`, `AverageLatency`, `PeakBandwidth`, `AverageBandwidth`, `Errors` |
| `BufferPool`     | `Get() []byte` (a new buffer when empty), `Put([]byte)` (nil ignored; discarded when full)                                                                                                                       |

`StreamChunk` and `StreamingMetadata` are declared in `type.go`; the stream does not return them.

## `wrapper.Stream()` is different

`(*wrapper).Stream() <-chan []byte` sends the response **body** in chunks of at most 1024 bytes and closes the channel. `[]byte` and `string` bodies are sent as they are, other values as one JSON encoding, an empty body gives a closed channel. It has no reader, writer, compression or progress. See CHANGELOG v1.0.59.

## Limits

- The gzip response feature does not compress a `StreamingWrapper`; see [gzip.md](gzip.md).
- `ReadTimeout` and `WriteTimeout` are stored only.
- `TotalChunks` and `CurrentChunk` are off by one with `StrategyDirect` (4 chunks report 3) and stay 0 with `StrategyChunked`.
- `CompressDeflate` is accepted but does not compress; `CompressedBytes` then counts the uncompressed bytes. Use `CompressFlate` or `CompressGzip`.
- `RetriedChunks`, `PeakBandwidth` and `AverageLatency` are never set by the stream.
- A `StreamingWrapper` is not safe to configure from several goroutines while it streams.
