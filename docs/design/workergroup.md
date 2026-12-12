# Design: worker group and pool

|               |                                                                                                                          |
| ------------- | ------------------------------------------------------------------------------------------------------------------------ |
| **Status**    | Accepted; added in v0.1.51 (2026-10-04), pool accounting fixed in v1.0.58 (2026-11-22)                                   |
| **Date**      | 2026-12-12                                                                                                               |
| **Version**   | Document v1.0, describes replify v1.0.61                                                                                 |
| **Audience**  | Maintainers of `workergroup.go`; users who fan out work from a handler                                                   |
| **Review**    | Not yet peer reviewed                                                                                                    |
| **Reference** | [API reference](../api/workergroup.md) · [guide](../guides/workergroup.md) · source `workergroup.go`, `pkg/workergroup/` |

## 1. Problem

Fanning work out to goroutines and answering with one response needs three things a plain error group does not give: a limit on how many run at once, a per-task record of what happened, and one status that tells a client whether everything, something or nothing worked. A single combined error cannot say which tasks succeeded.

## 2. Decisions

| #   | Decision                                                                                        | Reason (as recorded in source and CHANGELOG)                                                                                                                                 |
| --- | ----------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1  | The engine lives in a standalone package, `pkg/workergroup`, with no dependency on the wrapper. | It is a dependency-free redesign of `errgroup`; replify types layer on top of it.                                                                                            |
| D2  | The concurrency limit can change while tasks run (`SetLimit`, `Scale`, `ScaleTo`).              | `errgroup` panics when the limit changes with active goroutines; this engine never does, and a blocked `Go` sees a new limit at once.                                        |
| D3  | Two error modes: `FirstError` (default) and `CollectErrors`.                                    | `FirstError` is the `errgroup` behavior. `CollectErrors` keeps every error and cancels nothing, which a supervisor needs.                                                    |
| D4  | `RunWorkerGroup` always uses `CollectErrors`; `Pool` defaults to it.                            | One failing task must not hide the outcome of the others; that is what makes the 207 case meaningful.                                                                        |
| D5  | Panics are not recovered unless asked (`WithPanicRecovery`).                                    | The upstream position: converting panics to errors hides crashes from monitoring. Recommended for long-lived pools, where an unrecovered panic permanently removes a worker. |
| D6  | `WorkerGroup` and `Pool` embed the engine type and override only submit and wait methods.       | Everything else (scaling, `Fail`, `Errors`) stays reachable and unchanged.                                                                                                   |
| D7  | `Wait` returns `*wrapper`, with the full `[]*WorkerResult` as body.                             | No outcome is discarded because it did not fit the summary status. Callers who want the plain error use `g.Group.Wait()`.                                                    |
| D8  | The status is derived from the results, not from the combined error.                            | The error alone cannot distinguish partial from total failure.                                                                                                               |
| D9  | The caller's context is kept apart from the derived one.                                        | The engine cancels the derived context when `Wait` returns, even on success; only the parent shows a real cancellation or deadline.                                          |
| D10 | A partial failure (207) attaches no top-level error.                                            | A 207 is not itself an error; every failure stays in the body.                                                                                                               |
| D11 | A `Pool` result slot is reserved when a worker starts the job, not when it is submitted.        | v1.0.58: reserving at submit left "phantom successes" for rejected jobs and double counted in `RunWorkerPool`.                                                               |
| D12 | A nil task or job is a recorded failure (`ErrNilTask`), not a panic.                            | The error goes through the same channel as any other.                                                                                                                        |

## 3. Design

### 3.1 Group flow

```mermaid
sequenceDiagram
    participant C as Caller
    participant G as WorkerGroup
    participant L as Limiter
    participant T as Task goroutine
    C->>G: Go(name, fn)
    G->>L: acquire (blocks at the limit)
    G->>T: start
    T->>G: reserve result slot, run fn
    T->>G: record value, error, duration
    C->>G: Wait()
    G->>G: engine Wait, snapshot results
    G-->>C: wrapper (status from results)
```

### 3.2 Status selection

```mermaid
flowchart TD
    A[Wait] --> B{parent context ended?}
    B -- deadline --> C[504]
    B -- canceled --> D[499]
    B -- no --> E{any results?}
    E -- none --> F[204]
    E -- yes --> G{failures}
    G -- none --> H[200]
    G -- all --> I[500 with joined error]
    G -- some --> J[207 no top-level error]
```

### 3.3 Pool

A pool is a fixed, adjustable number of persistent workers pulling jobs from a channel whose capacity is `WithQueueSize`. Each worker loop is one long task of an internal group, and job errors reach that group through `Fail`, so a failing job never ends its worker. `Close` closes the channel; workers exit after draining it. `Wait` is only meaningful after `Close` or a canceled context.

## 4. Consequences

- A handler can answer with the wrapper from `Wait` directly: 200, 207, 500, 499 or 504 with no mapping code.
- Result order follows start order, which varies between runs when the limit is above 1. Sort before printing or comparing.
- The wrapper body holds `*WorkerResult`, which has no JSON encoding (see section 6).
- With the default `NewWorkerGroupWithContext` mode (`FirstError`), the first failure cancels the derived context, so sibling tasks that honor `ctx` stop early. Pass `CollectErrors` to let them finish.
- Panics crash the process unless recovery is enabled.

## 5. Operations

| Symptom                                      | Check                                                                                           |
| -------------------------------------------- | ----------------------------------------------------------------------------------------------- |
| `Pool.Wait` never returns                    | `Close` was not called and the context was not canceled. Call `Close` first.                    |
| `Go` never returns                           | The limit is 0 (`WithLimit(0)`) or all slots are held by tasks that never finish.               |
| A worker disappears from the pool            | A job panicked without `WithPoolPanicRecovery`. Enable recovery.                                |
| Results appear in a different order each run | Expected: `Index` is start order. Sort by `Name`.                                               |
| 499 or 504 although tasks succeeded          | The context passed in ended before `Wait` returned. The finished results are still in the body. |
| `TrySubmit` returns `false`                  | The queue is full, no worker is free, or the pool is closed.                                    |
| Response body shows `"data":[{},{}]`         | `WorkerResult` has no JSON form. Convert with `Respond` first.                                  |

## 6. Known issues

1. **Results serialize as `{}`.** Writing the wrapper from `Wait` directly gives `"data":[{},{},{}]`, because `WorkerResult` has only unexported fields and no `MarshalJSON`. `Respond` and `JSON` exist on the type but are not used by the wrapper writer. Observed with a three-task `RunWorkerGroup` and `Write` to an `httptest.ResponseRecorder`. Workaround in the [API reference](../api/workergroup.md). No code was changed.
2. **CHANGELOG wording for v0.1.51** lists `NewWorkerPool` among the replify constructors. In package `replify` the constructor is `NewPool`; `NewWorkerPool` belongs to `pkg/workergroup`. The same entry lists the options `WithJob`, `WithFn`, `WithIndex` and `WithDuration`, which are builder methods on the replify types, not options.
