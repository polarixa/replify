# Signatures

> Sign a JSON response or request body with an HMAC, and verify it on the other side: tamper detection, timestamps and max age, signed headers, and optional replay protection.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

## Prerequisites

- Go 1.24 or later.
- Standard library only.
- A shared secret known to the signer and the verifier. Read it from your secret store; do not hard-code it.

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

	"github.com/polarixa/replify"
)

func main() {
	config := replify.NewSignatureConfig("example-secret")

	signed := replify.New().OK().WithBody(map[string]string{"order": "A-1001"}).
		ApplySignature(config)

	// Verify the same wrapper, then a copy whose body was changed.
	fmt.Println("untouched valid:", signed.VerifySignature(config))

	tampered := signed.Clone().WithBody(map[string]string{"order": "A-9999"})
	fmt.Println("tampered valid: ", tampered.VerifySignature(config))
}
```

Output:

```text
untouched valid: true
tampered valid:  false
```

## Usage

### Sign a response and write it

```go
config := replify.NewSignatureConfig(secret).
	WithIgnoringSignatureFields("debug"). // not signed
	WithIgnoringResponseFields("debug")   // not sent

replify.New().OK().WithBody(order).WriteJSONSignature(rw, config)
```

`WriteJSONSignature` puts the signature in the JSON envelope. `WriteJSONSignatureHeader` sends it in the `X-Signature*` headers instead. `WriteJSONSignatureFromRequest` also signs the request headers listed in the config.

### Verify a received JSON body

```go
w, err := replify.UnwrapJSON(string(raw))
if err != nil {
	return err
}
if !w.VerifySignature(config, "debug") {
	// reject
}
```

### Verify from request headers

```go
if !w.VerifySignatureHeader(r, config) { // reads X-Signature, -Algorithm, -Timestamp, -Nonce
	// reject
}
```

### Low level

`GenerateSignature(config, body)`, `GenerateSignatureFromRequest(r, config, body)`, `VerifySignature(config, body, provided)`, `VerifySignatureFromRequest(r, config, body, provided)` and `SignatureFromHeader(header)` work on raw bytes. Each returns a wrapper that describes the outcome.

## Configuration

`NewSignatureConfig(secret)` defaults:

| Setting                         | Default       | Change with                 |
| ------------------------------- | ------------- | --------------------------- |
| Algorithm                       | `HMAC-SHA256` | `WithAlgorithm`             |
| Timestamp                       | included      | `WithIncludeTimestamp`      |
| Max age                         | 5 minutes     | `WithMaxAge`                |
| Clock skew (future timestamps)  | 30 seconds    | `WithMaxClockSkew`          |
| Canonicalize JSON               | off           | `EnableCanonicalize`        |
| Signed request headers          | none          | `WithHeader`, `WithHeaders` |
| Legacy `HMAC-SHA1` / `HMAC-MD5` | rejected      | `EnableLegacyAlgorithms`    |
| Replay protection               | off           | `EnableReplayProtection`    |

Algorithms: `HMACSHA256`, `HMACSHA224`, `HMACSHA384`, `HMACSHA512`, `HMACSHA512_256`, and the legacy `HMACSHA1` and `HMACMD5`.

## Replay protection

Off by default. When on, the signer adds a random single-use nonce (signed, and sent in `X-Signature-Nonce`), and the verifier accepts each nonce once for max age plus the clock skew.

```go
config := replify.NewSignatureConfig(secret).EnableReplayProtection()
```

- Both sides must enable it. It needs a positive max age, timestamps and a nonce store.
- The default store is in memory and per process. **With several instances, supply a shared store**: implement `NonceStore` (`SeenOrMark(nonce string, ttl time.Duration) (alreadySeen bool, err error)`, an atomic test-and-set) and pass it with `WithNonceStore`.
- A missing nonce, a reused nonce or a store error rejects the request.

## Behavior to know

- Verification order: config, headers check, signature present, algorithm, expiry, nonce present, HMAC (constant-time compare), nonce store. Failures are 400 (bad config or input) or 401 (not authentic).
- The `signature` field is always left out of the signed bytes.
- A signature's `Expiry` (from `WithTimeDuration`) is carried but **not enforced** by any verification path; lifetime is governed by max age and clock skew.
- `VerifySignature` (body only) rejects a config that has headers to sign; use `VerifySignatureFromRequest`.

## Real-world cases

Each program is complete: save it as `main.go` in a module that requires replify and run `go run .` (programs marked **race** were also run with `go run -race .`). The output under each program is what it printed when it was run for this guide.

### 1. A webhook sender and receiver (race)

The sender signs the exact bytes it posts and sends the signature in the `X-Signature*` headers. The receiver verifies the raw body before any business logic: a changed body and a wrong secret both get a 401.

```go
// A webhook sender and receiver that share a secret. The sender signs the exact bytes it posts and sends
// the signature in headers; the receiver verifies the raw body, so a changed body or a wrong secret is
// answered with 401 before any business logic runs.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"

	"github.com/polarixa/replify"
)

const secret = "whsec-example" // read it from your secret store in a real service

func receiver(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	config := replify.NewSignatureConfig(secret)

	provided := replify.SignatureFromHeader(r.Header) // X-Signature, -Algorithm, -Timestamp
	if ok, res := replify.VerifySignature(config, body, provided); !ok {
		res.WriteJSON(rw) // 400 or 401, with the reason in the message
		return
	}
	replify.New().OK().WithMessage("webhook accepted").WriteJSON(rw)
}

// send signs body with signingSecret, then posts postedBody (which can differ, to simulate tampering).
func send(url, signingSecret string, body, postedBody []byte) string {
	sig, res := replify.GenerateSignature(replify.NewSignatureConfig(signingSecret), body)
	if res.IsError() {
		panic(res.Cause())
	}
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(postedBody))
	req.Header.Set(replify.HeaderXSignature.String(), sig.Value())
	req.Header.Set(replify.HeaderXSignatureAlgorithm.String(), sig.Algorithm().String())
	req.Header.Set(replify.HeaderXSignatureTimestamp.String(), strconv.FormatInt(sig.Timestamp(), 10))

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out struct{ Message string }
	_ = json.Unmarshal(raw, &out)
	return fmt.Sprintf("%d %s", resp.StatusCode, out.Message)
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(receiver))
	defer srv.Close()

	event := []byte(`{"event":"invoice.paid","amount":1200}`)
	fmt.Println("valid:        ", send(srv.URL, secret, event, event))
	fmt.Println("tampered body:", send(srv.URL, secret, event, []byte(`{"event":"invoice.paid","amount":1}`)))
	fmt.Println("wrong secret: ", send(srv.URL, "another-secret", event, event))
}
```

Output:

```text
valid:         200 webhook accepted
tampered body: 401 signature verification failed: value mismatch or timestamp tampered
wrong secret:  401 signature verification failed: value mismatch or timestamp tampered
```

Take-away: verify the raw bytes you received, not a re-marshaled copy, and read the secret from your secret store.

### 2. Replay protection across two instances (race)

A captured, validly signed request is sent again. With the default per-process nonce store, instance A rejects the replay but instance B accepts it. A shared `NonceStore` (in memory here; use Redis or a database in production) makes B reject it too.

```go
// Replay protection with two receiver instances behind a load balancer. With the default per-process nonce
// store, a captured request that was accepted by instance A is accepted again by instance B. A shared
// NonceStore (here in memory; use Redis or a database in production) closes that gap.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"

	"github.com/polarixa/replify"
)

const secret = "whsec-example"

// sharedStore is an atomic test-and-set, as the NonceStore contract requires.
type sharedStore struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

func (s *sharedStore) SeenOrMark(nonce string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.seen[nonce]; ok && time.Now().Before(exp) {
		return true, nil
	}
	s.seen[nonce] = time.Now().Add(ttl)
	return false, nil
}

func instance(config *replify.SignatureConfig) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if ok, res := replify.VerifySignature(config, body, replify.SignatureFromHeader(r.Header)); !ok {
			res.WriteJSON(rw)
			return
		}
		replify.New().OK().WriteJSON(rw)
	}))
}

// captured is one signed request, sent more than once, like an attacker replaying it.
type captured struct {
	body    []byte
	headers map[string]string
}

func capture() captured {
	body := []byte(`{"event":"payment.captured","amount":500}`)
	sig, res := replify.GenerateSignature(replify.NewSignatureConfig(secret).EnableReplayProtection(), body)
	if res.IsError() {
		panic(res.Cause())
	}
	return captured{body, map[string]string{
		replify.HeaderXSignature.String():          sig.Value(),
		replify.HeaderXSignatureAlgorithm.String(): sig.Algorithm().String(),
		replify.HeaderXSignatureTimestamp.String(): strconv.FormatInt(sig.Timestamp(), 10),
		replify.HeaderXSignatureNonce.String():     sig.Nonce(),
	}}
}

func (c captured) post(url string) int {
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(c.body))
	for k, v := range c.headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func scenario(name string, a, b *replify.SignatureConfig) {
	srvA, srvB := instance(a), instance(b)
	defer srvA.Close()
	defer srvB.Close()

	req := capture()
	fmt.Printf("%s\n  first request to A: %d\n  same request to A:  %d\n  same request to B:  %d\n",
		name, req.post(srvA.URL), req.post(srvA.URL), req.post(srvB.URL))
}

func main() {
	own := func() *replify.SignatureConfig { return replify.NewSignatureConfig(secret).EnableReplayProtection() }
	scenario("per-process stores (default):", own(), own())

	shared := &sharedStore{seen: map[string]time.Time{}}
	withShared := func() *replify.SignatureConfig { return own().WithNonceStore(shared) }
	scenario("shared store:", withShared(), withShared())
}
```

Output:

```text
per-process stores (default):
  first request to A: 200
  same request to A:  401
  same request to B:  200
shared store:
  first request to A: 200
  same request to A:  401
  same request to B:  401
```

Take-away: with more than one instance, replay protection needs a shared store. `SeenOrMark` must be an atomic test-and-set.

### 3. Binding a header into the signature (multi-tenant API) (race)

The `X-Tenant-ID` header is part of the signed payload. The same signed request replayed for another tenant, or without the header, fails.

```go
// A multi-tenant API that binds the X-Tenant-ID header into the signature. A signed request that is
// replayed for another tenant, or sent without the header, fails verification.
package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"

	"github.com/polarixa/replify"
)

const secret = "tenant-api-secret"

func config() *replify.SignatureConfig {
	return replify.NewSignatureConfig(secret).WithHeader("X-Tenant-ID")
}

func receiver(rw http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	// SignatureFromHeader reads only the four X-Signature* headers. The values of the signed headers are
	// not among them, so add what this request carries; the HMAC then binds exactly those values.
	provided := replify.SignatureFromHeader(r.Header)
	for _, name := range config().HeadersToSign() {
		provided.WithHeader(name, r.Header.Get(name))
	}
	ok, res := replify.VerifySignatureFromRequest(r, config(), body, provided)
	if !ok {
		res.WriteJSON(rw)
		return
	}
	replify.New().OK().WithMessage("tenant " + r.Header.Get("X-Tenant-ID") + " accepted").WriteJSON(rw)
}

// signedRequest signs body together with the tenant header of the outgoing request.
func signedRequest(url, tenant string, body []byte) *http.Request {
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Header.Set("X-Tenant-ID", tenant)
	sig, res := replify.GenerateSignatureFromRequest(req, config(), body)
	if res.IsError() {
		panic(res.Cause())
	}
	req.Header.Set(replify.HeaderXSignature.String(), sig.Value())
	req.Header.Set(replify.HeaderXSignatureAlgorithm.String(), sig.Algorithm().String())
	req.Header.Set(replify.HeaderXSignatureTimestamp.String(), strconv.FormatInt(sig.Timestamp(), 10))
	return req
}

func do(label string, req *http.Request) {
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		panic(err)
	}
	res.Body.Close()
	fmt.Printf("%-34s %d\n", label, res.StatusCode)
}

func main() {
	srv := httptest.NewServer(http.HandlerFunc(receiver))
	defer srv.Close()
	body := []byte(`{"action":"export"}`)

	do("signed for tenant acme:", signedRequest(srv.URL, "acme", body))

	otherTenant := signedRequest(srv.URL, "acme", body)
	otherTenant.Header.Set("X-Tenant-ID", "globex") // replayed against another tenant
	do("same request, tenant changed:", otherTenant)

	noTenant := signedRequest(srv.URL, "acme", body)
	noTenant.Header.Del("X-Tenant-ID")
	do("same request, header removed:", noTenant)
}
```

Output:

```text
signed for tenant acme:            200
same request, tenant changed:      401
same request, header removed:      401
```

Gotcha: `VerifySignatureFromRequest` reads the signed header values from the signature you pass in, and `SignatureFromHeader` reads only the four `X-Signature*` headers. A receiver that uses header transport must add the signed header values itself, as the program does with `provided.WithHeader`.

## Troubleshooting

| Symptom                                   | Check                                                                                                                                                 |
| ----------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| 400 legacy algorithm disabled             | The config uses `HMACSHA1` or `HMACMD5`; switch algorithm or call `EnableLegacyAlgorithms()`.                                                         |
| 401 `signature has expired`               | Older than max age, or the signer's clock is ahead by more than the skew. Compare clocks; adjust `WithMaxAge` or `WithMaxClockSkew`.                  |
| 401 value mismatch                        | The body, a signed header, the secret, the timestamp or the nonce differs between the two sides; check the ignore lists and canonicalization on both. |
| 401 nonce missing or replay detected      | Both sides must enable replay protection; a repeated request is rejected by design.                                                                   |
| 400 `headers are configured to be signed` | Use `VerifySignatureFromRequest`.                                                                                                                     |

## More

- [API reference](../api/signature.md) · [Design](../design/signature.md)
- Runnable examples: `examples/04_signature`, `examples/16_signed_webhook`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
