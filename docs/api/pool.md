# Object pool API

Reuse of `*wrapper` values on a hot path, to allocate less than `New`.

**Source:** `pool.go` · **Examples:** `examples/43_pool_acquire_release`, `44_pool_autorelease`, `45_pool_concurrent_handler`

## Public symbols

| Symbol                   | Signature     | Description                                                                                                                                                                          |
| ------------------------ | ------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `Acquire`                | `() *wrapper` | Returns a pooled wrapper equal to what `New` returns: the "Processing" header, an unset total, and default meta with a fresh request ID and time. Safe to call from many goroutines. |
| `(*wrapper).Release`     | `()`          | Resets the wrapper and returns it to the pool.                                                                                                                                       |
| `(*wrapper).AutoRelease` | `() *wrapper` | Marks the wrapper to be released by the next Write method that finishes the response.                                                                                                |

```go
w := replify.Acquire()
defer w.Release()
w.OK().WithBody(user).WithMessage("Success").Write(rw)

// or, without defer:
replify.Acquire().OK().WithBody(user).AutoRelease().Write(rw)
```

## Release rules

- `Release` is safe on a nil wrapper, on a wrapper made by `New` or `Clone` (nothing happens, those are never recycled), and a second time on the same wrapper (nothing happens). It never panics.
- After `Release` the wrapper must not be used by anyone, including everything that points into it: the values of `Meta`, `Debugging` and `Respond`, an `SSEWriter` made by `SSE`, and an `R` made by `Reply`. Using it afterwards is a bug that is not detected, and the wrapper may by then belong to another request.
- A wrapper that is never released is collected by the GC like any other. Forgetting to release is safe, only slower.
- A wrapper is not safe for concurrent use. Do not release a wrapper another goroutine still uses.

## AutoRelease

The release runs when the outermost Write method returns: `Write`, `WriteJSON`, `WriteFile`, `ServeFile`, `WriteBinary` and the `WriteJSONSignature*` methods. It runs also when the write fails and when the `http.ResponseWriter` panics.

Because the wrapper is released, the Write method then returns a **different, small wrapper** that carries the outcome only: status code, header, message and error. Check `IsError` or `Cause` on that result and do not use the wrapper you called Write on any more. On a wrapper made by `New` it does nothing, and Write returns the wrapper as usual. A stream started with `SSE` is not covered: release that wrapper yourself when the stream ends.

## What reset clears

Reset overwrites the whole struct, so every field is cleared: body, error, request, maps and nested objects, scrubber, gzip setting. Only the wrapper-owned meta storage is reused, after it is zeroed. A recycled wrapper therefore starts with no gzip, no scrubber and no request, and one huge response never pins memory after its wrapper is released. The pool is a `sync.Pool`: the GC may empty it at any time, which only costs a new allocation, and it cannot grow without bound.

## Interaction with other features

| Feature  | Note                                                                               |
| -------- | ---------------------------------------------------------------------------------- |
| Gzip     | The gzip writer is finished before the wrapper is released. See [gzip.md](gzip.md) |
| Scrubber | `Release` clears the scrubber reference                                            |
| SSE      | Release only after the stream has ended. See [sse.md](sse.md)                      |
