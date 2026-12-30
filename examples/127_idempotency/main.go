// Package main demonstrates IdempotencyMiddleware: a retried POST with the same
// Idempotency-Key gets the first response again and the handler does not run twice.
//
// Run: go run ./examples/127_idempotency
// Expected: 201 (new), 201 (replayed), 422 (key reused with another body), and
// one charge in total.
package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/integrations/idempotency/memorystore"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "example failed:", err)
		os.Exit(1)
	}
}

func run() error {
	var charges atomic.Int64
	payment := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		replify.New().
			Created().
			WithRequest(r).
			WithMessage("payment accepted").
			WithBody(map[string]any{"charge": charges.Add(1)}).
			WriteJSON(w)
	})

	// Use integrations/idempotency/redisstore when more than one instance serves the API.
	store := memorystore.New(24 * time.Hour)
	mux := http.NewServeMux()
	mux.Handle("/api/v1/payments", replify.IdempotencyMiddleware(store)(payment))

	// Recovery outside the idempotency middleware keeps a panic retryable.
	srv := httptest.NewServer(replify.Recovery()(mux))
	defer srv.Close()

	client := &http.Client{Timeout: 5 * time.Second}
	for _, body := range []string{`{"amount":100}`, `{"amount":100}`, `{"amount":999}`} {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/payments", strings.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set(replify.HeaderIdempotencyKey.String(), "order-1001")

		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		out, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return err
		}
		fmt.Printf("%s -> %d replayed=%q\n%s\n", body, resp.StatusCode,
			resp.Header.Get(replify.HeaderXIdempotentReplayed.String()), out)
	}
	fmt.Println("charges:", charges.Load())
	return nil
}
