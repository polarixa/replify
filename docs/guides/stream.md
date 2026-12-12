# Streaming

> Copy data from an `io.Reader` to an `io.Writer` in chunks, with optional compression, throttling, progress reporting and cancellation, and get the result back as a replify response.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

`StreamingWrapper` is for moving a large body (a file, an export, a download) without holding it in memory. It is not the same as `wrapper.Stream()`, which returns a channel of the response _body_ in chunks, and it is not Server-Sent Events (see [sse.md](sse.md)).

## Prerequisites

- Go 1.24 or later.
- Standard library only.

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
	"bytes"
	"context"
	"fmt"

	"github.com/polarixa/replify"
)

func main() {
	data := bytes.Repeat([]byte("replify "), 8192) // 64 KiB

	// Configure through StreamConfig: the setters on a StreamingWrapper return the
	// response wrapper, so they cannot be chained.
	cfg := replify.NewStreamConfig()
	cfg.Strategy = replify.StrategyDirect
	cfg.ChunkSize = 16 << 10

	var out bytes.Buffer
	sw := replify.New().WithStreaming(bytes.NewReader(data), cfg)
	sw.WithWriter(&out)

	w := sw.Start(context.Background())

	fmt.Println("status:", w.StatusCode())
	fmt.Println("total_bytes:", sw.GetStats().TotalBytes)
	fmt.Println("percentage:", sw.GetProgress().Percentage)
	fmt.Println("identical:", bytes.Equal(out.Bytes(), data))
}
```

Output:

```text
status: 200
total_bytes: 65536
percentage: 100
identical: true
```

## Usage

### Build, configure, start

```go
cfg := replify.NewStreamConfig() // 64 KiB chunks, buffered, no compression, pool on
cfg.Strategy = replify.StrategyChunked
cfg.Compression = replify.CompressGzip

sw := replify.New().WithStreaming(src, cfg) // src is an io.Reader; a nil cfg means the defaults
sw.WithWriter(dst)                          // io.Writer
sw.WithTotalBytes(size)                     // optional: enables Percentage

w := sw.Start(ctx) // blocks until the stream ends; returns the response wrapper
```

`Start` runs in the calling goroutine and returns when the copy is over. The returned wrapper has status 200 on success and 500 on a stream error; 400 for a missing reader and 409 if the same wrapper is already streaming.

### Strategies

| Strategy                                          | Behavior                                                                             |
| ------------------------------------------------- | ------------------------------------------------------------------------------------ |
| `StrategyDirect`                                  | Reads and writes each chunk in the calling goroutine, in order.                      |
| `StrategyChunked`                                 | The same loop, with its own chunk numbering.                                         |
| `StrategyBuffered` (default of `NewStreamConfig`) | One reader goroutine and `MaxConcurrentChunks` worker goroutines write concurrently. |

The guide programs use `StrategyDirect` or `StrategyChunked`; see "Behavior to know" before choosing `StrategyBuffered`.

### Observe

```go
sw.GetProgress()   // snapshot: TransferredBytes, Percentage (needs WithTotalBytes), TransferRate
sw.GetStats()      // snapshot: TotalBytes, CompressedBytes, CompressionRatio, FailedChunks, Errors
sw.HasErrors(); sw.Errors()
sw.IsStreaming()
```

`WithCallback` and `WithHook` are called once per chunk.

## Behavior to know

- **Setters on a `StreamingWrapper` return the response wrapper, not the `StreamingWrapper`.** They cannot be chained. Set options in a `StreamConfig` before `WithStreaming`, or call the setters as separate statements.
- **A setter that rejects its value changes the shared response wrapper to 400.** `WithChunkSize(0)`, a negative throttle, an empty compression or strategy, and a non-positive timeout or concurrency all do this, and the rejected value is not applied.
- **Check more than the status.** A write error to the destination is recorded in `Errors()` and `FailedChunks`, but with `StrategyDirect` and `StrategyChunked` the status is still 200. A read error returns 500.
- **`Cancel` needs `Start(nil)`.** `Cancel` cancels the wrapper's own context, which `Start` uses only when it is given nil. With your own context, cancel that context. A `Read` that blocks is not interrupted until it returns.
- **`CompressDeflate` does not compress.** Use `CompressFlate` or `CompressGzip`. Each chunk is compressed on its own, so a gzip result is a series of gzip members.
- **Receiving compressed data is not supported end to end.** Receive mode (`WithReceiveMode(true)`) round-trips uncompressed data; compressed chunks are not re-framed.
- **Callbacks and hooks get the live progress object** from their own goroutines, which can still run after `Start` returns. Count calls, or read `GetProgress()` after `Start`; do not read the fields in the callback.
- **`TotalChunks` and `CurrentChunk` are unreliable.** For 4 chunks with `StrategyDirect` they report 3; with `StrategyChunked` they report 0. Use `TotalBytes` and `Percentage`.
- **`WithReadTimeout` and `WithWriteTimeout` store milliseconds but are not enforced.** Use a context deadline.
- **`StrategyBuffered` writes from several goroutines**, so output order is not guaranteed and the destination must tolerate concurrent `Write` calls. Prefer `StrategyDirect` when order matters.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (all programs were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. A nightly backup compressed while it is copied (race)

A job copies a 20,000-row JSON-lines export to a backup file and compresses it on the way, with gzip, in 32 KiB chunks. `WithTotalBytes` gives the percentage. Each chunk is compressed on its own, so the backup is a series of gzip members, which `gzip.Reader` reads as one stream; the program restores it and compares the SHA-256 checksum with the source.

```go
// A nightly backup: compress a large export with gzip while it is copied, and prove the
// result restores byte for byte.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"io"

	"github.com/polarixa/replify"
)

// export builds a compressible, deterministic JSON-lines export.
func export(rows int) []byte {
	var b bytes.Buffer
	for i := 0; i < rows; i++ {
		fmt.Fprintf(&b, `{"id":%d,"name":"user-%d","plan":"pro","active":true}`+"\n", i, i%100)
	}
	return b.Bytes()
}

func main() {
	src := export(20000)
	sum := sha256.Sum256(src)

	cfg := replify.NewStreamConfig()
	cfg.Strategy = replify.StrategyChunked
	cfg.Compression = replify.CompressGzip
	cfg.ChunkSize = 32 << 10

	var backup bytes.Buffer // stands in for the backup file
	sw := replify.New().WithStreaming(bytes.NewReader(src), cfg)
	sw.WithWriter(&backup)
	sw.WithTotalBytes(int64(len(src)))

	w := sw.Start(context.Background())
	stats := sw.GetStats()

	fmt.Println("status:", w.StatusCode())
	fmt.Println("percentage:", sw.GetProgress().Percentage)
	fmt.Println("source_bytes_counted:", stats.TotalBytes == int64(len(src)))
	fmt.Println("compressed_bytes_match_output:", stats.CompressedBytes == int64(backup.Len()))
	fmt.Println("smaller_than_source:", backup.Len() < len(src), "ratio_below_1:", stats.CompressionRatio < 1)

	// Restore: every chunk is its own gzip member; gzip.Reader reads them as one stream.
	zr, err := gzip.NewReader(&backup)
	if err != nil {
		fmt.Println("restore failed:", err)
		return
	}
	restored, err := io.ReadAll(zr)
	if err != nil {
		fmt.Println("restore failed:", err)
		return
	}
	fmt.Println("restored_checksum_matches:", sha256.Sum256(restored) == sum)
}
```

Output:

```text
status: 200
percentage: 100
source_bytes_counted: true
compressed_bytes_match_output: true
smaller_than_source: true ratio_below_1: true
restored_checksum_matches: true
```

Take-away: the compression counters describe the bytes written to the destination (`CompressedBytes` equals the output size), and a gzip backup made this way restores with the standard library.

### 2. Stopping a stream: an operator cancel and a deadline (race)

Two transfers are stopped early. In the first, an operator presses stop while the third chunk is read, so the stream calls `Cancel`. In the second, a slow source runs against a 100 ms context deadline. Both end with a 500, an error that `errors.Is` recognises (`context.Canceled`, `context.DeadlineExceeded`), and a partial result that is still readable.

```go
// Stopping a stream you no longer need: an operator cancels one transfer, a deadline ends
// another, and both leave a partial result you can read.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/polarixa/replify"
)

// source yields n chunks of size bytes, then io.EOF. Hook runs after each chunk is read.
type source struct {
	size, n, sent int
	hook          func(sent int)
}

func (s *source) Read(p []byte) (int, error) {
	if s.sent >= s.n {
		return 0, io.EOF
	}
	s.sent++
	if s.hook != nil {
		s.hook(s.sent)
	}
	return copy(p, bytes.Repeat([]byte{'x'}, s.size)), nil
}

func newStream(r io.Reader, out io.Writer) *replify.StreamingWrapper {
	cfg := replify.NewStreamConfig()
	cfg.Strategy = replify.StrategyDirect
	cfg.ChunkSize = 1024
	sw := replify.New().WithStreaming(r, cfg)
	sw.WithWriter(out)
	return sw
}

func main() {
	// 1. Cancel: the operator presses stop while the third chunk is read.
	var out1 bytes.Buffer
	var sw *replify.StreamingWrapper
	src1 := &source{size: 1024, n: 100}
	src1.hook = func(sent int) {
		if sent == 3 {
			sw.Cancel()
		}
	}
	sw = newStream(src1, &out1)
	w := sw.Start(nil) // Cancel only works when Start gets a nil context
	fmt.Println("cancel: status", w.StatusCode())
	fmt.Println("cancel: is context.Canceled:", errors.Is(w.Cause(), context.Canceled))
	fmt.Println("cancel: partial bytes:", out1.Len(), "of", 100*1024)

	// 2. Deadline: a slow source against a 100 ms budget.
	var out2 bytes.Buffer
	src2 := &source{size: 1024, n: 1000, hook: func(int) { time.Sleep(10 * time.Millisecond) }}
	sw2 := newStream(src2, &out2)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	w2 := sw2.Start(ctx)
	fmt.Println("deadline: status", w2.StatusCode())
	fmt.Println("deadline: is context.DeadlineExceeded:", errors.Is(w2.Cause(), context.DeadlineExceeded))
	fmt.Println("deadline: partial result:", out2.Len() > 0 && out2.Len() < 1000*1024)
	fmt.Println("deadline: bytes counted match output:", sw2.GetStats().TotalBytes == int64(out2.Len()))
	fmt.Println("deadline: has errors:", sw2.HasErrors())
	fmt.Println("deadline: still streaming:", sw2.IsStreaming())
}
```

Output:

```text
cancel: status 500
cancel: is context.Canceled: true
cancel: partial bytes: 3072 of 102400
deadline: status 500
deadline: is context.DeadlineExceeded: true
deadline: partial result: true
deadline: bytes counted match output: true
deadline: has errors: true
deadline: still streaming: false
```

Take-away: pass `nil` to `Start` when you will use `Cancel`; pass your own context when you want a deadline or the request's cancellation. The bytes already written stay written, and the statistics describe them.

### 3. Reading the outcome of a failed transfer (race)

Three failures. A source that dies after 3,500 bytes (a 500 that wraps the reader's error). A destination that stops accepting data after 2,048 bytes, as a client that hung up does: the status is still 200, and only `HasErrors`, `Errors` and `FailedChunks` tell you data was lost. And two requests that never start: a nil reader and an invalid setter value.

```go
// Reading the outcome of a transfer that went wrong: a source that fails half way, and a
// destination (a client that hung up) that fails to accept data.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/polarixa/replify"
)

var errDisk = errors.New("disk read error")

// flaky returns good data, then errDisk after limit bytes.
type flaky struct{ left int }

func (f *flaky) Read(p []byte) (int, error) {
	if f.left <= 0 {
		return 0, errDisk
	}
	n := len(p)
	if n > f.left {
		n = f.left
	}
	f.left -= n
	return copy(p[:n], bytes.Repeat([]byte{'d'}, n)), nil
}

// hangup accepts limit bytes, then fails like a closed connection.
type hangup struct{ left int }

func (h *hangup) Write(p []byte) (int, error) {
	if h.left < len(p) {
		return 0, io.ErrClosedPipe
	}
	h.left -= len(p)
	return len(p), nil
}

func newStream(r io.Reader, out io.Writer) *replify.StreamingWrapper {
	cfg := replify.NewStreamConfig()
	cfg.Strategy = replify.StrategyDirect
	cfg.ChunkSize = 1024
	sw := replify.New().WithStreaming(r, cfg)
	sw.WithWriter(out)
	return sw
}

func main() {
	// A. The source fails after 3500 bytes.
	var out bytes.Buffer
	sw := newStream(&flaky{left: 3500}, &out)
	w := sw.Start(context.Background())
	fmt.Println("A source failure: status", w.StatusCode())
	fmt.Println("A wraps the reader error:", errors.Is(w.Cause(), errDisk))
	fmt.Println("A bytes delivered before the failure:", out.Len())
	fmt.Println("A failed chunks:", sw.GetStats().FailedChunks, "errors recorded:", len(sw.Errors()))

	// B. The destination refuses data after 2048 bytes.
	sw = newStream(bytes.NewReader(bytes.Repeat([]byte{'p'}, 8192)), &hangup{left: 2048})
	w = sw.Start(context.Background())
	fmt.Println("B destination failure: status", w.StatusCode())
	fmt.Println("B has errors:", sw.HasErrors())
	fmt.Println("B first error is io.ErrClosedPipe:", errors.Is(sw.Errors()[0], io.ErrClosedPipe))
	fmt.Println("B failed chunks:", sw.GetStats().FailedChunks)
	fmt.Println("B bytes counted as transferred:", sw.GetStats().TotalBytes)

	// C. Setter validation and a missing reader come back as 400 without starting.
	sw = newStream(nil, &out)
	fmt.Println("C nil reader: status", sw.Start(context.Background()).StatusCode())
	sw = newStream(bytes.NewReader(nil), &out)
	fmt.Println("C chunk size 0: status", sw.WithChunkSize(0).StatusCode())
}
```

Output:

```text
A source failure: status 500
A wraps the reader error: true
A bytes delivered before the failure: 3500
A failed chunks: 1 errors recorded: 2
B destination failure: status 200
B has errors: true
B first error is io.ErrClosedPipe: true
B failed chunks: 6
B bytes counted as transferred: 2048
C nil reader: status 400
C chunk size 0: status 400
```

Take-away: do not trust the status alone. After `Start`, check `HasErrors()` (and `GetStats().FailedChunks`) as well as the status code.

## Troubleshooting

| Symptom                                            | Check                                                                                                    |
| -------------------------------------------------- | -------------------------------------------------------------------------------------------------------- |
| Status is 200 but the destination is short         | A write failed. Read `HasErrors()`, `Errors()` and `GetStats().FailedChunks`.                            |
| Status 400, message "reader not set for streaming" | The reader passed to `WithStreaming` was nil.                                                            |
| Status 409                                         | `Start` was called while the same wrapper was still streaming.                                           |
| Status 500, "unknown streaming strategy"           | `Strategy` is not one of `StrategyDirect`, `StrategyBuffered`, `StrategyChunked`.                        |
| `Cancel` has no effect                             | `Start` was given a context. Pass nil, or cancel your own context.                                       |
| Percentage stays 0 until the end                   | `WithTotalBytes` was not set. Without it only the final 100 is set.                                      |
| Compressed output is as large as the input         | The type is `CompressDeflate`, or the data is already compressed. Use `CompressFlate` or `CompressGzip`. |

## More

- [API reference](../api/stream.md) · [Design](../design/stream.md)
- Runnable examples: `examples/21_stream_quickstart`, `22_stream_strategies`, `23_stream_compression`, `24_stream_progress`, `25_stream_throttle`, `26_stream_cancel`, `27_stream_errors`, `28_stream_receive`, `29_stream_http_download`, `30_stream_buffer_pool`, `31_stream_config`, `32_stream_lifecycle`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
