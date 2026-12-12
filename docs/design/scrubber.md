# Design: response scrubber

|               |                                                                                  |
| ------------- | -------------------------------------------------------------------------------- |
| **Status**    | Accepted; released in v1.0.61 (2026-12-11)                                       |
| **Date**      | 2026-12-12                                                                       |
| **Version**   | Document v1.0, describes replify v1.0.61                                         |
| **Audience**  | Maintainers of the serialization path; users who put request data in `debug`     |
| **Review**    | Not yet peer reviewed                                                            |
| **Reference** | [API reference](../api/scrubber.md) · examples `46` to `57` · source `scrub*.go` |

## 1. Problem

Developers fill `debug`, the issue message and sometimes the message and meta with free-form data: request headers, query strings, raw bodies, error texts. Such data can carry credentials and personal data, and it reaches the client and the logs through every serialization path.

The scrubber is a second line of defense in front of that output. It is best effort and does not replace never logging secrets.

## 2. Decisions

| #   | Decision                                                                                                                                                                                 | Reason (as recorded in source and CHANGELOG)                                                                                  |
| --- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| D1  | The response body is never scrubbed. The default scope is `debug` and the issue message.                                                                                                 | A legitimate API response may contain an email address, and rewriting it would corrupt the API.                               |
| D2  | Nothing is redacted until keys or patterns are configured. `DefaultSensitiveKeys` is opt-in.                                                                                             | A default list would change what existing responses contain. A wrapper without a scrubber serializes byte for byte as before. |
| D3  | A `Scrubber` is immutable once built and safe for concurrent use; the builder (`ScrubberConfig`) is not.                                                                                 | One scrubber is shared by all requests.                                                                                       |
| D4  | The walk produces a scrubbed copy and never modifies the original. Maps, slices, arrays and pointers use copy-on-write; structs and types with a custom marshaler use a JSON round trip. | The caller's maps and slices stay as set. Reflection cannot see what a `MarshalJSON` emits.                                   |
| D5  | Every failure fails closed: the affected value is replaced by the placeholder, never left as it was.                                                                                     | A scrubber that fails open leaks exactly when the data is unusual.                                                            |
| D6  | Keys match case-insensitively and ignore `_`, `-` and spaces. A sensitive key replaces its whole subtree.                                                                                | One configured name covers the common spellings; a secret nested under a sensitive key cannot survive.                        |
| D7  | Regular expressions use RE2 (`regexp`), are compiled once in `Build`, and replace each match, not the whole string.                                                                      | No catastrophic backtracking; no compile cost per request.                                                                    |
| D8  | Limits bound the work per value: depth 32, nodes 10,000, string 64 KiB (configurable). A value that reaches a limit is replaced.                                                         | A hostile or accidental huge value must not stall a response.                                                                 |
| D9  | A process-wide default scrubber is available (`SetDefaultScrubber`); a wrapper opts out with `WithScrubber(nil)` or `WithoutScrubbing`.                                                  | A safety net for a `WithScrubber` call someone forgot.                                                                        |
| D10 | `MustBuild` panics on an invalid configuration.                                                                                                                                          | A bad pattern in a package-level scrubber fails at start-up, never at request time.                                           |

## 3. Design

### 3.1 Which scrubber applies

```mermaid
flowchart TD
    A[serialize or print wrapper] --> B{wrapper has its own scrubber?}
    B -- yes --> S[use it]
    B -- no --> C{WithScrubber nil / WithoutScrubbing?}
    C -- yes --> N[no scrubbing]
    C -- no --> D{default scrubber installed?}
    D -- yes --> S2[use the default]
    D -- no --> N
```

The scrubber's ID is part of the response cache key, so a cached serialization is never reused with a different scrubber.

### 3.2 Walk

```mermaid
flowchart TD
    V[value] --> T{type}
    T -- map / slice / array / pointer --> R[walk by reflection, copy only changed nodes]
    T -- struct or custom marshaler --> J[JSON round trip, then walk the result]
    T -- string --> X[apply regex, check size limit]
    T -- chan / func / unsupported --> P[placeholder]
    R --> K{key sensitive?}
    K -- yes --> P
    K -- no --> V
    R --> L{cycle, depth or node limit?}
    L -- yes --> P
```

The walk follows what `encoding/json` would emit, so a field JSON does not output (`json:"-"`, unexported) is not a leak. A panic anywhere replaces the whole value with the placeholder.

### 3.3 Output paths

The scrubbed view is used wherever the wrapper is serialized or printed: `JSON` and its variants, `Respond`, every Write method, `Dump`, `String`, `Error`, `Logging`, `Slogging`, SSE envelopes and the Doc methods. A wrapper without a scrubber returns the stored value itself and pays only a nil check.

Not scrubbed: the response body, and the accessors that return the caller's own data (`Debugging`, the `JSONDebugging*` family, `Cause`).

## 4. Limits

The scrubber cannot catch a secret that is encoded (base64), split across fields, held in an unexported struct field, or that matches no configured key or pattern. A secret inside a string is found only by a regular expression; put the parsed value in `debug` so keys can match. A changed struct comes out with its keys sorted. A very large value is marshaled in full before it is checked.

## 5. Pooling

`Release` clears the scrubber reference. One shared scrubber is safe across pooled wrappers (example `57`, run with `-race`).

## 6. Operations

| Symptom                                    | Check                                                                                                                                                |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------- |
| A value is not redacted                    | The key is listed (remember `X-API-Key` normalizes to `xapikey`), or a pattern matches; the field is inside the scope; the value is not in the body. |
| A value shows the placeholder unexpectedly | A limit was reached, or the type is unsupported; read the limits in section 2 (D8).                                                                  |
| `Build` returns an error                   | It lists every invalid pattern with its index.                                                                                                       |
| Redaction is missing for one wrapper       | `WithScrubber(nil)` or `WithoutScrubbing` was called on it.                                                                                          |
