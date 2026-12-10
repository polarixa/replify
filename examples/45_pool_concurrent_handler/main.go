// Package main demonstrates Acquire under concurrency: many requests share one handler that uses
// pooled wrappers, and no request sees data, a message or a request ID of another one.
//
// Run:      go run -race ./examples/45_pool_concurrent_handler
// Expected: one "pool check" log line with requests=200, wrong_bodies=0, duplicate_request_ids=0.
package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// envelope is the part of the response this example checks.
type envelope struct {
	Data    map[string]string `json:"data"`
	Message string            `json:"message"`
	Meta    struct {
		RequestID string `json:"request_id"`
	} `json:"meta"`
}

// echo answers with the "n" query parameter, using a pooled wrapper released when the handler
// returns. Each goroutine serving a request owns its wrapper, so no locking is needed.
func echo(rw http.ResponseWriter, r *http.Request) {
	n := r.URL.Query().Get("n")
	w := replify.Acquire()
	defer w.Release()
	w.OK().WithMessage("request " + n).WithBody(map[string]string{"n": n}).WriteJSON(rw)
}

func main() {
	// Development logger: text formatter on stdout. Use slogger.NewJSONFormatter() in production.
	slogger.SetGlobalLogger(slogger.New(
		slogger.WithOutput(os.Stdout),
		slogger.WithLevel(slogger.DebugLevel),
	))
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(echo))
	defer srv.Close()

	const total = 200
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		wrong  int
		dup    int
		seen   = make(map[string]bool, total)
		failed error
	)
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			want := fmt.Sprint(i)
			resp, err := http.Get(srv.URL + "?n=" + want)
			if err == nil {
				defer resp.Body.Close()
			}
			var env envelope
			if err == nil {
				err = json.NewDecoder(resp.Body).Decode(&env)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				failed = err
				return
			}
			if env.Data["n"] != want || env.Message != "request "+want {
				wrong++
			}
			if seen[env.Meta.RequestID] {
				dup++
			}
			seen[env.Meta.RequestID] = true
		}(i)
	}
	wg.Wait()
	if failed != nil {
		return fmt.Errorf("request failed: %w", failed)
	}

	slogger.Info("pool check",
		slogger.Int("requests", total),
		slogger.Int("wrong_bodies", wrong),
		slogger.Int("duplicate_request_ids", dup),
	)
	if wrong != 0 || dup != 0 {
		return fmt.Errorf("pooled wrappers leaked state between requests")
	}
	return nil
}
