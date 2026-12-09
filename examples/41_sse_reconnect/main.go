// Package main shows how an SSE client resumes after a dropped connection. Every event carries an
// id; on reconnect the client sends the last id it saw in the Last-Event-ID header, and the server
// replays only what was missed. No event is lost and none is delivered twice.
//
// Run:      go run ./examples/41_sse_reconnect
// Expected: events 1 to 3 on the first connection, then 4 to 6 on the second.
//
// Notes: browsers do this automatically with EventSource; a Go client does it by hand. The server
// needs a way to look events up by id (here an in-memory log); a real service would use a
// database or a stream with offsets.
package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

// eventLog is the server's history; the id of an event is its position, starting at 1.
var eventLog = []string{"order created", "payment received", "packed", "shipped", "out for delivery", "delivered"}

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

type entry struct {
	ID   int
	Text string
}

func events(rw http.ResponseWriter, r *http.Request) {
	last, _ := strconv.Atoi(r.Header.Get("Last-Event-ID")) // empty or invalid means "from the start"
	missed := make(chan entry)
	go func() {
		defer close(missed)
		for i := last; i < len(eventLog); i++ {
			select {
			case missed <- entry{ID: i + 1, Text: eventLog[i]}:
			case <-r.Context().Done():
				return
			}
		}
	}()
	res := replify.SSEStream(r.Context(), replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone), rw, missed,
		func(e entry) *replify.SSEEvent {
			return replify.NewSSEEvent().WithID(strconv.Itoa(e.ID)).WithEvent("order").WithData(e.Text).WithRetry(1000)
		})
	if res.IsError() {
		slogger.Debug("stream ended", slogger.Err(res.Cause())) // the first client leaves on purpose
	}
}

// connect reads up to limit events and returns the id of the last one it saw.
func connect(url, lastID string, limit int) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	seen := 0
	err = exutil.ReadEvents(resp.Body, func(ev exutil.Event) bool {
		slogger.Info("event", slogger.String("id", ev.ID), slogger.String("data", ev.Data), slogger.String("last_event_id_sent", lastID))
		lastID = ev.ID
		seen++
		return seen < limit
	})
	return lastID, err
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(events))
	defer srv.Close()

	last, err := connect(srv.URL, "", 3) // the connection "drops" after three events
	if err != nil {
		return err
	}
	slogger.Info("connection dropped", slogger.String("last_id", last))
	_, err = connect(srv.URL, last, len(eventLog)) // reconnect: only the missed events arrive
	return err
}
