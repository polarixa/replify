package replify_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

// plainWriter is an http.ResponseWriter that cannot flush and does not unwrap.
type plainWriter struct {
	h      http.Header
	status int
	body   strings.Builder
}

func newPlainWriter() *plainWriter { return &plainWriter{h: http.Header{}} }

func (p *plainWriter) Header() http.Header         { return p.h }
func (p *plainWriter) WriteHeader(code int)        { p.status = code }
func (p *plainWriter) Write(b []byte) (int, error) { return p.body.Write(b) }

// countingWriter counts flushes and can fail writes after failAfter successful ones.
type countingWriter struct {
	*httptest.ResponseRecorder
	flushes   int
	writes    int
	failAfter int // fail every Write once writes > failAfter; <0 disables
}

func newCountingWriter() *countingWriter {
	return &countingWriter{ResponseRecorder: httptest.NewRecorder(), failAfter: -1}
}

func (c *countingWriter) Flush() {
	c.flushes++
	c.ResponseRecorder.Flush()
}

func (c *countingWriter) Write(b []byte) (int, error) {
	c.writes++
	if c.failAfter >= 0 && c.writes > c.failAfter {
		return 0, errors.New("broken pipe")
	}
	return c.ResponseRecorder.Write(b)
}

// unwrapWriter hides the Flusher behind the Unwrap convention, like router middleware does.
type unwrapWriter struct{ inner http.ResponseWriter }

func (u *unwrapWriter) Header() http.Header         { return u.inner.Header() }
func (u *unwrapWriter) WriteHeader(code int)        { u.inner.WriteHeader(code) }
func (u *unwrapWriter) Write(b []byte) (int, error) { return u.inner.Write(b) }
func (u *unwrapWriter) Unwrap() http.ResponseWriter { return u.inner }

func TestSSEWriter_Open_Headers(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	cw.Header().Set("Content-Length", "99")           // must be removed
	cw.Header().Set("X-Custom", "before-first-write") // must survive and be sent
	s := replify.New().OK().WithMessage("hi").SSE()
	if err := s.Open(cw); err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	res := cw.Result()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", res.StatusCode)
	}
	want := map[string]string{
		"Content-Type":      "text/event-stream; charset=utf-8",
		"Cache-Control":     "no-cache",
		"X-Accel-Buffering": "no",
		"X-Custom":          "before-first-write",
	}
	for k, v := range want {
		if got := res.Header.Get(k); got != v {
			t.Errorf("header %s = %q, want %q", k, got, v)
		}
	}
	if res.Header.Get("Content-Length") != "" {
		t.Error("Content-Length must not be set")
	}
	if res.Header.Get("Connection") != "" {
		t.Error("Connection must not be set by default")
	}
	if res.Header.Get("X-Request-ID") == "" {
		t.Error("wrapper metadata headers should be sent")
	}
	if cw.flushes != 1 {
		t.Fatalf("Open must flush once, got %d", cw.flushes)
	}
}

func TestSSEWriter_Options(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	s := replify.New().OK().SSE().WithKeepAliveHeader().WithoutAccelBuffering().WithWriteTimeout(1e9)
	if err := s.Open(rec); err != nil {
		t.Fatal(err)
	}
	h := rec.Result().Header
	if h.Get("Connection") != "keep-alive" {
		t.Error("Connection: keep-alive expected")
	}
	if h.Get("X-Accel-Buffering") != "" {
		t.Error("X-Accel-Buffering must be omitted")
	}
	if err := s.Send(replify.NewSSEEvent().WithData("x")); err != nil {
		t.Fatalf("Send with write timeout on a recorder: %v", err)
	}
}

func TestSSEWriter_Open_OpenTwiceIsNoop(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	s := replify.New().OK().SSE()
	if err := s.Open(cw); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(cw); err != nil {
		t.Fatalf("second Open: %v", err)
	}
	if cw.flushes != 1 {
		t.Fatalf("flushes = %d, want 1", cw.flushes)
	}
}

func TestSSEWriter_Open_NonSuccessWritesJSON(t *testing.T) {
	t.Parallel()

	for name, w := range map[string]func() *replify.SSEWriter{
		"404": func() *replify.SSEWriter { return replify.New().NotFound().WithMessage("nope").SSE() },
		"500": func() *replify.SSEWriter { return replify.New().InternalServerError().SSE() },
		"204": func() *replify.SSEWriter { return replify.New().NoContent().SSE() },
	} {
		rec := httptest.NewRecorder()
		err := w().Open(rec)
		if !errors.Is(err, replify.ErrSSENotStreamable) {
			t.Fatalf("%s: err = %v, want ErrSSENotStreamable", name, err)
		}
		if ct := rec.Header().Get("Content-Type"); strings.Contains(ct, "event-stream") {
			t.Fatalf("%s: must not start a stream, Content-Type=%q", name, ct)
		}
		if name != "204" && !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
			t.Fatalf("%s: JSON error response expected, got %q", name, rec.Header().Get("Content-Type"))
		}
	}
	rec := httptest.NewRecorder()
	_ = replify.New().NotFound().WithMessage("nope").SSE().Open(rec)
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "nope") {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
}

func TestSSEWriter_Open_FlushUnsupported(t *testing.T) {
	t.Parallel()

	pw := newPlainWriter()
	err := replify.New().OK().SSE().Open(pw)
	if !errors.Is(err, replify.ErrSSEFlushUnsupported) {
		t.Fatalf("err = %v, want ErrSSEFlushUnsupported", err)
	}
	if pw.status != 0 || pw.body.Len() != 0 || len(pw.h) != 0 {
		t.Fatalf("nothing may be written: status=%d body=%q headers=%v", pw.status, pw.body.String(), pw.h)
	}
}

func TestSSEWriter_Open_NilInputs(t *testing.T) {
	t.Parallel()

	var s *replify.SSEWriter
	if err := s.Open(httptest.NewRecorder()); !errors.Is(err, replify.ErrSSENotStreamable) {
		t.Fatalf("nil writer Open: %v", err)
	}
	if err := s.Send(replify.NewSSEEvent().WithData("x")); err == nil {
		t.Fatal("nil writer Send must fail")
	}
	if err := replify.New().OK().SSE().Open(nil); err == nil {
		t.Fatal("nil ResponseWriter must fail")
	}
	if err := replify.New().OK().SSE().Send(replify.NewSSEEvent().WithData("x")); !errors.Is(err, replify.ErrSSENotOpen) {
		t.Fatalf("Send before Open: %v", err)
	}
}

func TestSSEWriter_Send_FlushesPerEvent(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	s := replify.New().OK().SSE()
	if err := s.Open(cw); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := s.Send(replify.NewSSEEvent().WithData("x")); err != nil {
			t.Fatal(err)
		}
	}
	if cw.flushes != 4 { // open + 3 events
		t.Fatalf("flushes = %d, want 4", cw.flushes)
	}
	if cw.writes != 3 {
		t.Fatalf("writes = %d, want exactly 1 Write per event", cw.writes)
	}
	if got := cw.Body.String(); got != "data: x\n\ndata: x\n\ndata: x\n\n" {
		t.Fatalf("body = %q", got)
	}
}

func TestSSEWriter_Send_ErrorsAndInjection(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	s := replify.New().OK().SSE()
	if err := s.Open(cw); err != nil {
		t.Fatal(err)
	}
	if err := s.Send(replify.NewSSEEvent().WithEvent("a\nb")); !errors.Is(err, replify.ErrSSEInvalidField) {
		t.Fatalf("injection: %v", err)
	}
	if cw.Body.Len() != 0 {
		t.Fatalf("rejected event must not write anything, got %q", cw.Body.String())
	}
	cw.failAfter = 0
	if err := s.Send(replify.NewSSEEvent().WithData("x")); err == nil {
		t.Fatal("write error must be returned")
	}
}

func TestSSEWriter_UnwrapChain(t *testing.T) {
	t.Parallel()

	cw := newCountingWriter()
	w := &unwrapWriter{inner: &unwrapWriter{inner: cw}} // Flusher only reachable through Unwrap
	if err := replify.New().OK().WriteSSE(w, replify.NewSSEEvent().WithData("hi")); err != nil {
		t.Fatalf("WriteSSE through Unwrap: %v", err)
	}
	if cw.flushes != 2 {
		t.Fatalf("flushes = %d, want 2", cw.flushes)
	}
	if cw.Body.String() != "data: hi\n\n" {
		t.Fatalf("body = %q", cw.Body.String())
	}
}

func TestWrapper_WriteSSE(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	err := replify.New().OK().WriteSSE(rec,
		replify.NewSSEEvent().WithEvent("token").WithID("msg-123").WithData(map[string]string{"content": "Hello"}).WithRetry(3000),
		nil,
		replify.NewSSEEvent().WithComment("done"))
	if err != nil {
		t.Fatal(err)
	}
	want := "id: msg-123\nevent: token\nretry: 3000\ndata: {\"content\":\"Hello\"}\n\n: done\n\n"
	if got := rec.Body.String(); got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
	if !rec.Flushed {
		t.Fatal("recorder must be flushed")
	}
}
