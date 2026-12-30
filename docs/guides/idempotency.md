# Idempotency-Key replay middleware

`IdempotencyMiddleware` lets a client retry a `POST`, `PUT` or `PATCH` without repeating its side effects. The first request with an `Idempotency-Key` runs the handler and stores the response; a repeat gets the stored response.

## Quickstart

```go
import "github.com/polarixa/replify/integrations/idempotency/memorystore"

store := memorystore.New(24 * time.Hour)
mux.Handle("/api/v1/payments", replify.IdempotencyMiddleware(store)(paymentHandler))
```

```bash
curl -X POST localhost:8080/api/v1/payments -H 'Idempotency-Key: order-1001' -d '{"amount":100}'
```

A replayed response has the header `X-Idempotent-Replayed: true`. A replify envelope also has `meta.idempotent_replay: true`, read with `Meta().IsIdempotentReplay()`. See [`examples/127_idempotency`](../../examples/127_idempotency/main.go).

## Behavior

| Situation                                        | Result                                           |
| ------------------------------------------------ | ------------------------------------------------ |
| `GET`, `DELETE` and other methods, or no header  | passes through                                   |
| No header with `WithIdempotencyRequired`         | 400 `IDEMPOTENCY_KEY_REQUIRED`                   |
| Key over 255 characters or not printable ASCII   | 400 `IDEMPOTENCY_KEY_INVALID`                    |
| Body over the limit (default 1 MiB)              | 413                                              |
| Same key, same request still running             | 409 `IDEMPOTENCY_CONFLICT` with `Retry-After: 1` |
| Same key, different body or query string         | 422 `IDEMPOTENCY_KEY_REUSED`                     |
| Store fails before the handler runs              | 503; the handler does not run                    |
| Handler answers below 500 (except 408, 425, 429) | stored and replayed, including 4xx               |
| Handler answers 408, 425, 429 or 5xx, or panics  | not stored; the client can retry                 |

The fingerprint covers the exact bytes of the body, so a client must resend the same bytes. A multipart body with a new boundary counts as different.

## Options

| Option                             | Default                    |
| ---------------------------------- | -------------------------- |
| `WithIdempotencyLockTTL(d)`        | 5 minutes                  |
| `WithIdempotencyRequired()`        | off                        |
| `WithIdempotencyScope(fn)`         | the `Authorization` header |
| `WithIdempotencyMaxRequestBody(n)` | 1 MiB                      |

### Scope

Keys are scoped to the owner, the method and the path. **Set `WithIdempotencyScope` if callers are not identified by a stable `Authorization` header:**

- With cookie or other authentication, the default gives every caller the same scope, so one user who sends another's key and body receives that user's response.
- If a token is refreshed between a request and its retry, the default treats the retry as a new request and runs the handler again.

```go
replify.IdempotencyMiddleware(store, replify.WithIdempotencyScope(func(r *http.Request) string {
    return userIDFrom(r.Context()) // set by your authentication middleware, which must run first
}))
```

## Stores

| Package under `integrations/idempotency/` | Use |
| --- | --- |
| `memorystore` | one process: development and tests |
| `redisstore` | shared by every instance of an API |

A store is any implementation of `replify.IdempotencyStore`. To add a backend, create a package next to these two.

## Redis

replify has no Redis dependency. `redisstore.New` takes a `redisstore.Client`; with go-redis:

```go
type redisAdapter struct{ c *redis.Client }

func (a redisAdapter) Get(ctx context.Context, key string) ([]byte, bool, error) {
    v, err := a.c.Get(ctx, key).Bytes()
    if errors.Is(err, redis.Nil) {
        return nil, false, nil
    }
    return v, err == nil, err
}

func (a redisAdapter) SetNX(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
    return a.c.SetNX(ctx, key, value, ttl).Result()
}

func (a redisAdapter) Eval(ctx context.Context, script string, keys []string, args ...any) (any, error) {
    return a.c.Eval(ctx, script, keys, args...).Result()
}

store := redisstore.New(redisAdapter{client}, 24*time.Hour)
```

The adapter is not compiled or tested in this repository, and the store's Lua scripts are tested only against an in-memory fake.

## Limits

- **This is not an exactly-once guarantee.** The handler can run again if the lock expires before it returns, if the process crashes after the side effect and before the response is stored, or if storing fails and the client retries after the lock TTL. Pass the key on to your payment provider or add a unique constraint where a duplicate is unacceptable.
- The response is buffered in memory and stored whole. Do not wrap streaming, SSE or WebSocket handlers.
- A 5xx is never stored, so a handler that performs the side effect and then answers 5xx will run again on retry.
- `Set-Cookie` is sent with the first response only.
- `WithGzip` has no effect inside the middleware; compress in a middleware outside it.
- Stored responses can hold personal data; protect the store accordingly.
