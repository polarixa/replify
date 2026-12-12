# Gzip compression

> Opt-in gzip compression of replify responses: JSON, binary, file and error responses, with correct `Accept-Encoding`, `Vary`, `Content-Length` and `ETag` handling.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

Nothing is compressed unless you enable it, and a wrapper without it behaves as before.

> **Status:** unreleased. Gzip is not part of v1.0.61; it is on the `feat/gzip-compression` branch.

## Prerequisites

- Go 1.24 or later.
- Standard library only (`compress/gzip`, `net/http`); no other dependency.
- The request: gzip reads `Accept-Encoding` from it, so the handler must call `WithRequest(r)`.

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
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

func main() {
	r := httptest.NewRequest(http.MethodGet, "/users", nil)
	r.Header.Set("Accept-Encoding", "gzip")

	rw := httptest.NewRecorder()
	replify.New().OK().
		WithRequest(r).
		WithBody(strings.Repeat("hello ", 200)).
		WithGzip().
		Write(rw)

	zr, err := gzip.NewReader(rw.Body)
	if err != nil {
		panic(err)
	}
	plain, _ := io.ReadAll(zr)
	fmt.Println("Content-Encoding:", rw.Header().Get("Content-Encoding"))
	fmt.Println("Vary:", rw.Header().Get("Vary"))
	fmt.Println("decoded contains body:", strings.Contains(string(plain), "hello hello"))
}
```

Output:

```text
Content-Encoding: gzip
Vary: Accept-Encoding
decoded contains body: true
```

## Usage

### In an HTTP handler

```go
func ListUsers(rw http.ResponseWriter, r *http.Request) {
	replify.New().OK().
		WithRequest(r). // required: no request, no compression
		WithBody(users).
		WithGzip().
		Write(rw)
}
```

### Choose a level

```go
w.WithGzipLevel(gzip.BestSpeed) // also enables gzip
```

Valid levels: `-2` (`HuffmanOnly`), `-1` (`DefaultCompression`, the default), `0` to `9`. An invalid level records `ErrGzipInvalidLevel` (read it with `Cause()`) and keeps the previous setting.

### With `Wrap` options

```go
replify.Wrap(replify.WithStatusCode(replify.OK), replify.WithRequest(r), replify.WithBody(v), replify.WithGzip()).Write(rw)
```

### Files

`ServeFile(rw, r)` takes the request itself. It compresses a full download, and leaves `Range` (206), 416, 304 and `HEAD` responses plain.

## What happens

| Situation                                                                                      | Result                                                                                                         |
| ---------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------- |
| Client accepts gzip (`gzip`, `x-gzip`, `br, gzip`, `*`)                                        | Compressed: `Content-Encoding: gzip`, no `Content-Length` set by replify, `Vary: Accept-Encoding`, weak `ETag` |
| `gzip;q=0`, no header, malformed `q`                                                           | Plain, `Vary` added                                                                                            |
| No request attached                                                                            | Plain, no `Vary`                                                                                               |
| `HEAD`, `1xx`, `204`, `206`, `304`, empty body                                                 | Plain                                                                                                          |
| `Content-Encoding` or `Content-Range` already set                                              | Plain                                                                                                          |
| Already-compressed type (images, audio, video, archives, PDF, WOFF fonts, `text/event-stream`) | Plain                                                                                                          |

## Limitations

- SSE and `StreamingWrapper` are never compressed.
- `WriteFile` loses any `sendfile`-style optimization.
- No minimum-size threshold: for a few hundred bytes gzip costs CPU for little gain.
- A proxy or CDN that also compresses may double the work; compress in one place.
- **Security:** compressing a response that mixes secrets with attacker-influenced content over TLS can enable BREACH-style attacks. Do not enable it for such responses.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (programs marked **race** were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. One compression policy for every handler

Handlers build their responses with `Wrap`, and a shared function returns the options every handler uses: the request and the gzip level. The policy (here `BestSpeed`) changes in one place. JSON and CSV are compressed; the PNG is left alone because it is already compressed, but it still carries `Vary` because gzip was enabled.

```go
// An API where every handler gets compression from one shared set of options, so the policy lives in one
// place: JSON and CSV are compressed, a PNG is left alone.
package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

// common returns the options every handler shares. Change the policy here (for example the level) once.
func common(r *http.Request) []replify.ROption {
	return []replify.ROption{
		replify.WithStatusCode(replify.OK),
		replify.WithRequest(r),
		replify.WithGzipLevel(gzip.BestSpeed),
	}
}

func users(rw http.ResponseWriter, r *http.Request) {
	list := make([]map[string]any, 200)
	for i := range list {
		list[i] = map[string]any{"id": i, "name": fmt.Sprintf("user-%03d", i), "role": "member"}
	}
	replify.Wrap(append(common(r), replify.WithBody(list))...).Write(rw)
}

func report(rw http.ResponseWriter, r *http.Request) {
	csv := []byte(strings.Repeat("2026-12-12,orders,1042,OK\n", 400))
	replify.Wrap(append(common(r), replify.WithBody(csv))...).Filename("report.csv").Write(rw)
}

func logo(rw http.ResponseWriter, r *http.Request) {
	png := bytes.Repeat([]byte{0x89, 'P', 'N', 'G'}, 500)
	replify.Wrap(append(common(r), replify.WithBody(png))...).Filename("logo.png").Write(rw)
}

var client = &http.Client{Transport: &http.Transport{DisableCompression: true}}

func get(url, acceptEncoding string) (*http.Response, []byte) {
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	res, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res, raw
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/users", users)
	mux.HandleFunc("/report.csv", report)
	mux.HandleFunc("/logo.png", logo)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/users", "/report.csv", "/logo.png"} {
		_, plain := get(srv.URL+path, "")
		res, wire := get(srv.URL+path, "gzip")
		fmt.Printf("%-12s status=%d encoding=%-4q smaller=%-5v vary=%q type=%q\n",
			path, res.StatusCode, res.Header.Get("Content-Encoding"), len(wire) < len(plain),
			res.Header.Get("Vary"), res.Header.Get("Content-Type"))
	}
}
```

Output:

```text
/users       status=200 encoding="gzip" smaller=true  vary="Accept-Encoding" type="application/json; charset=utf-8"
/report.csv  status=200 encoding="gzip" smaller=true  vary="Accept-Encoding" type="text/csv; charset=utf-8"
/logo.png    status=200 encoding=""   smaller=false vary="Accept-Encoding" type="image/png"
```

Take-away: `WithGzipLevel` also enables gzip, and the content-type skip list needs no code in the handler.

### 2. Compress only large responses

There is no minimum-size option. A project that does not want to compress tiny bodies measures the response in the handler (`JSONBytes`) and enables gzip above a threshold.

```go
// There is no minimum-size option, so a project that does not want to compress tiny bodies decides in the
// handler: it measures the response and enables gzip only above a threshold.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

const minGzipBytes = 1024

func respond(rw http.ResponseWriter, r *http.Request, body any) {
	w := replify.New().OK().WithRequest(r).WithBody(body)
	if len(w.JSONBytes()) >= minGzipBytes {
		w.WithGzip()
	}
	w.Write(rw)
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(rw http.ResponseWriter, r *http.Request) {
		respond(rw, r, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("/catalog", func(rw http.ResponseWriter, r *http.Request) {
		respond(rw, r, strings.Repeat("catalog entry ", 300))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	for _, path := range []string{"/health", "/catalog"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		res, err := client.Do(req)
		if err != nil {
			panic(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		fmt.Printf("%-9s wire=%4d bytes encoding=%q vary=%q\n", path, len(raw), res.Header.Get("Content-Encoding"), res.Header.Get("Vary"))
	}
}
```

Output:

```text
/health   wire= 245 bytes encoding="" vary=""
/catalog  wire= 232 bytes encoding="gzip" vary="Accept-Encoding"
```

Take-away: a response where gzip was not enabled has no `Vary: Accept-Encoding`, as `/health` shows. That is correct when the URL always returns the same representation; if a cache sits in front and a URL can cross the threshold, set `Vary` yourself.

### 3. A large export streamed with `WriteFile`

A CSV export of 60,000 rows is served from disk with `FileAttachment`. It is compressed on the fly at `BestSpeed`, so the server spends little CPU, and it is streamed, with no `Content-Length`, not buffered.

```go
// A large CSV export served with WriteFile: compressed on the fly at BestSpeed, so the server spends little
// CPU, and the response is streamed (no Content-Length) instead of buffered.
package main

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"

	"github.com/polarixa/replify"
)

func main() {
	dir, err := os.MkdirTemp("", "export-*")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, "orders.csv")
	var sb strings.Builder
	for i := 0; i < 60000; i++ {
		fmt.Fprintf(&sb, "%d,customer-%d,2026-12-12,PAID\n", i, i%500)
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		panic(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().
			WithRequest(r).
			FileAttachment(path, "orders.csv").
			WithGzipLevel(gzip.BestSpeed).
			Write(rw)
	}))
	defer srv.Close()

	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := client.Do(req)
	if err != nil {
		panic(err)
	}
	defer res.Body.Close()
	wire, _ := io.ReadAll(res.Body)

	zr, err := gzip.NewReader(strings.NewReader(string(wire)))
	if err != nil {
		panic(err)
	}
	plain, _ := io.ReadAll(zr)

	fmt.Println("status:", res.StatusCode)
	fmt.Println("encoding:", res.Header.Get("Content-Encoding"))
	fmt.Println("disposition:", res.Header.Get("Content-Disposition"))
	fmt.Println("streamed (no Content-Length):", res.ContentLength == -1)
	fmt.Println("decoded equals file:", string(plain) == sb.String())
	fmt.Println("compressed to less than a fifth:", len(wire)*5 < len(plain))
}
```

Output:

```text
status: 200
encoding: gzip
disposition: attachment; filename=orders.csv
streamed (no Content-Length): true
decoded equals file: true
compressed to less than a fifth: true
```

Take-away: memory stays bounded because the file streams through the compressor's fixed buffers. The `Content-Disposition` header is kept.

## Troubleshooting

| Symptom                                  | Check                                                                                                                                                    |
| ---------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Never compressed                         | `WithRequest(r)` is called; the client sends `Accept-Encoding` with gzip; the `Content-Type` is not in the skip list; the status is not 204, 206 or 304. |
| `Vary` is missing                        | No request attached, or gzip not enabled.                                                                                                                |
| `Cause()` returns an error after `Write` | The client went away, or a write failed after the headers were sent; the status cannot change.                                                           |
| A `Content-Length` shows up              | `net/http` adds the true compressed length for a small buffered body; replify never sets it.                                                             |

## More

- [API reference](../api/gzip.md) · [Design](../design/gzip.md)
- Runnable examples: `examples/58_gzip_quickstart` to `examples/67_gzip_sse_not_compressed`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
