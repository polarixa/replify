package replify_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/polarixa/replify"
)

func rawSSE() *replify.SSEWriter {
	return replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
}

func toEvent(v int) *replify.SSEEvent {
	return replify.NewSSEEvent().WithID(fmt.Sprint(v)).WithData(v)
}

func TestSSEStream_OrderAndCloseEndsCleanly(t *testing.T) {
	t.Parallel()

	ch := make(chan int)
	go func() {
		defer close(ch)
		for i := 1; i <= 3; i++ {
			ch <- i
		}
	}()
	cw := newCountingWriter()
	if err := resErr(replify.SSEStream(context.Background(), rawSSE(), cw, ch, toEvent)); err != nil {
		t.Fatalf("SSEStream() = %v, want nil", err)
	}
	want := "id: 1\ndata: 1\n\nid: 2\ndata: 2\n\nid: 3\ndata: 3\n\n"
	if got := cw.Body.String(); got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	if cw.flushes != 4 {
		t.Fatalf("flushes = %d, want 4", cw.flushes)
	}
}

func TestSSEStream_MapperNilSkips(t *testing.T) {
	t.Parallel()

	ch := make(chan int, 4)
	for i := 1; i <= 4; i++ {
		ch <- i
	}
	close(ch)
	rec := httptest.NewRecorder()
	err := resErr(replify.SSEStream(context.Background(), rawSSE(), rec, ch, func(v int) *replify.SSEEvent {
		if v%2 == 1 {
			return nil
		}
		return toEvent(v)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != "id: 2\ndata: 2\n\nid: 4\ndata: 4\n\n" {
		t.Fatalf("body = %q", got)
	}
}

func TestSSEStream_ContextCancelStopsPromptly(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan int) // never sends
	done := make(chan error, 1)
	go func() { done <- resErr(replify.SSEStream(ctx, rawSSE(), httptest.NewRecorder(), ch, toEvent)) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SSEStream did not stop after cancel")
	}
}

func TestSSEStream_CancelledBeforeStartWritesNothing(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rec := httptest.NewRecorder()
	ch := make(chan int, 1)
	ch <- 1
	if err := resErr(replify.SSEStream(ctx, rawSSE(), rec, ch, toEvent)); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if rec.Body.Len() != 0 || rec.Flushed {
		t.Fatal("nothing may be written for an already cancelled context")
	}
}

func TestSSEStream_WriteErrorStops(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	cw.failAfter = 1 // second event fails
	ch := make(chan int, 5)
	for i := 1; i <= 5; i++ {
		ch <- i
	}
	err := resErr(replify.SSEStream(context.Background(), rawSSE(), cw, ch, toEvent))
	if err == nil || !strings.Contains(err.Error(), "broken pipe") {
		t.Fatalf("err = %v, want write error", err)
	}
	if cw.writes != 2 {
		t.Fatalf("writes = %d, want stop right after the failure", cw.writes)
	}
}

func TestSSEStream_InvalidEventStops(t *testing.T) {
	t.Parallel()

	ch := make(chan int, 1)
	ch <- 1
	err := resErr(replify.SSEStream(context.Background(), rawSSE(), httptest.NewRecorder(), ch,
		func(int) *replify.SSEEvent { return replify.NewSSEEvent().WithEvent("a\nb") }))
	if !errors.Is(err, replify.ErrSSEInvalidField) {
		t.Fatalf("err = %v", err)
	}
}

func TestSSEStream_BadArguments(t *testing.T) {
	t.Parallel()

	ch := make(chan int)
	if err := resErr(replify.SSEStream(context.Background(), rawSSE(), httptest.NewRecorder(), nil, toEvent)); err == nil {
		t.Fatal("nil channel must fail")
	}
	if err := resErr(replify.SSEStream[int](context.Background(), rawSSE(), httptest.NewRecorder(), ch, nil)); err == nil {
		t.Fatal("nil mapper must fail")
	}
	// nil ctx behaves like Background.
	var nilCtx context.Context
	close(ch)
	if err := resErr(replify.SSEStream(nilCtx, rawSSE(), httptest.NewRecorder(), ch, toEvent)); err != nil {
		t.Fatalf("nil ctx: %v", err)
	}
}

func TestSSEStream_NonSuccessWrapperWritesJSON(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	ch := make(chan int)
	err := resErr(replify.SSEStream(context.Background(), replify.New().BadRequest().WithMessage("bad").SSE(), rec, ch, toEvent))
	if !errors.Is(err, replify.ErrSSENotStreamable) {
		t.Fatalf("err = %v", err)
	}
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "bad") {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestSSEWriter_Stream_AnyChannel(t *testing.T) {
	t.Parallel()

	ch := make(chan any, 2)
	ch <- "a"
	ch <- 7
	close(ch)
	rec := httptest.NewRecorder()
	err := resErr(rawSSE().Stream(context.Background(), rec, ch, func(v any) *replify.SSEEvent {
		return replify.NewSSEEvent().WithEvent("update").WithData(v)
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Body.String(); got != "event: update\ndata: a\n\nevent: update\ndata: 7\n\n" {
		t.Fatalf("body = %q", got)
	}
}

func TestSSEStream_NoGoroutineLeak(t *testing.T) {
	// Not parallel: it counts goroutines.
	settle := func() int {
		for i := 0; i < 20; i++ {
			runtime.GC()
			time.Sleep(10 * time.Millisecond)
		}
		return runtime.NumGoroutine()
	}
	before := settle()
	for i := 0; i < 50; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan int, 2)
		ch <- 1
		ch <- 2
		done := make(chan struct{})
		go func() {
			defer close(done)
			_ = replify.SSEStream(ctx, rawSSE(), httptest.NewRecorder(), ch, toEvent)
		}()
		time.Sleep(time.Millisecond)
		cancel()
		<-done
	}
	if after := settle(); after > before+2 {
		t.Fatalf("goroutines: before=%d after=%d", before, after)
	}
}

// TestSSEStream_EndToEnd runs a real server and parses the stream like a client would.
func TestSSEStream_EndToEnd(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ch := make(chan int)
		go func() {
			defer close(ch)
			for i := 1; i <= 3; i++ {
				select {
				case ch <- i:
				case <-r.Context().Done():
					return
				}
			}
		}()
		_ = replify.SSEStream(r.Context(), replify.New().OK().WithMessage("e2e").SSE(), rw, ch, toEvent)
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if resp.Header.Get("Content-Length") != "" {
		t.Fatal("Content-Length must be absent")
	}
	evs := parseSSE(resp.Body)
	if len(evs) != 4 || evs[0].Event != replify.SSEEnvelopeEvent || !strings.Contains(evs[0].Data, "e2e") {
		t.Fatalf("events = %+v", evs)
	}
	for i := 1; i <= 3; i++ {
		if evs[i].ID != fmt.Sprint(i) || evs[i].Data != fmt.Sprint(i) {
			t.Fatalf("event %d = %+v", i, evs[i])
		}
	}
}

// TestSSEStream_ClientDisconnectMidStream checks that the handler returns once the client leaves.
func TestSSEStream_ClientDisconnectMidStream(t *testing.T) {
	t.Parallel()

	handlerErr := make(chan error, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		ch := make(chan int)
		go func() {
			defer close(ch)
			for i := 0; ; i++ {
				select {
				case ch <- i:
					time.Sleep(5 * time.Millisecond)
				case <-r.Context().Done():
					return
				}
			}
		}()
		handlerErr <- resErr(replify.SSEStream(r.Context(), rawSSE(), rw, ch, toEvent))
	}))
	defer srv.Close()

	resp, err := http.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	sc := bufio.NewScanner(resp.Body)
	got := 0
	for sc.Scan() && got < 2 {
		if strings.HasPrefix(sc.Text(), "data:") {
			got++
		}
	}
	if got < 2 {
		t.Fatalf("read only %d events before the stream ended: %v", got, sc.Err())
	}
	resp.Body.Close() // client disconnects in the middle of the stream

	select {
	case err := <-handlerErr:
		if err == nil {
			t.Fatal("handler must report the disconnect, got nil")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("handler still streaming after the client disconnected")
	}
}
