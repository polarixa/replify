# replify examples

Runnable programs showing the public `replify` API. Each one is self-contained
(in-process `httptest` servers, temp files cleaned up) and terminates on its own.

**Logging:** all examples log through `pkg/slogger` with typed fields (text formatter on stdout for readability; `20_slogger_setup` shows the JSON production setup).

**Prerequisites:** Go 1.24+. No environment variables or external services.

| #   | Case                       | What it shows                                                                                                                | Run                                                      |
| --- | -------------------------- | ---------------------------------------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| 01  | quickstart                 | `New().OK()`, message, `mapbuilder` body, generated request ID, pretty JSON                                                  | `go run ./examples/01_quickstart`                        |
| 02  | http_handler               | `WriteJSON` in a handler: pagination, links, request metadata                                                                | `go run ./examples/02_http_handler`                      |
| 03  | error_stacktrace           | `WithError`, `InjectStackTrace`, `ResolveESTOrderedDoc`                                                                      | `go run ./examples/03_error_stacktrace`                  |
| 04  | signature                  | `ApplySignature` / `VerifySignature`, tamper detection                                                                       | `go run ./examples/04_signature`                         |
| 05  | unwrap_json                | `UnwrapJSON`, reading status, body and debug fields                                                                          | `go run ./examples/05_unwrap_json`                       |
| 06  | middleware                 | `Logger` + `Recovery` turning a panic into a 500                                                                             | `go run ./examples/06_middleware`                        |
| 07  | dump                       | `DumpJSONTo` / `DumpBodyTo` into a temp dir                                                                                  | `go run ./examples/07_dump`                              |
| 08  | file_attachment            | `FileAttachment` download with Content-Disposition                                                                           | `go run ./examples/08_file_attachment`                   |
| 09  | cursor_reason_headers      | Cursor pagination, reason code, custom fields, debugging, `WithHeader`                                                       | `go run ./examples/09_cursor_reason_headers`             |
| 10  | wrap_options               | `Wrap(...)` functional options vs the fluent builder                                                                         | `go run ./examples/10_wrap_options`                      |
| 11  | base64_binary              | `IsJSONBody`/`IsBinaryBody`, `EncodeBodyBase64`/`DecodeBodyBase64`                                                           | `go run ./examples/11_base64_binary`                     |
| 12  | tracing                    | `Span`, `Checkpoint`, `Step`, `Flow`, `Await`                                                                                | `go run ./examples/12_tracing`                           |
| 13  | markdown_report            | `PagingDoc` and `DumpMDDocTo` Markdown report                                                                                | `go run ./examples/13_markdown_report`                   |
| 14  | error_responses            | 400/404/204 responses with `WithErrorf`, reasons, `NoContent`                                                                | `go run ./examples/14_error_responses`                   |
| 15  | rest_crud_api              | Real users API: 201/200/404/409/422/400/204, list with pagination                                                            | `go run ./examples/15_rest_crud_api`                     |
| 16  | signed_webhook             | Sender signs via headers, receiver verifies; tampered payload gets 401                                                       | `go run ./examples/16_signed_webhook`                    |
| 17  | auth_middleware            | Custom 401/403 middleware composed with `Logger` and `Recovery`                                                              | `go run ./examples/17_auth_middleware`                   |
| 18  | paginated_client           | Client walks all pages using `UnwrapJSON` and `Pagination().IsLast()`                                                        | `go run ./examples/18_paginated_client`                  |
| 19  | service_error_mapping      | Domain errors mapped to responses with `errors.Is`, 500 with stack trace                                                     | `go run ./examples/19_service_error_mapping`             |
| 20  | slogger_setup              | JSON formatter, bound fields, `Named`, request-scoped `WithContextFields`                                                    | `go run ./examples/20_slogger_setup`                     |
| 21  | stream_quickstart          | `AsStreaming` / `WithStreaming`, `WithWriter`, `Start`, `GetStats`, `GetProgress`                                            | `go run ./examples/21_stream_quickstart`                 |
| 22  | stream_strategies          | `StrategyDirect` and `StrategyChunked` produce identical, ordered output                                                     | `go run ./examples/22_stream_strategies`                 |
| 23  | stream_compression         | `CompressGzip` / `CompressFlate`, compression statistics, decoding the gzip output                                           | `go run ./examples/23_stream_compression`                |
| 24  | stream_progress            | `WithTotalBytes`, `WithCallback`, `WithHook`, a final `GetProgress` snapshot                                                 | `go run ./examples/24_stream_progress`                   |
| 25  | stream_throttle            | `WithThrottleRate` limiting throughput                                                                                       | `go run ./examples/25_stream_throttle`                   |
| 26  | stream_cancel              | `Cancel()` stopping a running stream, `Errors()` / `HasErrors()`                                                             | `go run ./examples/26_stream_cancel`                     |
| 27  | stream_errors              | nil reader 400, invalid setters 400, unknown strategy 500, mid-stream reader error                                           | `go run ./examples/27_stream_errors`                     |
| 28  | stream_receive             | `WithReceiveMode(true)` reading back an uncompressed stream                                                                  | `go run ./examples/28_stream_receive`                    |
| 29  | stream_http_download       | Streaming a large body from an HTTP handler, checksum verified by the client, request context                                | `go run ./examples/29_stream_http_download`              |
| 30  | stream_buffer_pool         | `NewBufferPool`, `Get` / `Put`, full-pool discard, `WithBufferPooling`                                                       | `go run ./examples/30_stream_buffer_pool`                |
| 31  | stream_config              | `NewStreamConfig` defaults, every setter, the `JSON()` helpers                                                               | `go run ./examples/31_stream_config`                     |
| 32  | stream_lifecycle           | `IsStreaming`, `StreamingContext`, `GetWrapper`, `Close`                                                                     | `go run ./examples/32_stream_lifecycle`                  |
| 33  | sse_stream                 | Server-Sent Events: `SSE()`, `SSEStream` from a channel, the initial envelope event                                          | `go run ./examples/33_sse_stream`                        |
| 34  | sse_event                  | `SSEEvent` builder and `Encode`: id, event, retry, JSON and multi-line data, comments, transliteration, `ErrSSEInvalidField` | `go run ./examples/34_sse_event`                         |
| 35  | sse_writer                 | `SSEWriter` `Open` / `Send`, response headers, `WriteSSE`, `WithKeepAliveHeader`, `WithoutAccelBuffering`                    | `go run ./examples/35_sse_writer`                        |
| 36  | sse_envelope               | `SSEEnvelopeInitial`, `SSEEnvelopeNone` and `SSEEnvelopeEach` side by side                                                   | `go run ./examples/36_sse_envelope`                      |
| 37  | sse_errors                 | Non-2xx wrapper, no flush support, nil writer, send before open, invalid field, cancelled context                            | `go run ./examples/37_sse_errors`                        |
| 38  | sse_cancel                 | Client disconnect (499), `SSEWriter.Stream` with a mapper that skips values                                                  | `go run ./examples/38_sse_cancel`                        |
| 39  | sse_llm_chat               | Real life: LLM chat completion over POST, `token` events then `done` usage, JSON 400 for an empty prompt                     | `go run ./examples/39_sse_llm_chat`                      |
| 40  | sse_job_progress           | Real life: long job progress with event ids, `WithRetry` and a final `complete` event                                        | `go run ./examples/40_sse_job_progress`                  |
| 41  | sse_reconnect              | Real life: resuming with `Last-Event-ID` so no event is lost or repeated                                                     | `go run ./examples/41_sse_reconnect`                     |
| 42  | sse_notifications          | Real life: bearer auth (JSON 401 before the stream), fan-out to many subscribers, heartbeat comments                         | `go run ./examples/42_sse_notifications`                 |
| 43  | pool_acquire_release       | `Acquire` / `Release` in a handler, same response as `New`, safe double `Release`, `Release` on `New` is a no-op             | `go run ./examples/43_pool_acquire_release`              |
| 44  | pool_autorelease           | `AutoRelease` + `Write`: detached outcome on success, error and failed write; no-op on `New`                                 | `go run ./examples/44_pool_autorelease`                  |
| 45  | pool_concurrent_handler    | `Acquire` under 200 concurrent requests: no cross-request data or request ID reuse (run with `-race`)                        | `go run -race ./examples/45_pool_concurrent_handler`     |
| 46  | scrub_quickstart           | `NewScrubberConfig`, `RedactKeys`, `RedactRegex`, `MustBuild`, `WithScrubber`; stored data stays untouched                   | `go run ./examples/46_scrub_quickstart`                  |
| 47  | scrub_key_matching         | Case and `_` / `-` / space ignored, subtree replaced, `RedactKeysContaining` and its over-match                              | `go run ./examples/47_scrub_key_matching`                |
| 48  | scrub_regex_patterns       | Partial matches, several patterns in order, custom placeholder, `Build` error for an invalid pattern                         | `go run ./examples/48_scrub_regex_patterns`              |
| 49  | scrub_value_types          | `http.Header`, `url.Values`, structs by JSON name, pointers, `json.RawMessage`, custom `MarshalJSON`                         | `go run ./examples/49_scrub_value_types`                 |
| 50  | scrub_scope                | Default scope, `WithScope` (`ScrubMessage`, `ScrubMeta`), the body is never scrubbed                                         | `go run ./examples/50_scrub_scope`                       |
| 51  | scrub_errors               | Issue message, stack trace in debug, `Error()` via `fmt`, `Cause()` stays raw                                                | `go run ./examples/51_scrub_errors`                      |
| 52  | scrub_http_handler         | Real life: POST handler putting request headers, query and parsed body in debug, shared scrubber, client check               | `go run ./examples/52_scrub_http_handler`                |
| 53  | scrub_default_scrubber     | `SetDefaultScrubber`, own scrubber wins, `WithoutScrubbing` / `WithScrubber(nil)`, removing the default                      | `go run ./examples/53_scrub_default_scrubber`            |
| 54  | scrub_presets              | `DefaultSensitiveKeys` is opt-in, extended with your own keys                                                                | `go run ./examples/54_scrub_presets`                     |
| 55  | scrub_fail_closed          | Depth bomb, string above the cap, channel, function, panicking `MarshalJSON`, node limit, `WithLimits`                       | `go run ./examples/55_scrub_fail_closed`                 |
| 56  | scrub_output_paths         | JSON, Respond, WriteJSON, String, fmt, Logging, Doc and Dump are scrubbed; `Debugging()` is not                              | `go run ./examples/56_scrub_output_paths`                |
| 57  | scrub_concurrent_pooled    | One shared scrubber under 200 concurrent requests with `Acquire` + `AutoRelease` (run with `-race`)                          | `go run -race ./examples/57_scrub_concurrent_pooled`     |
| 58  | gzip_quickstart            | `WithRequest` + `WithGzip`: plain vs gzip size, `Vary`, transparent client decode                                            | `go run ./examples/58_gzip_quickstart`                   |
| 59  | gzip_negotiation           | `Accept-Encoding` parsing: lists, case, `x-gzip`, `*`, `q=0`, malformed q, several header lines                              | `go run ./examples/59_gzip_negotiation`                  |
| 60  | gzip_levels                | `WithGzipLevel` for every level, and `ErrGzipInvalidLevel` for an invalid one                                                | `go run ./examples/60_gzip_levels`                       |
| 61  | gzip_write_paths           | gzip on JSON, binary, `WriteFile`, a 500 error response and a signed response; a PNG is skipped                              | `go run ./examples/61_gzip_write_paths`                  |
| 62  | gzip_servefile             | `ServeFile` + gzip: weak ETag, `Range` 206, 416, 304 and HEAD stay plain                                                     | `go run ./examples/62_gzip_servefile`                    |
| 63  | gzip_skip_cases            | HEAD, 204, 304, existing `Content-Encoding`, compressed type, empty body, no request: not compressed                         | `go run ./examples/63_gzip_skip_cases`                   |
| 64  | gzip_headers               | `Vary` added once (list, case, `*`), `Content-Length`/`Accept-Ranges`/digest removed, strong ETag weakened                   | `go run ./examples/64_gzip_headers`                      |
| 65  | gzip_options_pooling       | `Wrap` option, `Clone`, `Acquire` + `AutoRelease` under 200 concurrent requests (run with `-race`)                           | `go run -race ./examples/65_gzip_options_pooling`        |
| 66  | gzip_middleware            | gzip behind `Logger` + `Recovery`; a panic yields the plain 500 response                                                     | `go run ./examples/66_gzip_middleware`                   |
| 67  | gzip_sse_not_compressed    | Limitation: `WithGzip` does not affect an SSE stream                                                                         | `go run ./examples/67_gzip_sse_not_compressed`           |
| 68  | fs_quickstart              | `replify.FS` write and read, 404 for a missing file, `errors.Is`, `ReplyPtr`                                                 | `go run ./examples/68_fs_quickstart`                     |
| 69  | fs_checks                  | Predicates: a `false` answer is 400, 403, 404 or 409                                                                         | `go run ./examples/69_fs_checks`                         |
| 70  | fs_metadata                | Size, mode, time, MD5, SHA-256, `HumanizeBytes`, `MimeFromName`                                                              | `go run ./examples/70_fs_metadata`                       |
| 71  | fs_paths                   | Path parts, `SplitPath`, `AbsPath`, working, home and temp directories                                                       | `go run ./examples/71_fs_paths`                          |
| 72  | fs_reading                 | Whole file, lines, head, tail, count, `StreamLines` stopping early, long lines                                               | `go run ./examples/72_fs_reading`                        |
| 73  | fs_writing                 | Replace, atomic replace, locked write, append, append with separator                                                         | `go run ./examples/73_fs_writing`                        |
| 74  | fs_directories             | Create, list, clear and remove directories                                                                                   | `go run ./examples/74_fs_directories`                    |
| 75  | fs_copy_move               | Copy, move, truncate, touch, remove                                                                                          | `go run ./examples/75_fs_copy_move`                      |
| 76  | fs_open_flags              | `OpenFile`, `AtomicOpenFile` and every `FileOpenFlags` constant                                                              | `go run ./examples/76_fs_open_flags`                     |
| 77  | fs_safe_writer             | One `SafeFileWriter` shared by 50 goroutines, atomic overwrite                                                               | `go run -race ./examples/77_fs_safe_writer`              |
| 78  | fs_temp_files              | Temporary files and their removal on `Close`                                                                                 | `go run ./examples/78_fs_temp_files`                     |
| 79  | fs_resources               | `Resource` and `MemBlob`: from memory, handle and path; copy, drain, read                                                    | `go run ./examples/79_fs_resources`                      |
| 80  | fs_resource_streaming      | `ResourceFromReader` spilling to disk, `ResourceFromTempFile`                                                                | `go run ./examples/80_fs_resource_streaming`             |
| 81  | fs_errors                  | Status, reason code, `errors.Is`/`As`, `ErrNilResource`, no paths in JSON                                                    | `go run ./examples/81_fs_errors`                         |
| 82  | fs_http_service            | Upload and download over HTTP with `filepath.IsLocal`                                                                        | `go run ./examples/82_fs_http_service`                   |
| 83  | fs_walk_find               | `WalkDir` with `fs.SkipDir`, `Glob`, `FindFiles`, malformed pattern, missing root                                            | `go run ./examples/83_fs_walk_find`                      |
| 84  | fs_mime_content            | `MimeFromContent` compared with `MimeFromName`, empty and missing files                                                      | `go run ./examples/84_fs_mime_content`                   |
| 85  | fs_root                    | `OpenRoot` and `RootFS`: write, read, list, remove; unsafe names 400, links out of the root 403; `SafeJoin`                  | `go run ./examples/85_fs_root`                           |
| 86  | fs_root_fileserver         | `http.FileServer` over `RootFS.FS`: 200, 404 and 403                                                                         | `go run ./examples/86_fs_root_fileserver`                |
| 87  | fs_try_lock                | `TryAtomicOpenFile` (423), `AtomicOpenFileContext` with deadline (408), cancellation (499) and release                       | `go run ./examples/87_fs_try_lock`                       |
| 88  | fs_with_file_lock          | `WithFileLock` shared by 50 goroutines, refused re-lock, unlock after a panic                                                | `go run -race ./examples/88_fs_with_file_lock`           |
| 89  | fs_attributes              | `Chmod`, `Chtimes`, `Chown`                                                                                                  | `go run ./examples/89_fs_attributes`                     |
| 90  | fs_symlinks                | `CreateSymlink`, `ReadLink`, `EvalSymlinks`, dangling link                                                                   | `go run ./examples/90_fs_symlinks`                       |
| 91  | fs_compare_unique          | `FilesEqual` and `UniqueName` with an `O_EXCL` retry                                                                         | `go run ./examples/91_fs_compare_unique`                 |
| 92  | fs_sizes                   | `DirSize`, `DiskUsage`, `Usage`                                                                                              | `go run ./examples/92_fs_sizes`                          |
| 93  | fs_partial_reads           | `ReadRange`, `TailBytes`, `ReadBytesLimited` and `ErrFileTooLarge`                                                           | `go run ./examples/93_fs_partial_reads`                  |
| 94  | fs_etag                    | `FileETag` answering `If-None-Match` before `ServeFile`                                                                      | `go run ./examples/94_fs_etag`                           |
| 95  | fs_gzip                    | `GzipFile` and `GunzipFile`, broken input, same file                                                                         | `go run ./examples/95_fs_gzip`                           |
| 96  | fs_zip                     | `ZipDir` and `Unzip` round trip; links are skipped                                                                           | `go run ./examples/96_fs_zip`                            |
| 97  | fs_unzip_untrusted         | `Unzip` against zip-slip (400), a size bomb (413) and a broken archive                                                       | `go run ./examples/97_fs_unzip_untrusted`                |
| 98  | fs_gzip_resource           | `GzipResource` served as a download                                                                                          | `go run ./examples/98_fs_gzip_resource`                  |
| 99  | fs_cleanup                 | `CleanupOldFiles` with a pattern and a maximum age                                                                           | `go run ./examples/99_fs_cleanup`                        |
| 100 | fs_copy_progress_sse       | `CopyFileProgress` streamed to the client with `SSEStream`                                                                   | `go run ./examples/100_fs_copy_progress_sse`             |
| 101 | fs_context_copy            | `StreamLinesContext`, `CopyFileContext`, `CopyDirContext` with 499 and 408                                                   | `go run ./examples/101_fs_context_copy`                  |
| 102 | fs_cas_store               | `PutCAS` deduplication and `VerifyFile` against damage                                                                       | `go run ./examples/102_fs_cas_store`                     |
| 103 | fs_quota                   | `WriteWithQuota` under concurrent writers, 507 `ErrQuotaExceeded`                                                            | `go run -race ./examples/103_fs_quota`                   |
| 104 | fs_if_match                | `PUT` with `If-Match` and `WriteIfMatch`: 204, 412, 428, 404                                                                 | `go run ./examples/104_fs_if_match`                      |
| 105 | fs_chunk_basics            | `SaveChunk` and `MergeChunks`: out of order, 409, 400                                                                        | `go run ./examples/105_fs_chunk_basics`                  |
| 106 | chunk_rest_upload          | REST chunked upload: create, `PUT` chunks, status, complete                                                                  | `go run ./examples/106_chunk_rest_upload`                |
| 107 | chunk_rest_resume          | resume from the missing chunks; complete is idempotent                                                                       | `go run ./examples/107_chunk_rest_resume`                |
| 108 | chunk_rest_parallel        | parallel chunks with retry and backoff on 503                                                                                | `go run -race ./examples/108_chunk_rest_parallel`        |
| 109 | chunk_rest_errors          | 401, 400, 404, 409, 413, 422 responses                                                                                       | `go run ./examples/109_chunk_rest_errors`                |
| 110 | chunk_rest_cleanup         | abort, and reclaim orphans with `CleanupOldFiles`                                                                            | `go run ./examples/110_chunk_rest_cleanup`               |
| 111 | chunk_service_interface    | decorate and fake the upload `Service` interface                                                                             | `go run ./examples/111_chunk_service_interface`          |
| 112 | fs_snapshot_basics         | `SnapshotDir` and `DiffSnapshots`: content, not times                                                                        | `go run ./examples/112_fs_snapshot_basics`               |
| 113 | fs_snapshot_resource       | `SnapshotResource`, `fj` queries, comparing with a saved manifest                                                            | `go run ./examples/113_fs_snapshot_resource`             |
| 114 | snapshot_rest_create       | REST snapshots: take, list, read                                                                                             | `go run ./examples/114_snapshot_rest_create`             |
| 115 | snapshot_rest_diff         | diff two snapshots, or one against now                                                                                       | `go run ./examples/115_snapshot_rest_diff`               |
| 116 | snapshot_rest_manifest     | download `snapshot.json`, `ETag` and 304                                                                                     | `go run ./examples/116_snapshot_rest_manifest`           |
| 117 | snapshot_rest_sync         | mirror a project by downloading only the differences                                                                         | `go run ./examples/117_snapshot_rest_sync`               |
| 118 | snapshot_rest_errors       | 401, 404, 400, 403 responses and path confinement                                                                            | `go run ./examples/118_snapshot_rest_errors`             |
| 119 | snapshot_service_interface | decorate and fake the snapshot `Service` interface                                                                           | `go run ./examples/119_snapshot_service_interface`       |
| 120 | fs_release_basics          | `WithStaging` and `SwapSymlink`: publish, switch, fail safely                                                                | `go run ./examples/120_fs_release_basics`                |
| 121 | release_rest_deploy        | REST deploy: upload a zip, activate, serve                                                                                   | `go run ./examples/121_release_rest_deploy`              |
| 122 | release_rest_rollback      | rollback, and `If-Match` between two deployers                                                                               | `go run ./examples/122_release_rest_rollback`            |
| 123 | release_rest_zero_downtime | 100 switches under load without a failed request                                                                             | `go run -race ./examples/123_release_rest_zero_downtime` |
| 124 | release_rest_failed_deploy | bad archives publish nothing; staging is removed                                                                             | `go run ./examples/124_release_rest_failed_deploy`       |
| 125 | release_rest_errors        | 401, 400, 404, 409 responses and removing releases                                                                           | `go run ./examples/125_release_rest_errors`              |
| 126 | release_service_interface  | decorate and fake the deployment `Service` interface                                                                         | `go run ./examples/126_release_service_interface`        |
| 127 | idempotency                | `IdempotencyMiddleware`: replay a retried POST, reject a reused key                                                          | `go run ./examples/127_idempotency`                      |

Examples 39 to 42 and 58 to 67 share `examples/internal/exutil` (a development logger, a small SSE client parser and a raw-HTTP fetch helper for the gzip examples). It belongs to the
examples, not to the replify API.

## Streaming examples: not covered and known limits

Examples 21 to 32 cover the public streaming API in `stream.go` and run clean under `go run -race`. They avoid the behaviors
below, which are recorded as findings F1 to F13 in `docs/development/stream-refactor-plan.md` (reported, not fixed):

- **`StrategyBuffered` is not shown.** Its workers write to the destination concurrently, so output can be out of order and the
  library's own bookkeeping races (F1, F2).
- **Receiving compressed streams is not shown.** Per-chunk compression members are not re-framed on receive (F5); only the
  uncompressed receive (example 28) round-trips. `CompressDeflate` does not compress (F13); use `CompressFlate`.
- **Callbacks and hooks must not read the progress they are given.** They get the live object, from goroutines that can outlive
  `Start` (example 24 counts calls and reads a snapshot instead) (F1).
- **`TotalChunks` / `CurrentChunk` are not printed.** They are off by one for `Direct` and zero for `Chunked` (F8).
- **`Cancel()` needs `Start(nil)`.** With an explicit context, `Cancel` has no effect (F9); example 26 uses `nil`. A stream whose
  `Read` blocks cannot be cancelled until the read returns.
- **`WithReadTimeout` / `WithWriteTimeout` store values but are not enforced (F10)**, and the throttle wait ignores cancellation (F6b).
- **A receive in which chunks fail to decompress can still return 200 (F11).**

Examples 46 to 57 cover the public scrubbing API in `scrub.go`, `scrub_default.go` and `scrub_wrapper.go`. They use
`examples/internal/exutil` for two small helpers (`DebugJSON`, `Envelope`). Scrubbing is best effort; example 52 shows the main
real-life pitfall: put the parsed body in `debug` (so keys can match), not a raw JSON string.

## Scrubbing examples: not covered and known limits

- **A cyclic value in `debug` is not shown (finding S1).** `Respond` hashes `debug` for its response cache before the scrubber runs,
  and that hash recurses forever on a cycle, so the process dies with a fatal stack overflow, with or without a scrubber. The
  scrubber's own cycle detection is therefore not reachable through a wrapper. Reported, not fixed.
- **SSE envelopes and `Slogging` are not run separately.** They use the same scrubbed paths as `JSON` and `String` (examples 56 and 51).
- **Secrets inside a string are found only by regex.** A key cannot match inside `{"password":"x"}` kept as text (example 52).

## Chunked upload REST service

Examples 106 to 111 share a sample service in [`internal/uploadapi`](internal/uploadapi). Handlers depend on its `Service` interface;
`FileService` implements it with `replify.FS`.

| Method and path                       | Purpose       | Success | Failures                |
| ------------------------------------- | ------------- | ------- | ----------------------- |
| `POST /v1/uploads`                    | start         | 201     | 400, 401, 413           |
| `PUT /v1/uploads/{id}/chunks/{index}` | send a chunk  | 204     | 400, 404, 409, 413, 422 |
| `GET /v1/uploads/{id}`                | missing parts | 200     | 401, 404                |
| `POST /v1/uploads/{id}/complete`      | assemble      | 200     | 404, 409, 422           |
| `DELETE /v1/uploads/{id}`             | abort         | 204     | 404, 409                |

It is a sample, not a production server: upload records are in memory, there is one token and no limit per user.

## Directory snapshot REST service

Examples 114 to 119 share a sample service in [`internal/snapshotapi`](internal/snapshotapi). Handlers depend on its `Service` interface;
`FileService` implements it with `replify.FS`. All paths start with `/v1/projects/{project}`.

| Method and path        | Purpose                 | Success  | Failures      |
| ---------------------- | ----------------------- | -------- | ------------- |
| `POST /snapshots`      | take a snapshot         | 201      | 401, 404      |
| `GET /snapshots`       | list                    | 200      | 401, 404      |
| `GET /snapshots/{id}`  | one, with its manifest  | 200      | 404           |
| `GET /diff?from=&to=`  | what changed            | 200      | 400, 404      |
| `GET /manifest`        | current `snapshot.json` | 200, 304 | 404           |
| `GET /files/{name...}` | one file                | 200      | 400, 403, 404 |

It is a sample, not a production server: snapshots are in memory, one token opens every project, and every snapshot reads every file.

## Static site deployment REST service

Examples 121 to 126 share a sample service in [`internal/releaseapi`](internal/releaseapi). Handlers depend on its `Service` interface;
`FileService` implements it with `replify.FS`. A `current` symbolic link selects the served release.

| Method and path                        | Purpose           | Success | Failures           |
| -------------------------------------- | ----------------- | ------- | ------------------ |
| `PUT /v1/releases/{version}`           | upload a zip      | 201     | 400, 401, 409, 413 |
| `GET /v1/releases`                     | list              | 200     | 401                |
| `POST /v1/releases/{version}/activate` | switch (If-Match) | 200     | 404, 412           |
| `POST /v1/rollback`                    | switch back       | 200     | 409                |
| `DELETE /v1/releases/{version}`        | remove            | 204     | 404, 409           |
| `GET /site/{name...}`                  | current site      | 200     | 400, 404, 503      |

It is a sample, not a production server: the activation history is in memory, there is one token, and only one process may manage a root.
Switching is atomic on Unix only.

## File system examples: platform notes

Examples 68 to 126 call the `replify.FS` and `RootFS` methods. They work only inside a temporary directory, apart from reading the
process directories (example 71) and using the system temporary directory (example 78). The permission results in examples
69, 81 and 89 assume Linux or macOS and a user that is not root. Examples 85, 86, 90 and 96 create
symbolic links, which Windows may not allow; examples 112 and 118 go on without them. Examples 120 to 126 need symbolic links. See the `RootFS` doc comment for the limits of confinement on older Go 1.24
releases.

## Running everything

```sh
for d in examples/[0-9]*; do echo "== $d"; go run ./$d || exit 1; done
```
