# Worker group and pool

> Run tasks concurrently with a limit, then answer with one wrapper whose status says how many succeeded: 200, 207, 500, 499 or 504.

[![Go Version](https://img.shields.io/badge/Go-%3E%3D%201.24-blue)](https://go.dev/)
[![License](https://img.shields.io/badge/License-Apache%202.0-green.svg)](../../LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/polarixa/replify.svg)](https://pkg.go.dev/github.com/polarixa/replify)

`WorkerGroup` starts one goroutine per task. `Pool` keeps a set of workers that pull jobs from a queue. Both record the name, value, error and duration of every task and summarize them in a `*wrapper`.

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
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/polarixa/replify"
)

func main() {
	tasks := []*replify.WorkerTask{
		replify.NewWorkerTask("resize", func(ctx context.Context) (any, error) { return "640x480", nil }),
		replify.NewWorkerTask("thumbnail", func(ctx context.Context) (any, error) { return "96x96", nil }),
		replify.NewWorkerTask("watermark", func(ctx context.Context) (any, error) { return nil, errors.New("font missing") }),
		replify.NewWorkerTask("upload", func(ctx context.Context) (any, error) { return "s3://bucket/a.png", nil }),
	}

	// At most 2 tasks run at once. Task errors do not stop the other tasks.
	res := replify.RunWorkerGroup(context.Background(), 2, tasks)

	fmt.Println("status :", res.StatusCode())
	fmt.Println("message:", res.Message())
	fmt.Println("total  :", res.Total())

	// Results are ordered by the moment each task started, so sort by name for a stable listing.
	results := res.Body().([]*replify.WorkerResult)
	sort.Slice(results, func(i, j int) bool { return results[i].Name() < results[j].Name() })
	for _, r := range results {
		if r.IsSuccess() {
			fmt.Printf("  %-10s ok     %v\n", r.Name(), r.Value())
		} else {
			fmt.Printf("  %-10s failed %v\n", r.Name(), r.Cause())
		}
	}
}
```

Output:

```text
status : 207
message: worker group: 1 of 4 task(s) failed
total  : 4
  resize     ok     640x480
  thumbnail  ok     96x96
  upload     ok     s3://bucket/a.png
  watermark  failed font missing
```

## Usage

### One call for a fixed batch

`RunWorkerGroup(ctx, concurrency, tasks)` submits every task, waits, and returns the wrapper. A concurrency of 0 or less means unlimited. Task errors never stop the other tasks.

### Streaming tasks into a group

```go
import "github.com/polarixa/replify/pkg/workergroup"

g, _ := replify.NewWorkerGroupWithContext(r.Context(),
	workergroup.WithLimit(8),
	workergroup.WithErrorMode(workergroup.CollectErrors))
for _, id := range ids {
	g.Go("fetch-"+id, func(ctx context.Context) (any, error) { return fetch(ctx, id) })
}
res := g.Wait() // *wrapper; res.Write(rw) answers the request
```

Without `CollectErrors`, the first failure cancels the context each task receives, so tasks that honor it stop early.

### A pool

```go
p := replify.NewPool(ctx, 4, workergroup.WithQueueSize(100), workergroup.WithPoolPanicRecovery(onPanic))
if !p.TrySubmit("send-mail", job) { /* queue full: shed load */ }
p.ScaleTo(16) // grow while running
p.Close()
res := p.Wait() // only after Close
```

`RunWorkerPool(ctx, workers, jobs)` does the same for a fixed batch of `PoolJob` values.

## Behavior to know

| Case              | Result                                                                  |
| ----------------- | ----------------------------------------------------------------------- |
| All tasks succeed | 200                                                                     |
| Some fail         | 207, no top-level error; each error is in the body                      |
| All fail          | 500, with the joined error attached                                     |
| Context ended     | 504 for a deadline, 499 for a cancel; finished results stay in the body |
| No tasks          | 204                                                                     |
| Result order      | Start order. Sort by `Name` for a stable listing                        |
| JSON              | `WorkerResult` is written as `{}`; convert with `Respond` (case 1)      |
| Panic             | Crashes the process unless a recovery option is set                     |

Log lines: these programs call no `Logging` method, so they print nothing but their own output.

## Real-world cases

All programs ran with `go run -race` and the output below is what they printed. Result order varies by run, so each program sorts by name.

### 1. A status endpoint with a probe limit (race)

Six services are probed with at most three in flight. One is down. The endpoint answers 207 and lists every service, converting results with `Respond` because `WorkerResult` has no JSON form of its own.

```go
// A /status endpoint that probes six downstream services with at most 3 probes in flight, then reports
// per-service results. One service is down; the endpoint still answers with the others.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync/atomic"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/workergroup"
)

var errDown = errors.New("connection refused")

func main() {
	services := []string{"auth", "billing", "catalog", "search", "mail", "ledger"}
	var inFlight, peak atomic.Int32

	handler := func(rw http.ResponseWriter, r *http.Request) {
		g, _ := replify.NewWorkerGroupWithContext(r.Context(),
			workergroup.WithLimit(3),
			workergroup.WithErrorMode(workergroup.CollectErrors))
		for _, svc := range services {
			g.Go(svc, func(ctx context.Context) (any, error) {
				n := inFlight.Add(1)
				defer inFlight.Add(-1)
				for { // record the highest number of probes running together
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
				if svc == "mail" {
					return nil, errDown
				}
				return "up", nil
			})
		}
		w := g.Wait() // 207: one probe failed, the others succeeded

		// WorkerResult has no JSON form of its own (it would be written as {}), so turn each
		// result into a map with Respond before writing the response.
		items := []map[string]any{}
		for _, r := range w.Body().([]*replify.WorkerResult) {
			m := r.Respond()
			delete(m, "duration") // varies between runs
			delete(m, "index")    // start order varies between runs
			items = append(items, m)
		}
		sort.Slice(items, func(i, j int) bool { return items[i]["name"].(string) < items[j]["name"].(string) })
		w.WithBody(items).Write(rw)
	}

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequest(http.MethodGet, "/status", nil))

	var out struct {
		StatusCode int              `json:"status_code"`
		Message    string           `json:"message"`
		Total      int              `json:"total"`
		Data       []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		fmt.Println("decode:", err)
		return
	}
	fmt.Println("HTTP status:", rec.Code, "| body status_code:", out.StatusCode)
	fmt.Println("message:", out.Message, "| total:", out.Total)
	fmt.Println("peak probes in flight:", peak.Load(), "(limit 3)")
	for _, it := range out.Data {
		fmt.Printf("  %-8v success=%-5v value=%v error=%v\n", it["name"], it["success"], it["value"], it["error"])
	}
}
```

Output:

```text
HTTP status: 207 | body status_code: 207
message: worker group: 1 of 6 task(s) failed | total: 6
peak probes in flight: 3 (limit 3)
  auth     success=true  value=up error=<nil>
  billing  success=true  value=up error=<nil>
  catalog  success=true  value=up error=<nil>
  ledger   success=true  value=up error=<nil>
  mail     success=false value=<nil> error=connection refused
  search   success=true  value=up error=<nil>
```

Take-away: 207 is the honest answer when part of the work failed, and the limit is enforced (peak 3).

### 2. A report with a deadline (race)

Three sections are rendered in parallel. One is too slow for the 150 ms deadline, so the answer is 504, yet the two finished sections remain readable in the body. A context that is already canceled gives 499.

```go
// A report builder with a deadline: sections that finish in time are kept, a section that is too slow
// turns the whole answer into 504, but the finished sections are still readable from the body.
package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/polarixa/replify"
)

func section(name string, d time.Duration) *replify.WorkerTask {
	return replify.NewWorkerTask(name, func(ctx context.Context) (any, error) {
		select {
		case <-time.After(d):
			return name + " rendered", nil
		case <-ctx.Done():
			return nil, ctx.Err() // stop when the deadline passes
		}
	})
}

func show(res interface {
	StatusCode() int
	Message() string
	Cause() error
	Body() any
}) {
	fmt.Println("status :", res.StatusCode())
	fmt.Println("message:", res.Message())
	fmt.Println("deadline exceeded:", errors.Is(res.Cause(), context.DeadlineExceeded))
	rs := res.Body().([]*replify.WorkerResult)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Name() < rs[j].Name() })
	for _, r := range rs {
		fmt.Printf("  %-9s success=%-5t value=%v\n", r.Name(), r.IsSuccess(), r.Value())
	}
}

func main() {
	tasks := []*replify.WorkerTask{section("summary", time.Millisecond), section("charts", time.Millisecond), section("raw-data", 5*time.Second)}

	fmt.Println("== deadline 150ms ==")
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	show(replify.RunWorkerGroup(ctx, 0, tasks))

	fmt.Println("== already canceled ==")
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	res := replify.RunWorkerGroup(ctx2, 0, tasks)
	fmt.Println("status :", res.StatusCode())
	fmt.Println("message:", res.Message())
	fmt.Println("canceled:", errors.Is(res.Cause(), context.Canceled))
}
```

Output:

```text
== deadline 150ms ==
status : 504
message: worker group: context deadline exceeded
deadline exceeded: true
  charts    success=true  value=charts rendered
  raw-data  success=false value=<nil>
  summary   success=true  value=summary rendered
== already canceled ==
status : 499
message: worker group: context canceled
canceled: true
```

Take-away: Check `StatusCode` first, then read the body: a timeout does not throw away finished work.

### 3. An ingest queue with load shedding (race)

A pool with no workers and a queue of two. `TrySubmit` refuses what does not fit, the pool is scaled up while it runs, a panicking job is recovered, and `Wait` summarizes four results as 207.

```go
// An ingest queue: a pool with a bounded queue. Producers use TrySubmit to shed load instead of
// blocking, the pool is scaled up while it runs, a panicking job is contained, and Wait summarizes it.
package main

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync/atomic"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/workergroup"
)

func main() {
	var recovered atomic.Int32
	ctx := context.Background()

	// No workers yet and a queue of 2: the queue is the only place a job can wait.
	p := replify.NewPool(ctx, 0,
		workergroup.WithQueueSize(2),
		workergroup.WithPoolPanicRecovery(func(v any, stack []byte) { recovered.Add(1) }))

	ok := func(ctx context.Context) error { return nil }
	for _, name := range []string{"batch-1", "batch-2", "batch-3", "batch-4"} {
		fmt.Printf("TrySubmit %s: %t\n", name, p.TrySubmit(name, ok))
	}

	// Scale up while jobs are waiting; the two queued jobs now run.
	n, err := p.ScaleBy(2)
	fmt.Println("scaled to", n, "workers, err:", err)

	// A job that fails and a job that panics; the rest of the pool keeps going.
	reply := p.SubmitReply(ctx, "bad-record", func(ctx context.Context) error { return errors.New("invalid row 17") })
	fmt.Println("SubmitReply:", reply.StatusCode(), reply.Message())
	_ = p.Submit(ctx, "poison", func(ctx context.Context) error { panic("nil schema") })

	p.Close()
	late := p.SubmitReply(ctx, "late", ok)
	fmt.Println("after Close:", late.StatusCode(), errors.Is(late.Cause(), workergroup.ErrPoolClosed))

	res := p.Wait()
	fmt.Println("Wait:", res.StatusCode(), res.Message())
	fmt.Println("total:", res.Total(), "panics recovered:", recovered.Load())
	rs := res.Body().([]*replify.WorkerResult)
	sort.Slice(rs, func(i, j int) bool { return rs[i].Name() < rs[j].Name() }) // start order varies between runs
	for _, r := range rs {
		if !r.IsSuccess() {
			fmt.Println("  failed:", r.Name(), "->", r.Cause())
		}
	}
}
```

Output:

```text
TrySubmit batch-1: true
TrySubmit batch-2: true
TrySubmit batch-3: false
TrySubmit batch-4: false
scaled to 2 workers, err: <nil>
SubmitReply: 202 job "bad-record" queued for processing
after Close: 503 true
Wait: 207 worker pool: 2 of 4 task(s) failed
total: 4 panics recovered: 1
  failed: bad-record -> invalid row 17
  failed: poison -> replify: task panicked before completing
```

Take-away: Use `TrySubmit` to shed load, `WithPoolPanicRecovery` to keep workers alive, and `Close` before `Wait`.

## Troubleshooting

| Symptom                                  | Check                                                                              |
| ---------------------------------------- | ---------------------------------------------------------------------------------- |
| `Pool.Wait` blocks forever               | Call `Close` before `Wait`, or cancel the pool context.                            |
| The response body shows `"data":[{},{}]` | Convert each `*WorkerResult` with `Respond` before `Write`.                        |
| Output order changes between runs        | Expected: results are in start order. Sort by `Name`.                              |
| 504 or 499 although tasks finished       | The context ended before `Wait` returned. Read the finished results from the body. |
| A job panic kills the process            | Add `WithPanicRecovery` (group) or `WithPoolPanicRecovery` (pool).                 |

## More

- [API reference](../api/workergroup.md) · [Design](../design/workergroup.md)
- Source: `workergroup.go`, `pkg/workergroup/`

## License

Licensed under the **Apache License 2.0**; see [LICENSE](../../LICENSE).
