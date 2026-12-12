# Scrubber API

A best-effort, defense-in-depth filter that redacts sensitive values by key name and by regular expression in the response fields a developer may fill with free-form data. It does not replace "never log secrets".

**Source:** `scrub.go`, `scrub_default.go`, `scrub_wrapper.go`, `scrub_walk.go` · **Examples:** `examples/46_scrub_quickstart` to `examples/57_scrub_concurrent_pooled`

## Public symbols

### Builder: `ScrubberConfig`

A plain builder: configure once, call `Build`, and share the returned `*Scrubber`. A `ScrubberConfig` is not safe for concurrent use; a built `Scrubber` is, and is immutable. All methods are nil-safe and chainable.

| Symbol                                               | Signature                                  | Description                                                                                                                        |
| ---------------------------------------------------- | ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------- |
| `NewScrubberConfig`                                  | `() *ScrubberConfig`                       | Empty config: placeholder `[REDACTED]`, scope debug + issue, default limits. Nothing is redacted until keys or patterns are added. |
| `RedactKeys`                                         | `(keys ...string)`                         | Exact key names, at any depth of a map or struct (by JSON name).                                                                   |
| `RedactKeysContaining`                               | `(fragments ...string)`                    | Key names that contain a fragment.                                                                                                 |
| `RedactRegex`                                        | `(patterns ...string)`                     | RE2 patterns applied to string values; each match is replaced, not the whole string. Compiled once in `Build`.                     |
| `WithRedactPlaceholder`                              | `(placeholder string)`                     | Replacement text. Default `DefaultScrubPlaceholder` (`"[REDACTED]"`).                                                              |
| `WithScope`                                          | `(fields ...ScrubField)`                   | Parts of the response to scrub; replaces the default. No argument keeps the current scope.                                         |
| `WithLimits`                                         | `(maxDepth, maxNodes, maxStringBytes int)` | Work bounds. A value of 0 or less keeps the default (32, 10,000, 64 KiB).                                                          |
| `WithMaxDepth`, `WithMaxNodes`, `WithMaxStringBytes` | `(n int)`                                  | The same limits one at a time.                                                                                                     |
| `Build`                                              | `() (*Scrubber, error)`                    | Validates, compiles patterns, returns the scrubber. The error lists every invalid pattern. A nil config is an error.               |
| `MustBuild`                                          | `() *Scrubber`                             | `Build` that panics on an invalid config. Use it for a package-level scrubber so a bad pattern fails at start-up.                  |

### Scope: `ScrubField`

Combine with `|`.

| Constant       | Scrubs                                                          |
| -------------- | --------------------------------------------------------------- |
| `ScrubDebug`   | The debug map, including `error_stack_trace` (default)          |
| `ScrubIssue`   | The issue message, which is the root-cause error text (default) |
| `ScrubMessage` | The top-level response message                                  |
| `ScrubMeta`    | The meta object, including its custom fields                    |

The response **body is never scrubbed**: a legitimate API response may contain an email address, and rewriting it would corrupt the API.

### Attaching

| Symbol                        | Signature                | Description                                                                                                                                                                                                                                                                       |
| ----------------------------- | ------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `(*wrapper).WithScrubber`     | `(s *Scrubber) *wrapper` | Attach a scrubber. It wins over the process-wide one. A nil scrubber turns scrubbing off for this wrapper, the default scrubber included.                                                                                                                                         |
| `(*wrapper).WithoutScrubbing` | `() *wrapper`            | Same as `WithScrubber(nil)`.                                                                                                                                                                                                                                                      |
| `SetDefaultScrubber`          | `(s *Scrubber)`          | Process-wide fallback for wrappers without their own scrubber. Global state: call once at start-up. `nil` removes it.                                                                                                                                                             |
| `DefaultScrubber`             | `() *Scrubber`           | The installed default, or nil.                                                                                                                                                                                                                                                    |
| `DefaultSensitiveKeys`        | `() []string`            | A fresh copy of a conservative key list: `password`, `passwd`, `secret`, `client_secret`, `token`, `access_token`, `refresh_token`, `id_token`, `authorization`, `proxy-authorization`, `cookie`, `set-cookie`, `api_key`, `x-api-key`, `private_key`. Not used unless passed on. |

```go
var scrubber = replify.NewScrubberConfig().
    RedactKeys(replify.DefaultSensitiveKeys()...).
    RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`).
    MustBuild()

replify.New().WithScrubber(scrubber).
    BadRequest().
    WithDebuggingKV("request_headers", r.Header). // Authorization is redacted
    WriteJSON(rw)
```

## Matching rules

- Keys match **case-insensitively, ignoring `_`, `-` and spaces**: `api_key`, `api-key`, `apiKey` and `API_KEY` are one key. `X-API-Key` normalizes to `xapikey`, a different key: list it as well.
- Matching recurses through maps, slices, arrays, pointers, `http.Header`, `url.Values` and structs (by JSON name).
- A sensitive key replaces its **whole subtree** with the placeholder.
- A secret inside a string (for example raw JSON kept as text) is found only by a regex. Put the parsed value in debug, not the raw string, so keys can match.

## Where it applies

Wherever the wrapper is serialized or printed: `JSON` and its variants, `Respond`, every `Write` method, `Dump`, `String`, `Error` (so `fmt` printing), `Logging`, `Slogging`, SSE envelopes and the Doc methods.

**Not scrubbed:** the accessors that return your own data (`Debugging`, the `JSONDebugging*` family, `Cause`), and the response body.

## Fail closed

The scrubber works on a copy and clones only the parts that change, so the stored data is never modified. A value it cannot process safely is replaced by the placeholder, never left as it was: a cycle, more than 32 levels of depth, more than 10,000 nodes, a string above 64 KiB, an unsupported type (channel, function), a marshal error, or a panic in a `MarshalJSON` method. A wrapper without a scrubber serializes byte for byte as before.

## Limits

Best effort. It cannot catch a secret that is encoded (base64), split across fields, held in an unexported struct field, or that matches no configured key or pattern. `[]byte` is left alone because it is encoded as base64. A struct or a type with a custom marshaler is checked through its JSON encoding, so a changed struct comes out with its keys sorted. A very large value is still marshaled in full before it is checked.

## Pooling

`Release` clears the scrubber reference, so a recycled wrapper never keeps it. A shared scrubber is safe across pooled wrappers and goroutines. See [pool.md](pool.md).
