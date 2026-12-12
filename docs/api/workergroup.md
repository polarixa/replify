# Worker group and pool API

Bounded concurrent execution that reports its outcome as a response wrapper: `WorkerGroup` runs one goroutine per task, `Pool` runs persistent workers over a queue.

**Source:** `workergroup.go` (replify types), `pkg/workergroup/` (engine) · **Guide:** [guides/workergroup.md](../guides/workergroup.md)

The replify types embed the engine types from `pkg/workergroup`: `WorkerGroup` embeds `*workergroup.Group`, `Pool` embeds `*workergroup.WorkerPool`. Methods that are not listed below (`SetLimit`, `Scale`, `Limit`, `Running`, `Fail`, `Err`, `Errors`, `ScaleTo`, `ScaleBy`, `Workers`, `Close`) are promoted unchanged. Only `Go`, `TryGo`, `Submit`, `TrySubmit` and `Wait` are overridden.

## Public symbols (package `replify`)

| Symbol                      | Signature                                                         | Description                                                                                                                                                                                                                                             |
| --------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `WorkerFunc`                | `func(ctx context.Context) (any, error)`                          | A unit of work for a group. A nil error is a success and the value is kept. A non-nil error is a failure, kept verbatim in `WorkerResult.Cause`.                                                                                                        |
| `NewWorkerTask`             | `(name string, fn WorkerFunc) *WorkerTask`                        | A named task for `RunWorkerGroup`. An empty name becomes `task-<index>` when the task runs.                                                                                                                                                             |
| `NewPoolJob`                | `(name string, job workergroup.Job) *PoolJob`                     | A named job for `RunWorkerPool`. An empty name becomes `job-<index>`.                                                                                                                                                                                   |
| `NewWorkerGroup`            | `(opts ...workergroup.Option) *WorkerGroup`                       | A group with no context: tasks see `context.Background()`.                                                                                                                                                                                              |
| `NewWorkerGroupWithContext` | `(ctx, opts...) (*WorkerGroup, context.Context)`                  | A group bound to `ctx`. The returned context is the one each task receives.                                                                                                                                                                             |
| `(*WorkerGroup).Go`         | `(name string, fn WorkerFunc)`                                    | Starts the task, blocking until the concurrency limit allows it. A nil `fn` is recorded as a failure with `ErrNilTask`.                                                                                                                                 |
| `(*WorkerGroup).TryGo`      | `(name string, fn WorkerFunc) bool`                               | Starts the task only if a slot is free right now.                                                                                                                                                                                                       |
| `(*WorkerGroup).Wait`       | `() *wrapper`                                                     | Waits for every task, then returns the summary wrapper (see the status table).                                                                                                                                                                          |
| `RunWorkerGroup`            | `(ctx, concurrency int, tasks []*WorkerTask) *wrapper`            | One call: submit all tasks, wait, return the wrapper. Always uses `CollectErrors`. A concurrency of 0 or less means unlimited.                                                                                                                          |
| `NewPool`                   | `(ctx, initialWorkers int, opts ...workergroup.PoolOption) *Pool` | A pool with `initialWorkers` workers (0 is allowed).                                                                                                                                                                                                    |
| `(*Pool).Submit`            | `(ctx, name string, job workergroup.Job) error`                   | Queues a job, blocking until it is accepted, `ctx` or the pool context ends, or the pool is closed.                                                                                                                                                     |
| `(*Pool).SubmitReply`       | `(ctx, name, job) *wrapper`                                       | Same as `Submit`, but answers with a wrapper (202, 499, 503, 504 or 500).                                                                                                                                                                               |
| `(*Pool).TrySubmit`         | `(name string, job) bool`                                         | Queues the job only if that would not block. `false` when full or closed.                                                                                                                                                                               |
| `(*Pool).Wait`              | `() *wrapper`                                                     | Waits for every worker to exit, then returns the summary wrapper. Blocks forever if the pool is never closed.                                                                                                                                           |
| `RunWorkerPool`             | `(ctx, workers int, jobs []*PoolJob) *wrapper`                    | One call: submit all jobs, close, wait, return the wrapper.                                                                                                                                                                                             |
| `WorkerResult`              | struct                                                            | The outcome of one task or job. Getters: `Name`, `Index`, `Value`, `Cause`, `Duration`, `IsSuccess`. Builders: `WithName`, `WithIndex`, `WithValue`, `WithError`, `WithDuration`. Also `Respond`, `JSON`, `String`, `Logging`, `Slogging`, `Available`. |
| `WorkerTask`, `PoolJob`     | structs                                                           | Getters `Name`, `Fn` / `Job`; builders `WithName`, `WithFn` / `WithJob`; also `Respond`, `JSON`, `Logging`, `Slogging`, `Available`. All are nil-safe.                                                                                                  |
| `ErrNilTask`                | `error`                                                           | Recorded for a nil task or job.                                                                                                                                                                                                                         |
| `ErrWorkerPanicked`         | `error`                                                           | Recorded when a task panicked and panic recovery is on. Without recovery the process crashes.                                                                                                                                                           |

## Engine options (package `pkg/workergroup`)

| Option                           | Applies to | Description                                                                                                                          |
| -------------------------------- | ---------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| `WithLimit(n)`                   | group      | Maximum tasks at once. Negative means unlimited (the default). `0` starts nothing until the limit is raised.                         |
| `WithErrorMode(mode)`            | group      | `FirstError` (default) keeps the first error and cancels the derived context. `CollectErrors` keeps every error and cancels nothing. |
| `WithPanicRecovery(handler)`     | group      | Recovers a panicking task and calls `handler(recovered, stack)`. The error satisfies `errors.Is(err, workergroup.ErrPanic)`.         |
| `WithQueueSize(n)`               | pool       | Queue capacity. The default `0` is an unbuffered handoff.                                                                            |
| `WithPoolErrorMode(mode)`        | pool       | The pool default is `CollectErrors`.                                                                                                 |
| `WithPoolPanicRecovery(handler)` | pool       | Same as `WithPanicRecovery`, for jobs. Without it a panic ends the worker, or the process.                                           |
| `workergroup.ErrPoolClosed`      | pool       | Returned by `Submit`, `TrySubmit` (as `false`), `ScaleTo` and `ScaleBy` after `Close`.                                               |

## Status of the wrapper from `Wait`

Checked in this order:

| Condition                                   | Status                    | Error attached                     | Reason code     |
| ------------------------------------------- | ------------------------- | ---------------------------------- | --------------- |
| The context passed in exceeded its deadline | 504 Gateway Timeout       | `context.DeadlineExceeded`         | `JOB_TIMEOUT`   |
| The context passed in was canceled          | 499 Client Closed Request | `context.Canceled`                 | `JOB_CANCELLED` |
| No task or job ever ran                     | 204 No Content            | none                               | none            |
| Every task succeeded                        | 200 OK                    | none                               | none            |
| Every task failed                           | 500 Internal Server Error | the combined error (`errors.Join`) | `JOB_FAILED`    |
| Some succeeded, some failed                 | 207 Multi-Status          | none (`Cause()` is nil)            | none            |

The wrapper also carries `Total` (number of results), `Body` (`[]*WorkerResult`) and debugging keys `elapsed`, `succeeded`, `failed` and, for 207, `first_failed`.

For a `NewWorkerGroup` group there is no context to inspect, so 499 and 504 never occur.

## `SubmitReply` statuses

| Outcome                        | Status                  | Reason code           |
| ------------------------------ | ----------------------- | --------------------- |
| Queued                         | 202 Accepted            | none                  |
| `ctx` deadline exceeded        | 504                     | `JOB_TIMEOUT`         |
| `ctx` or pool context canceled | 499                     | `JOB_CANCELLED`       |
| Pool closed                    | 503 Service Unavailable | `SERVICE_UNAVAILABLE` |
| Anything else                  | 500                     | none                  |

## Result rules

- `Index` follows the order in which workers **started** tasks, not the order of `Go` or `Submit` calls. With a limit of 1 it equals call order. Sort by `Name` when you need a stable listing.
- A rejected submission to a `Pool` leaves no result, so the pool counts only jobs that ran. `RunWorkerPool` is the exception: it records a failed result carrying the submission error, so `len(results) == len(jobs)`.
- Task errors are wrapped for the engine as `worker "<name>" failed: <err>` (`job "<name>" failed: ...` for pools). `errors.Is` and `errors.As` still reach the original error. `WorkerResult.Cause` holds the original, unwrapped.
- A group must not be reused after `Wait` returns.

## JSON form of results

`WorkerResult` has no JSON encoding of its own. A wrapper whose body is `[]*WorkerResult` is written as `"data":[{},{},{}]`. Convert each result first:

```go
items := []map[string]any{}
for _, r := range w.Body().([]*replify.WorkerResult) {
	items = append(items, r.Respond()) // keys: name, index, success, duration, value, error
}
w.WithBody(items).Write(rw)
```

`Respond` omits `value` and `error` when they are nil, and formats `duration` with `time.Duration.String`.

## Limits and failure behavior

| Case                                       | Behavior                                                                                             |
| ------------------------------------------ | ---------------------------------------------------------------------------------------------------- |
| `NewWorkerGroup(workergroup.WithLimit(0))` | `Go` blocks until the limit is raised. `RunWorkerGroup` treats 0 as unlimited, so it does not block. |
| `Pool.Wait` before `Close`                 | Blocks forever unless the pool context is canceled or every worker was scaled away.                  |
| `ScaleTo(n)` with n < 0                    | Returns an error. After `Close` it returns `ErrPoolClosed`.                                          |
| Scaling down                               | A stopped worker finishes the job it is running first.                                               |
| A panic without recovery                   | Crashes the process, exactly as with plain goroutines.                                               |

## Related

[guides/workergroup.md](../guides/workergroup.md) · [design/workergroup.md](../design/workergroup.md) · [pool.md](pool.md) is the unrelated wrapper object pool.
