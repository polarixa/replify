# Gzip compression API

Opt-in gzip compression of response bodies. Nothing is compressed unless it is enabled, and a wrapper without it behaves and allocates as before. It uses only `compress/gzip`.

**Source:** `gzip.go`, `gzip_accept.go`, `gzip_header.go`, `gzip_writer.go`, `gzip_pool.go` · **Examples:** `examples/58_gzip_quickstart` to `examples/67_gzip_sse_not_compressed`

## Public symbols

| Symbol                     | Signature              | Description                                                                                                                                                                                            |
| -------------------------- | ---------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `(*wrapper).WithGzip`      | `() *wrapper`          | Opts in, with level `gzip.DefaultCompression`. Keeps a level already set by `WithGzipLevel`.                                                                                                           |
| `(*wrapper).WithGzipLevel` | `(level int) *wrapper` | Opts in with a level. Valid: `-2` (`HuffmanOnly`), `-1` (`DefaultCompression`), `0` to `9`. An invalid level records `ErrGzipInvalidLevel` and keeps the previous setting (gzip is not enabled by it). |
| `WithGzip`                 | `() ROption`           | Option form for `Wrap(...)`.                                                                                                                                                                           |
| `WithGzipLevel`            | `(level int) ROption`  | Option form for `Wrap(...)`.                                                                                                                                                                           |
| `ErrGzipInvalidLevel`      | `error`                | Recorded on the wrapper for an invalid level; read it with `Cause()` and `errors.Is`.                                                                                                                  |

All builder methods are nil-safe and chainable. `Clone` copies the gzip setting; the pool's reset clears it.

## How it is applied

```go
replify.New().OK().
    WithRequest(r).   // required: gzip reads Accept-Encoding from the request
    WithBody(payload).
    WithGzip().
    Write(rw)
```

The request comes from `WithRequest(r)`, or from the `req` argument of `ServeFile` (which wins over the stored one). **Without a request nothing is compressed and no `Vary` is added**, because compressing for a client that did not ask for it would break it.

Write paths that honor it: `Write`, `WriteJSON`, `WriteBinary`, `WriteFile`, `ServeFile`, `WriteJSONSignature`, `WriteJSONSignatureHeader`, `WriteJSONSignatureFromRequest`, and every error response. The `http.ResponseWriter` is wrapped once; nested calls (for example `Write` calling `WriteJSON`) never wrap twice. `WriteJSONSignatureFromRequest` uses the request stored by `WithRequest`, not its own `request` argument.

## Decision table

| Condition                                                                                | Result                                                                   |
| ---------------------------------------------------------------------------------------- | ------------------------------------------------------------------------ |
| Gzip not enabled                                                                         | Unchanged: no `Content-Encoding`, no `Vary`, identical bytes and headers |
| Enabled, no request attached                                                             | Plain, no `Vary`                                                         |
| Client does not accept gzip (no header, `gzip;q=0`, malformed `q`, `identity`, no match) | Plain, `Vary: Accept-Encoding` added                                     |
| Client accepts gzip                                                                      | Compressed                                                               |
| `HEAD` request                                                                           | Plain                                                                    |
| Status `1xx`, `204`, `206`, `304`                                                        | Plain                                                                    |
| Empty body                                                                               | Plain, no gzip bytes (a status-only response sends just the status)      |
| `Content-Encoding` already set (other than `identity`)                                   | Plain                                                                    |
| `Content-Range` already set                                                              | Plain                                                                    |
| Already-compressed or streaming `Content-Type`                                           | Plain                                                                    |
| No `Content-Type` and nothing to sniff yet                                               | Plain                                                                    |

**Skipped content types** (not overridable): `image/*` (except `image/svg+xml`), `audio/*`, `video/*`, `application/zip`, `application/gzip`, `application/x-gzip`, `application/x-bzip2`, `application/x-xz`, `application/zstd`, `application/x-7z-compressed`, `application/vnd.rar`, `application/x-rar-compressed`, `application/pdf`, `font/woff`, `font/woff2`, `application/font-woff`, `application/font-woff2`, `text/event-stream`.

## `Accept-Encoding` parsing (RFC 9110)

- All `Accept-Encoding` header lines are read as one comma-separated list. Spaces and tabs around items are ignored.
- Coding names are case-insensitive; `x-gzip` is an alias of `gzip`.
- A `q` value is `0` to `1` with at most three decimals. `gzip;q=0`, `gzip;q=0.0` and `gzip;q=0.000` refuse gzip.
- A malformed `q` (`abc`, `1.5`, `0.5000`, empty, `1.`) counts as not acceptable.
- An explicit `gzip` or `x-gzip` entry decides, even `q=0`. Without one, `*` with a positive `q` accepts gzip; `*;q=0` does not.
- A missing or empty header does not accept gzip. The parser does not allocate and never panics.

## Headers on a compressed response

| Header                                                   | Treatment                                                                                                                                                                                                                      |
| -------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Content-Encoding`                                       | Set to `gzip`                                                                                                                                                                                                                  |
| `Content-Length`                                         | Removed. `net/http` may add the true compressed length itself for a small buffered body                                                                                                                                        |
| `Accept-Ranges`                                          | Removed                                                                                                                                                                                                                        |
| `Content-MD5`, `Digest`, `Repr-Digest`, `Content-Digest` | Removed                                                                                                                                                                                                                        |
| `ETag`                                                   | A strong ETag becomes weak (`W/"..."`); an already weak one is unchanged                                                                                                                                                       |
| `Content-Type`                                           | If missing, sniffed from the uncompressed first bytes before compression starts                                                                                                                                                |
| `Vary`                                                   | `Accept-Encoding` added once whenever gzip is enabled and the request is known (also when not compressed, also on `304`). Existing values are checked case-insensitively across lines and comma lists. `Vary: *` is left alone |

## Writer behavior

The wrapper around the `ResponseWriter` is lazy: `WriteHeader` only records the status, and the headers and status are sent with the first non-empty `Write`, on `Flush`, or on close. A repeated `WriteHeader` is ignored; informational `1xx` (except `101`) are forwarded at once. A `Write` after close fails. `Flush` sync-flushes the gzip stream and then the underlying writer, and `Unwrap` exposes the underlying writer to `http.NewResponseController`. Memory is bounded: bytes stream through the compressor's fixed buffers, and no body is buffered.

Writers are pooled per level and reset to `io.Discard` before reuse. A writer whose close failed is dropped. A failure after the headers are sent cannot change the status; it is recorded on the wrapper with `WithErrorAck` (check `Cause()`).

## Limitations

- SSE and `StreamingWrapper` write outside these methods and are never compressed. `WithGzip` on `WriteSSE` has no effect and adds no `Vary`.
- `ServeFile` does not compress `206` and `416` responses (`Content-Range` is set).
- `WriteFile` loses any `sendfile`-style optimization, because the bytes pass through the compressor.
- There is no minimum-size threshold. For a few hundred bytes gzip costs CPU for little gain.
- A proxy or CDN that also compresses may double the work or strip `Content-Encoding`.
- **Security:** compressing a response that mixes secrets with attacker-influenced content over TLS can enable BREACH-style attacks. That is why it is opt-in.

## Cost

Go 1.24.0, darwin/arm64, Apple M2, medians, writer discards the body.

| Case                                    | Time/op | Allocs/op      |
| --------------------------------------- | ------- | -------------- |
| gzip off, 10 items (default path)       | 22.7 µs | 638            |
| gzip on, 10 items, `BestSpeed`          | 36 µs   | 642            |
| gzip on, 10 items, default              | 62 µs   | 642            |
| gzip on, 5,000 items, `BestSpeed`       | 9.3 ms  | 244,940        |
| gzip on, 5,000 items, default           | 11.8 ms | 244,947        |
| gzip on, 5,000 items, `BestCompression` | 17.3 ms | 244,945        |
| 12 KB body, pooled writer               | 37.5 µs | 32             |
| 12 KB body, new writer each time        | 132 µs  | 17 (814 KB/op) |
