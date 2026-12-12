# Object pool

> Reuse response wrappers on a hot path: `Acquire` instead of `New`, `Release` or `AutoRelease` when the response is written.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

Using the pool is optional. A wrapper that is never released is collected by the GC like any other, so forgetting to release is safe, only slower.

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
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func main() {
	rw := httptest.NewRecorder()

	// Acquire from the pool; AutoRelease returns it when Write finishes.
	res := replify.Acquire().
		OK().
		WithBody(map[string]string{"name": "Ada"}).
		AutoRelease().
		Write(rw)

	// res is a small detached result: status, header, message and error only.
	fmt.Println("status:", rw.Code, "error:", res.IsError())
}
```

Output:

```text
status: 200 error: false
```

## Usage

### Explicit release

```go
w := replify.Acquire()
defer w.Release()
w.OK().WithBody(user).WithMessage("Success").Write(rw)
```

### Automatic release

```go
replify.Acquire().OK().WithBody(user).AutoRelease().Write(rw)
```

The release runs when the outermost Write method returns (`Write`, `WriteJSON`, `WriteFile`, `ServeFile`, `WriteBinary`, `WriteJSONSignature*`), also when it fails or the `http.ResponseWriter` panics.

## Rules

- **Do not use a wrapper after `Release`.** That includes values that point into it: `Meta`, `Debugging`, `Respond`, an `SSEWriter` made by `SSE`, and an `R` made by `Reply`. Misuse is not detected, and the wrapper may already belong to another request.
- After `AutoRelease`, the Write method returns a **different, small wrapper** (status, header, message, error). Check `IsError` or `Cause` on it, not on the wrapper you wrote.
- `Release` is safe on nil, on a wrapper from `New` or `Clone` (nothing happens), and a second time (nothing happens).
- A wrapper is not safe for concurrent use. `Acquire` is.
- `AutoRelease` does not cover SSE: release that wrapper yourself after the stream ends.
- A recycled wrapper starts clean: no body, error, request, scrubber or gzip setting.

## What it saves

From the v1.0.60 release notes: per request, `Acquire` makes 2 allocations and 72 B against 4 and 456 B for `New`. The full `Write` path saves about 2 allocations, because JSON encoding dominates.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (programs marked **race** were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. A busy endpoint with `AutoRelease` (race)

A JSON endpoint takes its wrapper from the pool and releases it when `Write` finishes. 300 concurrent requests each check that the response carries their own data. Run it with `-race`.

```go
// A busy JSON endpoint on pooled wrappers: 300 concurrent requests, each response must carry its own
// data. Run with -race to check that no wrapper is shared between requests.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/polarixa/replify"
)

func getUser(rw http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.URL.Query().Get("id"))
	// AutoRelease returns the wrapper to the pool when Write finishes, also when Write fails.
	res := replify.Acquire().
		OK().
		WithMessage("user " + strconv.Itoa(id)).
		WithBody(map[string]any{"id": id, "name": "user-" + strconv.Itoa(id)}).
		AutoRelease().
		Write(rw)
	if res.IsError() { // the detached result carries the outcome
		fmt.Println("write failed:", res.Cause())
	}
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(getUser))
	defer srv.Close()

	var wg sync.WaitGroup
	var wrong, failed atomic.Int64
	for i := 0; i < 300; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			res, err := http.Get(srv.URL + "/?id=" + strconv.Itoa(id))
			if err != nil {
				failed.Add(1)
				return
			}
			defer res.Body.Close()
			raw, _ := io.ReadAll(res.Body)
			var out struct {
				Message string         `json:"message"`
				Data    map[string]any `json:"data"`
			}
			if json.Unmarshal(raw, &out) != nil || out.Message != "user "+strconv.Itoa(id) || int(out.Data["id"].(float64)) != id {
				wrong.Add(1)
			}
		}(i)
	}
	wg.Wait()
	fmt.Println("requests: 300 failed:", failed.Load(), "wrong body:", wrong.Load())
}
```

Output:

```text
requests: 300 failed: 0 wrong body: 0
```

Take-away: `AutoRelease` returns a small detached result; check `IsError` on that result, not on the wrapper you wrote.

### 2. A stream on a pooled wrapper (race)

`AutoRelease` does not cover SSE, because the wrapper lives as long as the stream. The handler releases it with `defer`, which runs after `SSEStream` returns. Three rounds reuse the pooled wrapper.

```go
// A streaming endpoint on a pooled wrapper. AutoRelease does not cover SSE, so the handler releases the
// wrapper itself, with defer, after the stream has ended.
package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func stream(rw http.ResponseWriter, r *http.Request) {
	w := replify.Acquire()
	defer w.Release() // runs after SSEStream returns, so the wrapper is never released mid-stream

	words := make(chan string)
	go func() {
		defer close(words)
		for _, word := range []string{"pooled", "wrappers", "stream", "too"} {
			select {
			case words <- word:
			case <-r.Context().Done():
				return
			}
		}
	}()

	replify.SSEStream(r.Context(), w.OK().SSE().WithEnvelope(replify.SSEEnvelopeNone), rw, words,
		func(word string) *replify.SSEEvent {
			return replify.NewSSEEvent().WithEvent("word").WithData(word)
		})
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(stream))
	defer srv.Close()

	for round := 1; round <= 3; round++ { // the same pooled wrapper is reused between rounds
		res, err := http.Get(srv.URL)
		if err != nil {
			panic(err)
		}
		var words []string
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				words = append(words, data)
			}
		}
		res.Body.Close()
		fmt.Printf("round %d: %s\n", round, strings.Join(words, " "))
	}
}
```

Output:

```text
round 1: pooled wrappers stream too
round 2: pooled wrappers stream too
round 3: pooled wrappers stream too
```

Take-away: release a streaming wrapper only after the stream has ended.

### 3. A panic while a wrapper is checked out (race)

A handler panics after it filled a pooled wrapper with private data. `Recovery` answers with a 500, `defer w.Release()` still runs during the panic, and 50 later responses are checked for leftovers. `Recovery` also logs each recovered panic with its stack; those log lines are left out of the output below.

```go
// A handler that panics while it holds a pooled wrapper. Recovery answers with a 500, defer still releases
// the wrapper, and the data that was in it never appears in a later response.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/boom", func(rw http.ResponseWriter, r *http.Request) {
		w := replify.Acquire()
		defer w.Release() // runs during the panic, so the wrapper still goes back to the pool
		w.OK().WithMessage("private message of a failed request").WithDebuggingKV("card", "4111-1111")
		panic("something went wrong")
	})
	mux.HandleFunc("/clean", func(rw http.ResponseWriter, r *http.Request) {
		replify.Acquire().OK().WithBody("ok").AutoRelease().Write(rw)
	})
	srv := httptest.NewServer(replify.Recovery()(mux))
	defer srv.Close()

	leaks := 0
	for i := 0; i < 50; i++ {
		get(srv.URL + "/boom")
		_, body := get(srv.URL + "/clean")
		if strings.Contains(body, "private message") || strings.Contains(body, "4111") {
			leaks++
		}
	}
	status, _ := get(srv.URL + "/boom")
	fmt.Println("status of the panicking handler:", status)
	fmt.Println("responses that leaked earlier data:", leaks)
}

func get(url string) (int, string) {
	res, err := http.Get(url)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(raw)
}
```

Output:

```text
status of the panicking handler: 500
responses that leaked earlier data: 0
```

Take-away: pair `Acquire` with `defer Release` whenever code between them can panic.

## Troubleshooting

| Symptom                                                      | Check                                                                                                    |
| ------------------------------------------------------------ | -------------------------------------------------------------------------------------------------------- |
| Wrong data appears in a response                             | A wrapper, or a value that points into it, was used after `Release`. Run the handler tests with `-race`. |
| The result of an `AutoRelease` Write has no body or metadata | Expected: it carries only status, header, message and error. Read what you need before calling Write.    |

## More

- [API reference](../api/pool.md) · [Design](../design/pool.md)
- Runnable examples: `examples/43_pool_acquire_release`, `44_pool_autorelease`, `45_pool_concurrent_handler`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
