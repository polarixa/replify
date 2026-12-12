# Design: opt-in gzip response compression

|               |                                                                                                                      |
| ------------- | -------------------------------------------------------------------------------------------------------------------- |
| **Status**    | Accepted (approved by the maintainer on 2026-12-12); implemented on branch `feat/gzip-compression`, not yet released |
| **Date**      | 2026-12-12                                                                                                           |
| **Version**   | Document v1.0, describes replify v1.0.61 plus the unreleased gzip change                                             |
| **Audience**  | Maintainers and contributors changing the write path; operators enabling compression                                 |
| **Review**    | Not yet peer reviewed                                                                                                |
| **Reference** | [API reference](../api/gzip.md) · examples `58` to `67` · source `gzip*.go`                                          |

## 1. Problem

replify writes JSON, binary and file responses without compression. Callers who want gzip had to write their own wrapper around `http.ResponseWriter`, and had to get several details right: `Accept-Encoding` parsing, `Vary`, `Content-Length`, `ETag`, `Range`, `HEAD`, `204` and `304`.

Constraints set for the change:

- Standard library only (`compress/gzip`, `net/http`); no new dependency.
- Default behavior must stay byte-identical. Compression is opt-in.
- No breaking change to the public API; follow the existing builder style.
- Minimum Go version stays 1.24.0.

## 2. Decisions

| #   | Decision                                                                                                                                    | Reason                                                                                                                                                            |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | The request comes from the existing `WithRequest(r)` (or the `req` argument of `ServeFile`). No request means no compression and no `Vary`. | The wrapper already stores the request, so no new parameter or Write variant is needed. Compressing without knowing what the client accepts can break the client. |
| D2  | Public API is `WithGzip`, `WithGzipLevel`, the two `ROption` forms, and `ErrGzipInvalidLevel`.                                              | Matches the builder and `ROption` pairs already in the package.                                                                                                   |
| D3  | Default level is `gzip.DefaultCompression`.                                                                                                 | `BestSpeed` is available through `WithGzipLevel`; the measured costs are in section 6.                                                                            |
| D4  | An invalid level records `ErrGzipInvalidLevel` on the wrapper and keeps the previous setting. It does not turn the response into an error.  | A configuration mistake must not break a response that can still be served plain.                                                                                 |
| D5  | `Accept-Encoding` follows RFC 9110. A malformed `q` counts as not acceptable.                                                               | Conservative: an unparseable preference never produces a compressed response.                                                                                     |
| D6  | A strong `ETag` becomes weak (`W/`) when the body is compressed.                                                                            | A strong validator must not describe a different byte sequence. A weak one keeps conditional requests working.                                                    |
| D7  | `206` and any response with `Content-Range` are never compressed; `Accept-Ranges` is removed when compressing.                              | Byte ranges address the plain representation.                                                                                                                     |
| D8  | A fixed list of already-compressed `Content-Type` values, and `text/event-stream`, is never compressed. No override.                        | Avoids CPU cost and larger output. An override would widen the public API.                                                                                        |
| D9  | SSE and `StreamingWrapper` are out of scope.                                                                                                | They write outside the shared write methods.                                                                                                                      |
| D10 | No minimum-size option (`WithGzipMinSize` is not implemented).                                                                              | A correct version needs buffering and handling of a known `Content-Length` in four write paths.                                                                   |
| D11 | Compression is implemented as one internal `ResponseWriter` wrapper, created by each write method, not as middleware.                       | Works for every write path without a second wiring point.                                                                                                         |
| D12 | gzip writers are pooled per level and reset to `io.Discard` before reuse.                                                                   | A `gzip.Writer` holds about 800 KB of state; see section 6.                                                                                                       |

Rejected alternatives (from the design review): a `Write` variant that takes the request (doubles the Write methods), and a middleware that wraps the writer once (needs a second wiring point and the library has no stable body-middleware story).

## 3. Design

### 3.1 Where the wrapper is created

```mermaid
flowchart TD
    A[Write method called] --> B{gzipMode == 0?}
    B -- yes --> Z[write as before, no new code]
    B -- no --> C{already wrapped?}
    C -- yes --> Z
    C -- no --> D{request known?}
    D -- no --> Z
    D -- yes --> E[add Vary: Accept-Encoding]
    E --> F{client accepts gzip?}
    F -- no --> Z
    F -- yes --> G[wrap ResponseWriter, defer Close]
```

`Write` delegates to `WriteJSON`, `WriteBinary` or `WriteFile`; an already wrapped writer is not wrapped again. `Close` is deferred, so it also runs on a panic. When the wrapper is pooled, the gzip writer is finished before `AutoRelease` releases the wrapper.

### 3.2 Lazy start

`WriteHeader` only records the status. The real status line and headers are sent at the first non-empty `Write`, at `Flush`, or at `Close`. That is the point where the status, the headers and the first bytes are known.

```mermaid
sequenceDiagram
    participant H as Write method
    participant G as gzipResponseWriter
    participant W as http.ResponseWriter
    H->>G: Header().Set(...)
    H->>G: WriteHeader(200)  (recorded)
    H->>G: Write(first bytes)
    G->>G: sniff Content-Type if missing
    G->>G: should compress?
    alt compress
        G->>W: drop entity headers, Content-Encoding: gzip
        G->>W: WriteHeader(200)
        G->>W: gzip stream
    else plain
        G->>W: WriteHeader(200)
        G->>W: bytes unchanged
    end
    H->>G: Close()
    G->>W: gzip trailer (compress case)
```

Consequences of the lazy start:

- A response without a body carries no `Content-Encoding` and no gzip bytes. A status-only response sends just its status at `Close`.
- `Content-Type` is sniffed from the uncompressed bytes. Without that, `net/http` would sniff the compressed bytes and report a wrong type. If there is no `Content-Type` and nothing to sniff yet (a `Flush` before any write), the response stays plain.
- A repeated `WriteHeader` is ignored. `1xx` codes except `101` are forwarded immediately. A `Write` after `Close` returns an error.

### 3.3 Skip rules

The decision table is in the [API reference](../api/gzip.md#decision-table). The rules, in the order the code applies them: `HEAD`, status below 200, `204`, `206` or `304`, an existing `Content-Encoding` other than `identity`, an existing `Content-Range`, a skipped `Content-Type`.

### 3.4 Pooling

One `sync.Pool` per level (`-2` to `9`). A writer is returned to the pool only after a successful `Close`, after `Reset(io.Discard)`, so an idle writer never references a finished `ResponseWriter` and `Reset` clears the compression history. A writer whose `Close` failed is dropped.

## 4. Consequences

- The default path adds one integer comparison (`gzipMode == 0`).
- `WithRequest` also fills meta and path from the request, as it always has; gzip inherits that coupling.
- `WriteFile` loses any `sendfile`-style optimization, because the bytes pass through the compressor.
- Small bodies get slower and gain little; there is no threshold (D10).

## 5. Security

Compressing a response that mixes secrets with attacker-influenced content over TLS can enable BREACH-style attacks. Opt-in is the mitigation: an operator enables gzip per response, and must not enable it for such responses.

## 6. Verification and measurements

- Unit tests: `Accept-Encoding` table and fuzz test, `Vary` table, writer decisions, lazy start, flush and unwrap, pool leak and stress tests under `-race`, failed close not pooled.
- Integration tests: every write path, `ServeFile` with `Range`, `416`, `304` and `HEAD`, end-to-end with a real server (manual decode and transparent decode), pooled wrappers, byte-identical default output.
- Memory: a 16 MiB body allocates the same as a 1 MiB body, apart from one gzip writer (about 800 KB).

Environment: Go 1.24.0, darwin/arm64, Apple M2, median of 5 to 10 runs.

| Case                                                            | Time/op              | Allocs/op      |
| --------------------------------------------------------------- | -------------------- | -------------- |
| Default path (gzip off), measured on `developer`                | 22.5 µs              | 638            |
| Default path, this branch                                       | 22.7 µs              | 638            |
| gzip on, 10 items, `BestSpeed` / default                        | 36 µs / 62 µs        | 642            |
| gzip on, 5,000 items, `BestSpeed` / default / `BestCompression` | 9.3 / 11.8 / 17.3 ms | about 244,940  |
| 12 KB body, pooled writer                                       | 37.5 µs              | 32             |
| 12 KB body, new writer each time                                | 132 µs               | 17 (814 KB/op) |

## 7. Operations

| Symptom                                                  | Check                                                                                                                                                                                          |
| -------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Responses are never compressed                           | The handler calls `WithRequest(r)` before the Write method; the client sends `Accept-Encoding` with gzip; the `Content-Type` is not in the skip list; the status is not `204`, `206` or `304`. |
| `Vary: Accept-Encoding` is missing                       | No request is attached, or gzip is not enabled.                                                                                                                                                |
| A proxy or CDN returns plain or double-compressed bodies | Compress in one place; see the API reference limitations.                                                                                                                                      |
| `Cause()` returns a gzip or write error after `Write`    | The client went away or a write failed after the headers were sent; the status cannot change.                                                                                                  |

## 8. Known gaps

- No minimum-size threshold (D10).
- No override of the skip list (D8).
- SSE and `StreamingWrapper` are not compressed (D9).
