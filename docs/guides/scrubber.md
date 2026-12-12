# Scrubber

> Redact sensitive values (passwords, tokens, emails) from the `debug` data and error text of a replify response before it reaches a client or a log.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

A scrubber is a best-effort second line of defense. It does not replace never logging secrets: it cannot catch a secret that is encoded, split across fields, or that matches no configured key or pattern.

## Prerequisites

- Go 1.24 or later.
- The module: `github.com/polarixa/replify` (standard library only, no other dependency).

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
	"encoding/json"
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func main() {
	scrubber := replify.NewScrubberConfig().
		RedactKeys(replify.DefaultSensitiveKeys()...).
		MustBuild()

	rec := httptest.NewRecorder()
	replify.New().WithScrubber(scrubber).
		BadRequest().
		WithMessage("invalid user").
		WithDebuggingKV("request_headers", map[string]string{
			"Authorization": "Bearer example-token",
			"Accept":        "application/json",
		}).
		WriteJSON(rec)

	var out struct {
		Debug map[string]any `json:"debug"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		panic(err)
	}
	fmt.Println(out.Debug["request_headers"])
}
```

Output:

```text
map[Accept:application/json Authorization:[REDACTED]]
```

## Usage

### Build one scrubber and share it

Build once at start-up. A built `Scrubber` is immutable and safe for concurrent use; `MustBuild` panics on a bad pattern, so the mistake shows at start-up and not at request time.

```go
var scrubber = replify.NewScrubberConfig().
	RedactKeys(replify.DefaultSensitiveKeys()...).
	RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`). // emails
	MustBuild()
```

### Install a process-wide safety net

```go
replify.SetDefaultScrubber(scrubber) // call once at start-up
```

A wrapper without its own scrubber uses the default. A wrapper opts out with `WithScrubber(nil)` or `WithoutScrubbing()`.

### Choose what is scrubbed

The default scope is `debug` and the issue message. Widen it with `WithScope`:

```go
replify.NewScrubberConfig().
	RedactKeys("password").
	WithScope(replify.ScrubDebug, replify.ScrubIssue, replify.ScrubMessage, replify.ScrubMeta).
	MustBuild()
```

## Configuration

| Method                                  | Default            | Purpose                               |
| --------------------------------------- | ------------------ | ------------------------------------- |
| `RedactKeys(keys...)`                   | none               | Exact key names, at any depth         |
| `RedactKeysContaining(fragments...)`    | none               | Keys that contain a fragment          |
| `RedactRegex(patterns...)`              | none               | RE2 patterns applied to string values |
| `WithRedactPlaceholder(s)`              | `[REDACTED]`       | Replacement text                      |
| `WithScope(fields...)`                  | debug + issue      | Parts of the response to scrub        |
| `WithLimits(depth, nodes, stringBytes)` | 32, 10,000, 64 KiB | Work bounds per value                 |

## Behavior to know

- Keys match ignoring case and the separators `_`, `-` and space. `X-API-Key` is the key `xapikey`: list it as well.
- A sensitive key replaces its whole subtree.
- The response **body is never scrubbed**.
- A value the scrubber cannot process (a cycle, too deep, too large, an unsupported type, a panic) is replaced by the placeholder, never left as it was.
- `Debugging()`, the `JSONDebugging*` family and `Cause()` return your own data and are not scrubbed.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (programs marked **race** were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. A public API with a process-wide scrubber

A signup endpoint puts the request headers and body in `debug` while the team develops. The scrubber is installed once, in `init`, so the handler does not call `WithScrubber` and still cannot leak. Keys (`Authorization`, `password`) are redacted by name; the email inside the free-form `contact` value is found by a regular expression.

```go
// A public API that installs one process-wide scrubber at start-up, so a handler that puts the whole
// request in debug while developing cannot leak credentials, even if it forgets WithScrubber.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func init() {
	replify.SetDefaultScrubber(replify.NewScrubberConfig().
		RedactKeys(replify.DefaultSensitiveKeys()...).
		RedactRegex(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`). // email addresses inside strings
		MustBuild())
}

func createUser(rw http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	if body["email"] == nil { // validation failure: help the developer with the request details
		replify.New().BadRequest().
			WithMessage("email is required").
			WithDebuggingKV("headers", r.Header).
			WithDebuggingKV("body", body).
			WriteJSON(rw)
		return
	}
	replify.New().Created().WithBody(map[string]string{"status": "created"}).WriteJSON(rw)
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(createUser))
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(
		`{"name":"Ada","password":"hunter2","contact":"ada@example.com"}`))
	req.Header.Set("Authorization", "Bearer example-token")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)

	var out struct {
		Debug map[string]any `json:"debug"`
	}
	_ = json.Unmarshal(raw, &out)
	headers := out.Debug["headers"].(map[string]any)
	body := out.Debug["body"].(map[string]any)

	fmt.Println("status:", res.StatusCode)
	fmt.Println("Authorization:", headers["Authorization"])
	fmt.Println("password:", body["password"])
	fmt.Println("contact:", body["contact"])
	fmt.Println("name kept:", body["name"])
	for _, secret := range []string{"example-token", "hunter2", "ada@example.com"} {
		fmt.Printf("%q leaked: %v\n", secret, strings.Contains(string(raw), secret))
	}
}
```

Output:

```text
status: 400
Authorization: [REDACTED]
password: [REDACTED]
contact: [REDACTED]
name kept: Ada
"example-token" leaked: false
"hunter2" leaked: false
"ada@example.com" leaked: false
```

Take-away: redaction works on the parsed body (a map). A body kept as a raw string can only be matched by regular expressions.

### 2. Credentials inside an error message

A database driver puts the connection string, with its password, in the error text. The text becomes the issue message of the response, so a regular expression removes the credentials before a client or a log line sees them.

```go
// A database error whose text contains the connection string. The error text becomes the issue message of
// the response; a regex removes the credentials before the client (or a log line) sees them.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func main() {
	scrubber := replify.NewScrubberConfig().
		RedactRegex(`//[^:/@\s]+:[^@\s]+@`). // user:password@ inside a URL
		WithRedactPlaceholder("//***@").
		MustBuild()

	dbErr := errors.New(`dial postgres://app:s3cret-pw@db.internal:5432/shop: connection refused`)

	rec := httptest.NewRecorder()
	replify.New().WithScrubber(scrubber).
		InternalServerError().
		WithMessage("could not load orders").
		WithErrorAck(fmt.Errorf("query orders: %w", dbErr)).
		WriteJSON(rec)

	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	issue := out["issue"].(map[string]any)["message"]

	fmt.Println("status:", rec.Code)
	fmt.Println("issue message:", issue)
	fmt.Println("password leaked:", strings.Contains(rec.Body.String(), "s3cret-pw"))
}
```

Output:

```text
status: 500
issue message: dial postgres://***@db.internal:5432/shop: connection refused
password leaked: false
```

Take-away: `RedactRegex` replaces each match, not the whole string, so the useful part of the message stays.

### 3. Per-route policy: default, opt-out and wider scope

Public routes use the process-wide scrubber. An internal admin route, behind your own authentication, opts out with `WithoutScrubbing`. A route that builds its message from user input uses a scrubber with a wider scope that also covers the message.

```go
// Per-route policy: public routes use the process-wide scrubber, an internal admin route opts out with
// WithoutScrubbing, and a stricter scrubber also covers the top-level message.
package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func debugOf(rec *httptest.ResponseRecorder) any {
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out["debug"]
}

func main() {
	base := replify.NewScrubberConfig().RedactKeys("api_key").MustBuild()
	replify.SetDefaultScrubber(base)
	defer replify.SetDefaultScrubber(nil)

	// 1. Public route: the default scrubber applies.
	rec := httptest.NewRecorder()
	replify.New().BadRequest().WithDebuggingKV("api_key", "key-123").WithDebuggingKV("page", 2).WriteJSON(rec)
	fmt.Println("public:  ", debugOf(rec))

	// 2. Internal admin route, behind your own authentication: the full detail is useful, so opt out.
	rec = httptest.NewRecorder()
	replify.New().WithoutScrubbing().BadRequest().WithDebuggingKV("api_key", "key-123").WriteJSON(rec)
	fmt.Println("admin:   ", debugOf(rec))

	// 3. A route whose message is built from user input: widen the scope to the message too.
	strict := replify.NewScrubberConfig().
		RedactRegex(`token=\S+`).
		WithScope(replify.ScrubDebug, replify.ScrubMessage).
		MustBuild()
	rec = httptest.NewRecorder()
	replify.New().WithScrubber(strict).BadRequest().WithMessage("callback failed for token=abc123 on retry").WriteJSON(rec)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	fmt.Println("message: ", out["message"])
}
```

Output:

```text
public:   map[api_key:[REDACTED] page:2]
admin:    map[api_key:key-123]
message:  callback failed for [REDACTED] on retry
```

Take-away: a wrapper's own scrubber wins over the default, `WithScrubber(nil)` or `WithoutScrubbing` turns it off for that wrapper, and the scope decides which fields are covered.

## Troubleshooting

| Symptom                                    | Check                                                                                                                                                                                                      |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A value is not redacted                    | The key is listed (mind `X-API-Key`) or a pattern matches; the field is in scope; the value is not in the body. A secret inside a string needs a regex; put the parsed value in `debug` so keys can match. |
| A value shows the placeholder unexpectedly | A limit was reached or the type is unsupported.                                                                                                                                                            |
| `Build` returns an error                   | It lists every invalid pattern with its index.                                                                                                                                                             |
| One wrapper is not scrubbed                | `WithScrubber(nil)` or `WithoutScrubbing()` was called on it.                                                                                                                                              |

## More

- [API reference](../api/scrubber.md) · [Design](../design/scrubber.md)
- Runnable examples: `examples/46_scrub_quickstart` to `examples/57_scrub_concurrent_pooled`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
