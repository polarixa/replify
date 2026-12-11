// Package main demonstrates a shared scrubber under load: one handler uses pooled wrappers
// (Acquire plus AutoRelease), many goroutines call it at once, and no response leaks a secret while
// the scrubber is shared by all of them. Run it with -race.
//
// Run:      go run -race ./examples/57_scrub_concurrent_pooled
// Expected: "requests=200 leaked=0 missing_placeholder=0".
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

// scrubber is immutable once built, so every goroutine can use it without a lock.
var scrubber = replify.NewScrubberConfig().
	RedactKeys("password").
	RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`). // emails
	MustBuild()

func handler(rw http.ResponseWriter, r *http.Request) {
	n := r.URL.Query().Get("n")
	// The scrubber reference is cleared on release, so a recycled wrapper never keeps it.
	replify.Acquire().OK().
		WithScrubber(scrubber).
		WithDebuggingKV("password", "secret-"+n).
		WithDebuggingKV("email", "user"+n+"@example.com").
		AutoRelease().
		WriteJSON(rw)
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
	srv := httptest.NewServer(http.HandlerFunc(handler))
	defer srv.Close()

	const total = 200
	var leaked, missing atomic.Int64
	var firstErr atomic.Value
	var wg sync.WaitGroup
	client := &http.Client{Timeout: 10 * time.Second}
	for i := 0; i < total; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			resp, err := client.Get(fmt.Sprintf("%s/?n=%d", srv.URL, i))
			if err != nil {
				firstErr.CompareAndSwap(nil, err)
				return
			}
			defer resp.Body.Close()
			b, err := io.ReadAll(resp.Body)
			if err != nil {
				firstErr.CompareAndSwap(nil, err)
				return
			}
			body := string(b)
			if strings.Contains(body, fmt.Sprintf("secret-%d", i)) || strings.Contains(body, "@example.com") {
				leaked.Add(1)
			}
			if !strings.Contains(body, replify.DefaultScrubPlaceholder) {
				missing.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if err, ok := firstErr.Load().(error); ok {
		return fmt.Errorf("request failed: %w", err)
	}

	slogger.Info("load result",
		slogger.Int("requests", total),
		slogger.Int64("leaked", leaked.Load()),
		slogger.Int64("missing_placeholder", missing.Load()),
	)
	if leaked.Load() != 0 {
		return fmt.Errorf("%d responses leaked a secret", leaked.Load())
	}
	return nil
}
