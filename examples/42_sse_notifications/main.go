// Package main shows a notification feed: GET /v1/notifications streams to many subscribers at
// once. A request without a valid bearer token is answered with a normal replify JSON 401 and no
// stream; subscribers receive what the hub publishes, plus ":" heartbeat comments so proxies keep
// the idle connection open.
//
// Run:      go run ./examples/42_sse_notifications
// Expected: a 401 for the missing token, then the three notifications received by each of two
// subscribers and whether a heartbeat was seen.
//
// Notes: "example-token" is a fake credential. Each subscriber has its own channel; the hub never
// blocks on a slow one (it drops the message instead). The handler unsubscribes when the client
// leaves.
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

const token = "example-token"

// hub fans published messages out to every subscriber.
type hub struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func (h *hub) subscribe() chan string {
	ch := make(chan string, 8)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *hub) unsubscribe(ch chan string) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

func (h *hub) publish(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- msg:
		default: // a slow subscriber must not block the others
		}
	}
}

func (h *hub) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func (h *hub) handler(rw http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+token {
		replify.New().WithStatusCode(http.StatusUnauthorized).WithMessage("missing or invalid token").SSE().Open(rw)
		return
	}
	sub := h.subscribe()
	defer h.unsubscribe(sub)

	type item struct {
		text      string
		heartbeat bool
	}
	items := make(chan item)
	go func() { // merge notifications and heartbeats into one channel for SSEStream
		defer close(items)
		tick := time.NewTicker(30 * time.Millisecond)
		defer tick.Stop()
		for {
			var it item
			select {
			case msg := <-sub:
				it = item{text: msg}
			case <-tick.C:
				it = item{heartbeat: true}
			case <-r.Context().Done():
				return
			}
			select {
			case items <- it:
			case <-r.Context().Done():
				return
			}
		}
	}()
	res := replify.SSEStream(r.Context(), replify.New().OK().WithMessage("notifications").SSE(), rw, items,
		func(it item) *replify.SSEEvent {
			if it.heartbeat {
				return replify.NewSSEEvent().WithComment("heartbeat")
			}
			return replify.NewSSEEvent().WithEvent("notification").WithData(it.text)
		})
	if res.IsError() {
		slogger.Debug("subscriber left", slogger.Err(res.Cause()))
	}
}

type result struct {
	got       []string
	heartbeat bool
}

// subscribeClient reads until it has want notifications, signalling ready once the stream is open.
func subscribeClient(url string, want int, ready chan<- struct{}) (result, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return result{}, err
	}
	defer resp.Body.Close()
	close(ready) // the response headers are in: the hub already has this subscriber

	var out result
	err = exutil.ReadEvents(resp.Body, func(ev exutil.Event) bool {
		switch {
		case ev.Comment == "heartbeat":
			out.heartbeat = true
		case ev.Name == "notification":
			out.got = append(out.got, ev.Data)
		}
		return len(out.got) < want
	})
	return out, err
}

func run() error {
	h := &hub{subs: map[chan string]struct{}{}}
	srv := httptest.NewServer(http.HandlerFunc(h.handler))
	defer srv.Close()

	resp, err := http.Get(srv.URL) // no token
	if err != nil {
		return err
	}
	slogger.Info("without token", slogger.Int("status", resp.StatusCode), slogger.String("content_type", resp.Header.Get("Content-Type")))
	if err := resp.Body.Close(); err != nil {
		return err
	}

	msgs := []string{"build passed", "deploy started", "deploy finished"}
	names := []string{"alice", "bob"}
	results := make([]result, len(names))
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i := range names {
		ready := make(chan struct{})
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = subscribeClient(srv.URL, len(msgs), ready)
		}()
		<-ready
	}
	slogger.Info("subscribers connected", slogger.Int("count", h.count()))

	for _, m := range msgs {
		h.publish(m)
		time.Sleep(60 * time.Millisecond) // long enough for a heartbeat in between
	}
	wg.Wait()

	for i, name := range names {
		if errs[i] != nil {
			return errs[i]
		}
		slogger.Info("subscriber result", slogger.String("name", name),
			slogger.Int("received", len(results[i].got)), slogger.Bool("heartbeat_seen", results[i].heartbeat))
		for _, m := range results[i].got {
			slogger.Info("notification", slogger.String("name", name), slogger.String("text", m))
		}
	}
	time.Sleep(50 * time.Millisecond) // let the handlers notice the disconnects
	slogger.Info("subscribers left", slogger.Int("count", h.count()))
	return nil
}
