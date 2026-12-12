# Design: response and request signatures

|               |                                                                                                                                     |
| ------------- | ----------------------------------------------------------------------------------------------------------------------------------- |
| **Status**    | Accepted; hardened in v1.0.58 (2026-11-22: legacy algorithms, clock skew, replay protection), expiry change in v1.0.59 (2026-12-08) |
| **Date**      | 2026-12-12                                                                                                                          |
| **Version**   | Document v1.0, describes replify v1.0.61                                                                                            |
| **Audience**  | Maintainers of `signature.go`; services that sign webhooks or responses and services that verify them                               |
| **Review**    | Not yet peer reviewed                                                                                                               |
| **Reference** | [API reference](../api/signature.md) · examples `04` and `16` · source `signature.go`, `utilities.go`                               |

## 1. Problem

A receiver of a JSON response or webhook needs to know that the body was produced by someone holding a shared secret, was not changed in transit, is recent, and, where it matters, is not a replay of an earlier request. The scheme must work from both ends of the library (`ApplySignature`, `VerifySignature`) with one shared configuration.

## 2. Decisions

| #   | Decision                                                                                                                                                                                                                        | Reason (as recorded in source and CHANGELOG)                                                                                                                                              |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | The signature is an HMAC over a deterministic payload, encoded as base64 (standard). The default algorithm is `HMAC-SHA256`.                                                                                                    | Both sides rebuild the same bytes and compare.                                                                                                                                            |
| D2  | The verifier compares with `hmac.Equal` (constant time).                                                                                                                                                                        | Avoids timing attacks.                                                                                                                                                                    |
| D3  | The legacy `HMACSHA1` and `HMACMD5` are rejected unless `EnableLegacyAlgorithms()` is called (v1.0.58, breaking).                                                                                                               | SHA-1 and MD5 are cryptographically weak. The gate sits in `ValidateSignatureConfig`, so it covers every generate and verify function.                                                    |
| D4  | A signature timestamp in the future is accepted only within a clock skew of 30 seconds (`DefaultSignatureMaxClockSkew`) (v1.0.58, breaking).                                                                                    | A validly signed but future-dated signature used to stay valid indefinitely. A zero-value `&SignatureConfig{}` has a skew of 0 (strict).                                                  |
| D5  | The `"signature"` field is always excluded from the signed bytes.                                                                                                                                                               | It does not exist at signing time and cannot cover itself.                                                                                                                                |
| D6  | `WithIgnoringSignatureFields` (what is signed) and `WithIgnoringResponseFields` (what is sent) are separate lists.                                                                                                              | A shared list would strip the freshly generated signature from the client response.                                                                                                       |
| D7  | `WithTimeDuration` records an expiry and does not change the signing timestamp (v1.0.59, breaking). The expiry is not in the signed payload and no verification path enforces it.                                               | `Timestamp()` keeps meaning "time of signing". A caller that needs the expiry checks `IsExpiryPresent()` and `Expiry()` itself; otherwise lifetime is governed by max age and clock skew. |
| D8  | Replay protection is opt-in. When on, the signer adds a random 16-byte hex nonce, signed as part of the payload and sent in `X-Signature-Nonce`; the verifier accepts each nonce once for max age plus the clock skew.          | Without it, a captured, validly signed request can be replayed until it passes max age.                                                                                                   |
| D9  | The nonce store is consulted only after the HMAC has verified.                                                                                                                                                                  | Unauthenticated requests never touch the store.                                                                                                                                           |
| D10 | Replay checks fail closed: a missing nonce, a reused nonce or a store error rejects the request.                                                                                                                                | An undecidable replay check must not admit a request.                                                                                                                                     |
| D11 | `NonceStore.SeenOrMark(nonce, ttl)` must be an atomic test-and-set. The default store is in memory, per process, and bounded by `DefaultNonceStoreCapacity` (100,000). When it is full of unexpired nonces it returns an error. | Growing without bound, or evicting live entries, would reopen the replay window. A multi-instance deployment must supply a shared store.                                                  |
| D12 | Enabling replay protection requires a positive max age, timestamps and a nonce store; `ValidateSignatureConfig` enforces it.                                                                                                    | The nonce window would otherwise be unbounded, or a signature would never expire.                                                                                                         |
| D13 | With replay protection off, the signed payload is byte-identical to the format used before nonces existed.                                                                                                                      | Existing signers and verifiers keep working.                                                                                                                                              |
| D14 | `VerifySignature` (body only) rejects a config that has headers to sign with a 400; use `VerifySignatureFromRequest`.                                                                                                           | A body-only verification would skip the headers the signer bound in.                                                                                                                      |

## 3. Design

### 3.1 Signed payload

```
<body> || "||ts:<unix seconds>" || "||h:<name>:<value>" (names sorted) || "||n:<nonce>"
```

The timestamp is present when it is greater than zero, headers when configured (request-based functions), and the nonce only when replay protection is on. With canonicalization enabled, the JSON body is canonicalized first, so formatting differences do not change the signature.

### 3.2 Sign and verify

```mermaid
sequenceDiagram
    participant S as Signer
    participant N as Network
    participant V as Verifier
    S->>S: body = JSON of wrapper without "signature" and ignored fields
    S->>S: [timestamp] [headers] [nonce]
    S->>S: HMAC(secret, payload), base64
    S->>N: body + signature (envelope field or X-Signature* headers)
    N->>V: request
    V->>V: SignatureFromHeader or attached signature
    V->>V: VerifySignature / VerifySignatureFromRequest
    V-->>V: true or false, plus a wrapper describing the outcome
```

### 3.3 Verification order

```mermaid
flowchart TD
    A[config valid?] -- no --> E400[400]
    A -- yes --> B{headers configured and body-only function?}
    B -- yes --> E400
    B -- no --> C{signature value present?}
    C -- no --> E400
    C -- yes --> D{algorithm matches?}
    D -- no --> E401[401]
    D -- yes --> F{expired: too old or too far ahead?}
    F -- yes --> E401
    F -- no --> G{replay on and nonce missing?}
    G -- yes --> E401
    G -- no --> H{HMAC equal?}
    H -- no --> E401
    H -- yes --> I{replay on: nonce fresh and store ok?}
    I -- no --> E401
    I -- yes --> OK[200, valid]
```

Every check before the HMAC step runs without cryptographic work. The nonce store is reached only on the last step.

## 4. Consequences

- The default in-memory nonce store protects one process. Two instances behind a load balancer need a shared `NonceStore`, or a request captured on one instance can be replayed on the other.
- Signing the request headers binds their values; both sides must configure the same header list.
- A sender whose clock runs more than 30 seconds ahead is rejected unless `WithMaxClockSkew` is widened.
- The expiry field is informational (D7).

## 5. Known issue

The comment on `buildSignaturePayload` in `utilities.go` says the signature expiry is "enforced by the verifier after the signature has been verified". The code does not do this, and the v1.0.59 CHANGELOG states that no verification path enforces it. This document follows the code and the CHANGELOG. The comment needs a separate fix (it is outside the scope of this documentation change).

## 6. Operations

| Symptom                                                                   | Check                                                                                                                                                             |
| ------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 400 `legacy algorithm ... disabled`                                       | The config uses `HMACSHA1` or `HMACMD5`; switch algorithm or call `EnableLegacyAlgorithms()`.                                                                     |
| 401 `signature has expired`                                               | The signature is older than max age, or the signer's clock is ahead by more than the skew. Compare clocks; adjust `WithMaxAge` or `WithMaxClockSkew`.             |
| 401 `signature verification failed: value mismatch or timestamp tampered` | The body, a signed header, the secret, the timestamp or the nonce differs between signer and verifier; check the ignore lists and canonicalization on both sides. |
| 401 nonce missing, or replay detected                                     | Both sides must enable replay protection; a repeated request is rejected by design.                                                                               |
| 401 `nonce store error`                                                   | The store could not decide; the request is rejected (fail closed). Check the store.                                                                               |
| 400 `headers are configured to be signed`                                 | Use `VerifySignatureFromRequest` instead of `VerifySignature`.                                                                                                    |
| 400 `replay protection requires ...`                                      | Set a positive max age, enable timestamps, and set a nonce store.                                                                                                 |
