// Package main shows SSE for a long-running job: GET /v1/jobs/42/events reports progress while the
// work runs, tags each event with an id, tells the client how long to wait before reconnecting
// (retry), and ends with a "complete" event that carries the result.
//
// Run:      go run ./examples/40_sse_job_progress
// Expected: one "progress" line per step (20% to 100%), then "complete" with the result.
//
// Notes: the job is a fake with five short steps. The sender stops when the request context is
// cancelled, so a client that leaves does not keep the job reporting to nobody.
package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

type update struct {
	Step    int
	Percent int
	Result  string // set on the last update
}

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func runJob(ctx context.Context) <-chan update {
	out := make(chan update)
	go func() {
		defer close(out)
		const steps = 5
		for i := 1; i <= steps; i++ {
			time.Sleep(5 * time.Millisecond) // the "work"
			u := update{Step: i, Percent: i * 100 / steps}
			if i == steps {
				u.Result = "report.pdf"
			}
			select {
			case out <- u:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

func jobEvents(rw http.ResponseWriter, r *http.Request) {
	first := true
	res := replify.SSEStream(r.Context(), replify.New().OK().WithMessage("job 42").SSE().WithEnvelope(replify.SSEEnvelopeNone),
		rw, runJob(r.Context()), func(u update) *replify.SSEEvent {
			ev := replify.NewSSEEvent().WithID(strconv.Itoa(u.Step))
			if first { // tell the client to wait 2s before reconnecting if the stream drops
				ev.WithRetry(2000)
				first = false
			}
			if u.Result != "" {
				return ev.WithEvent("complete").WithData(map[string]any{"percent": u.Percent, "result": u.Result})
			}
			return ev.WithEvent("progress").WithData(map[string]int{"percent": u.Percent})
		})
	if res.IsError() {
		slogger.Warn("job stream ended", slogger.Err(res.Cause()))
	}
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(jobEvents))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/v1/jobs/42/events", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	err = exutil.ReadEvents(resp.Body, func(ev exutil.Event) bool {
		var p struct {
			Percent int
			Result  string
		}
		if json.Unmarshal([]byte(ev.Data), &p) != nil {
			return true
		}
		slogger.Info(ev.Name, slogger.String("id", ev.ID), slogger.Int("percent", p.Percent), slogger.String("result", p.Result))
		return ev.Name != "complete" // stop reading once the job is done
	})
	return err
}
