# Design: wrapper object pool

|               |                                                                            |
| ------------- | -------------------------------------------------------------------------- |
| **Status**    | Accepted; released in v1.0.60 (2026-12-10)                                 |
| **Date**      | 2026-12-12                                                                 |
| **Version**   | Document v1.0, describes replify v1.0.61                                   |
| **Audience**  | Maintainers adding wrapper fields; users on hot paths                      |
| **Review**    | Not yet peer reviewed                                                      |
| **Reference** | [API reference](../api/pool.md) · examples `43` to `45` · source `pool.go` |

## 1. Problem

`New` allocates a wrapper, its header, its meta and a custom-fields map on every response. On a hot HTTP path this adds allocation and GC work. The change must be additive, use only the standard library, and leave `New` unchanged.

## 2. Decisions

| #   | Decision                                                                                               | Reason (as recorded in source and CHANGELOG)                                                                                                                                                                              |
| --- | ------------------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | A `sync.Pool` holds idle wrappers.                                                                     | The pool has no size limit by itself, but the GC empties it (an idle wrapper survives at most two collections), so it cannot grow without bound while busy and shrinks when idle. No size threshold or setting is needed. |
| D2  | `reset` overwrites the whole struct instead of clearing maps and slices in place.                      | A map in a wrapper may be the caller's own (`WithDebugging`, `WithMeta`, and so on); reusing its storage could corrupt the caller's data or leak it to the next request.                                                  |
| D3  | Only the wrapper-owned meta storage (`poolInfo.meta`) is reused, after it is zeroed.                   | It is the one allocation that belongs to the wrapper alone.                                                                                                                                                               |
| D4  | The pool guard word lives behind a pointer (`poolInfo`).                                               | A whole-struct overwrite never touches the guard word that `Release` flips atomically.                                                                                                                                    |
| D5  | `Release` is idempotent: an atomic compare-and-swap from in-use to released decides who recycles.      | One wrapper can never be in the pool twice.                                                                                                                                                                               |
| D6  | `Release` on a wrapper from `New` or `Clone`, and on nil, does nothing.                                | Those are never recycled; forgetting or misusing `Release` is safe.                                                                                                                                                       |
| D7  | `AutoRelease` returns a small detached wrapper (status, header, message, error) from the Write method. | The original wrapper belongs to the pool after release.                                                                                                                                                                   |
| D8  | The release is taken once, at the outermost Write call.                                                | `Write` calls `WriteJSON`; releasing twice would recycle a wrapper in use.                                                                                                                                                |

## 3. Design

### 3.1 Lifecycle

```mermaid
stateDiagram-v2
    [*] --> InPool: pool.New
    InPool --> InUse: Acquire (state = in-use)
    InUse --> InUse: builder and Write methods
    InUse --> Released: Release (CAS in-use to released)
    Released --> InPool: reset, then Put
    Released --> Released: second Release, no effect
```

`Acquire` builds the same initial state as `New`: the "Processing" header, an unset total, and default meta with a fresh request ID and time. `defaultMetaValues` and `Acquire` share their defaults through `applyDefaultMeta`.

### 3.2 AutoRelease

```mermaid
sequenceDiagram
    participant C as Caller
    participant W as Write method
    participant P as Pool
    C->>W: Write(rw) on wrapper with autoRelease
    W->>W: takeAutoRelease() clears the mark
    W->>W: write the response
    W->>W: build detached result (status, header, message, error)
    W->>P: Release (reset, Put)
    W-->>C: detached result
```

The release also runs when the write fails or the `ResponseWriter` panics, because it is deferred.

## 4. Safety guard

`TestWrapperFieldCount` fails when a field is added to or removed from `wrapper`. A new field is covered by `reset` automatically, because `reset` overwrites the whole struct; the test exists so the author reviews `reset`, `Clone` and the pool documentation on purpose. The gzip change raised the count from 28 to 29 (`gzipMode`).

## 5. Consequences

- Using a wrapper after `Release` is not detected. The wrapper may by then belong to another request. This includes values that point into it: `Meta`, `Debugging`, `Respond`, an `SSEWriter` made by `SSE`, and an `R` made by `Reply`.
- `AutoRelease` does not cover SSE. The caller releases that wrapper after the stream ends.
- A wrapper is not safe for concurrent use. `Acquire` is.

## 6. Measurements

From the v1.0.60 CHANGELOG: per request, `Acquire` makes 2 allocations and 72 B against 4 and 456 B for `New`. The full `Write` path saves about 2 allocations, because JSON encoding dominates.

## 7. Operations

| Symptom                                      | Check                                                                                                         |
| -------------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Wrong data appears in a response             | A wrapper, or a value that points into it, was used after `Release`. Run the handler tests with `-race`.      |
| `AutoRelease` result has no body or metadata | Expected: the result carries only status, header, message and error. Read what you need before calling Write. |
| Memory grows after one very large response   | Not expected: reset drops the body and every map. Check for a retained reference outside the wrapper.         |
