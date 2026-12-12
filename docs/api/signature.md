# Signature API

HMAC signing and verification of a response (or request) body, with optional timestamps, signed headers, and single-use nonces for replay protection.

**Source:** `signature.go`, `constant.go`, `utilities.go`, and the signature methods in `replify.go`, `write.go` · **Examples:** `examples/04_signature`, `examples/16_signed_webhook`

## Public symbols

### Configuration: `SignatureConfig`

`NewSignatureConfig(secretKey string) *SignatureConfig` returns the defaults below. A zero-value `&SignatureConfig{}` is not equivalent: it has a clock skew of 0 (strict) and no algorithm.

| Default           | Value                                       |
| ----------------- | ------------------------------------------- |
| Algorithm         | `HMACSHA256`                                |
| Timestamp         | Included                                    |
| Max age           | 5 minutes                                   |
| Max clock skew    | `DefaultSignatureMaxClockSkew` (30 seconds) |
| Canonicalization  | Off                                         |
| Signed headers    | None                                        |
| Legacy algorithms | Disabled                                    |
| Replay protection | Off                                         |

Builder methods (all return `*SignatureConfig`):

| Method                                                                                | Description                                                                                                                                                                     |
| ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `WithSecretKey(secret)`, `WithAlgorithm(alg)`                                         | Secret and algorithm                                                                                                                                                            |
| `EnableIncludeTimestamp()`, `DisableIncludeTimestamp()`, `WithIncludeTimestamp(bool)` | Bind the signing time into the signature                                                                                                                                        |
| `WithMaxAge(d)`                                                                       | Maximum age of a signature. 0 or less means no expiry check                                                                                                                     |
| `WithMaxClockSkew(d)`                                                                 | Tolerated clock skew for timestamps in the future. 0 or less is strict                                                                                                          |
| `EnableCanonicalize()`, `DisableCanonicalize()`, `WithCanonicalize(bool)`             | Canonicalize the JSON body before signing, so formatting differences do not change the signature                                                                                |
| `WithHeader(h)`, `WithHeaders(h...)`, `RemoveHeaderIgnorecase(h)`, `ReleaseHeaders()` | Request headers bound into the signature (request-based functions only)                                                                                                         |
| `WithIgnoringSignatureFields(f...)`                                                   | JSON fields excluded when computing the signature                                                                                                                               |
| `WithIgnoringResponseFields(f...)`                                                    | JSON fields excluded from the JSON sent to the client. No effect on the signature. Kept separate from the previous one so the signature field is not stripped from the response |
| `EnableLegacyAlgorithms()`, `WithLegacyAlgorithms(bool)`                              | Allow `HMACSHA1` and `HMACMD5` (interoperability only; both are weak)                                                                                                           |
| `EnableReplayProtection()`, `WithReplayProtection(bool)`                              | Single-use nonces. Installs the default in-memory store if none is set                                                                                                          |
| `WithNonceStore(store)`                                                               | Replace the nonce store                                                                                                                                                         |

Accessors and helpers: `Available`, `IsValid`, `Algorithm`, `SecretKey`, `IsIncludeTimestamp`, `MaxAge`, `MaxClockSkew`, `HeadersToSign`, `IgnoringSignatureFields`, `IgnoringResponseFields`, `IsAlgorithmPresent`, `IsSecretKeyPresent`, `IsHeadersToSignPresent`, `IsHeaderToSignPresent`, `HasHeader`, `IsMaxAgePresent`, `RemainingMaxAge(t)`, `IsExpiredTime(t)`, `IsExpiredUnix(ts)`, `IsExpiredDuration(d)`, `IsLegacyAlgorithmsEnabled`, `IsReplayProtectionEnabled`, `IsCanonicalize`, `IsExpired` (always false: a config has no timestamp), `Equal`, `Clone`, `String`, the JSON family (`JSON`, `JSONOnly`, `JSONIgnoring`, `JSONPretty*`, `Respond*`), and `Logging`, `LoggingIgnoring`, `Slogging`.

### Algorithms: `SignatureAlgorithm`

| Constant                                                   | Value                                                          | Note                                                          |
| ---------------------------------------------------------- | -------------------------------------------------------------- | ------------------------------------------------------------- |
| `HMACSHA256`                                               | `HMAC-SHA256`                                                  | Default                                                       |
| `HMACSHA224`, `HMACSHA384`, `HMACSHA512`, `HMACSHA512_256` | `HMAC-SHA224`, `HMAC-SHA384`, `HMAC-SHA512`, `HMAC-SHA512/256` |                                                               |
| `HMACSHA1`, `HMACMD5`                                      | `HMAC-SHA1`, `HMAC-MD5`                                        | Legacy: rejected with a 400 unless `EnableLegacyAlgorithms()` |

Methods: `String`, `IsValid`, `Equals(other...)`. An unsupported algorithm is a 400 (`unsupported signature algorithm: ...`).

### The signature value: `signature`

Created with `NewSignature()`; recovered from request headers with `SignatureFromHeader(header http.Header)`. Builder methods: `WithAlgorithm`, `WithValue`, `WithValuef`, `WithTextValue`, `WithJSONValue`, `WithTime`, `WithTimeUnix`, `WithTimeDuration` (expiry), `WithNow`, `WithHeaders`, `WithHeader`, `WithNonce`. Getters: `Algorithm`, `Value`, `Timestamp`, `Expiry`, `Headers`, `LenHeaders`, `Nonce`, and the `Is*Present` and `HasHeaderKey`, `HasAlgorithm` checks. Also `Respond*`, `JSON*`, `Equal`, `Clone`, `String`, `Logging*`, `Slogging`, `Reply`, `ReplyPtr`.

### Functions

| Function                                                                 | Description                                                                                                                                                                                                                    |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `ValidateSignatureConfig(config) *wrapper`                               | 200, or 400 for: nil config, missing algorithm or secret, a disabled legacy algorithm, or (with replay protection) a non-positive max age, no timestamps, or no nonce store. Every generate and verify function calls it first |
| `GenerateSignature(config, body) (*signature, *wrapper)`                 | Sign a body                                                                                                                                                                                                                    |
| `GenerateSignatureFromRequest(r, config, body) (*signature, *wrapper)`   | Sign a body and the configured request headers                                                                                                                                                                                 |
| `VerifySignature(config, body, provided) (bool, *wrapper)`               | Verify a body-only signature                                                                                                                                                                                                   |
| `VerifySignatureFromRequest(r, config, body, provided) (bool, *wrapper)` | Verify including the configured headers                                                                                                                                                                                        |
| `SignatureFromHeader(header) *signature`                                 | Read `X-Signature`, `X-Signature-Algorithm`, `X-Signature-Timestamp`, `X-Signature-Nonce`; absent fields stay unset                                                                                                            |

### Wrapper methods

| Method                                                    | Description                                                            |
| --------------------------------------------------------- | ---------------------------------------------------------------------- |
| `ApplySignature(config, ignoring...)`                     | Sign the wrapper's JSON body and attach the signature to the envelope  |
| `ApplySignatureFromRequest(r, config, ignoring...)`       | Same, binding the request headers                                      |
| `ApplySignatureHeader(rw, config, ignoring...)`           | Sign and write the signature as response headers                       |
| `WithSignature(sig)`                                      | Attach an existing signature                                           |
| `VerifySignature(config, ignoring...) bool`               | Verify the attached signature against the wrapper's own body           |
| `VerifySignatureFromRequest(r, config, ignoring...) bool` | Same, with request headers                                             |
| `VerifySignatureHeader(r, config, ignoring...) bool`      | Use the attached signature, else recover it from the request's headers |
| `WriteJSONSignature(rw, config)`                          | `ApplySignature` then `WriteJSON`; the config's ignore lists apply     |
| `WriteJSONSignatureHeader(rw, config)`                    | `ApplySignatureHeader` then `WriteJSON`                                |
| `WriteJSONSignatureFromRequest(rw, r, config)`            | `ApplySignatureFromRequest` then `WriteJSON`                           |

The apply and verify methods do nothing, and log a warning, when the wrapper already carries an error from earlier in the chain. `VerifySignature` returns false when no signature is attached. The `"signature"` field is always excluded from the signed bytes, because it does not exist at signing time and cannot cover itself.

```go
cfg := replify.NewSignatureConfig("abc@123").
    WithIgnoringSignatureFields("debug").
    WithIgnoringResponseFields("debug")

// signer
replify.New().OK().WithBody(order).WriteJSONSignature(rw, cfg)

// verifier
w, err := replify.UnwrapJSON(string(raw))
if err != nil {
    return err
}
ok := w.VerifySignature(cfg, "debug")
```

## What is signed

The signed bytes are the body, then optional suffixes, in this order:

```
<body> || "||ts:<unix seconds>" || "||h:<name>:<value>" (names sorted) || "||n:<nonce>"
```

The timestamp is present when it is greater than zero, headers when configured (request-based functions only), and the nonce only when replay protection is on, so the payload without a nonce is byte-identical to the format used before nonces existed. The MAC is the chosen HMAC over these bytes, base64 standard encoded. The optional signature expiry (`WithTimeDuration`) is not part of the payload and **is not enforced by any verification path**: it is carried and serialized only. A signature's lifetime is governed by max age and clock skew. A caller that needs the expiry must check `IsExpiryPresent()` and `Expiry()` itself.

## Wire headers

| Header                  | Content                                    |
| ----------------------- | ------------------------------------------ |
| `X-Signature`           | The base64 HMAC                            |
| `X-Signature-Algorithm` | For example `HMAC-SHA256`                  |
| `X-Signature-Timestamp` | Unix seconds, when timestamps are included |
| `X-Signature-Nonce`     | The nonce, when replay protection is on    |

## Verification order and outcomes

1. Config validity (400 on failure).
2. Headers are configured but a body-only function was used (400, use `VerifySignatureFromRequest`).
3. A signature value is present (400 `signature to verify is missing`).
4. Algorithm agreement (401 `signature algorithm mismatch`).
5. Expiry, when timestamps are included (401 `signature has expired`): too old for max age, or further in the future than the clock skew.
6. With replay protection, a missing nonce is rejected before the HMAC (401).
7. HMAC recomputation, compared in constant time (401 `signature verification failed: value mismatch or timestamp tampered`).
8. With replay protection, the nonce store is consulted **only after** the HMAC verified, so unauthenticated requests never touch it. A nonce already seen, or a store error, is a 401 (fail closed).
9. Success: 200.

## Replay protection

Off by default. Without it, a captured, validly signed request can be replayed until it passes max age. With it, the signer adds a random single-use nonce that is signed as part of the payload and sent in `X-Signature-Nonce`, and the verifier accepts each nonce at most once for max age plus the clock skew. Both sides must enable it. It requires a positive max age, timestamps, and a nonce store.

```go
type NonceStore interface {
    SeenOrMark(nonce string, ttl time.Duration) (alreadySeen bool, err error)
}
```

`SeenOrMark` must be an atomic test-and-set: two concurrent calls with the same fresh nonce must never both return `false`. A non-nil error makes the verifier reject the request. The default store is in memory, per process, and bounded by `DefaultNonceStoreCapacity` (100,000) entries; when full of unexpired nonces it returns an error, so the verifier fails closed. **Multi-instance deployments must supply a shared store** with `WithNonceStore`, or a request captured on one instance can be replayed on another.

## Constants

`DefaultSignatureMaxClockSkew = 30 * time.Second`, `DefaultNonceStoreCapacity = 100000`.
