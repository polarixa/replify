package replify

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// failingWriter is a ResponseWriter whose Write fails.
type failingWriter struct{ h http.Header }

func (f *failingWriter) Header() http.Header       { return f.h }
func (f *failingWriter) Write([]byte) (int, error) { return 0, errors.New("client gone") }
func (f *failingWriter) WriteHeader(int)           {}

// panickingWriter is a ResponseWriter whose Write panics.
type panickingWriter struct{ h http.Header }

func (p *panickingWriter) Header() http.Header       { return p.h }
func (p *panickingWriter) Write([]byte) (int, error) { panic("writer exploded") }
func (p *panickingWriter) WriteHeader(int)           {}

func isReleased(w *wrapper) bool { return w.pool.state.Load() == poolStateReleased }

func TestAutoReleaseAfterWrite(t *testing.T) {
	w := Acquire()
	rec := httptest.NewRecorder()
	out := w.OK().WithBody(map[string]string{"id": "1"}).WithMessage("Success").AutoRelease().Write(rec)

	if !isReleased(w) {
		t.Fatal("the wrapper was not released after Write")
	}
	if out == w {
		t.Fatal("Write must return a detached result, not the released wrapper")
	}
	if out.IsError() || out.StatusCode() != http.StatusOK || out.Message() != "Success" {
		t.Errorf("unexpected outcome: status %d, message %q, err %v", out.StatusCode(), out.Message(), out.Cause())
	}
	if rec.Code != http.StatusOK || rec.Body.Len() == 0 {
		t.Errorf("the response was not written: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if w.message != "" || w.data != nil {
		t.Error("the released wrapper still holds the response")
	}
}

func TestAutoReleaseWritesSameBytes(t *testing.T) {
	pinned := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	write := func(w *wrapper) string {
		w.OK().WithBody(map[string]string{"id": "1"}).WithMessage("Success")
		w.Meta().WithRequestID("req-1").WithRequestedTime(pinned)
		rec := httptest.NewRecorder()
		w.Write(rec)
		return rec.Body.String()
	}
	plain := write(Acquire())
	auto := write(Acquire().AutoRelease())
	if plain != auto || plain == "" {
		t.Errorf("AutoRelease changed the response:\n plain %s\n auto  %s", plain, auto)
	}
}

func TestAutoReleaseWhenWriteFails(t *testing.T) {
	w := Acquire()
	out := w.OK().WithBody("x").AutoRelease().Write(&failingWriter{h: http.Header{}})
	if !isReleased(w) {
		t.Error("the wrapper was not released after a failed write")
	}
	if !out.IsError() {
		t.Error("the failure must be visible on the returned result")
	}
}

func TestAutoReleaseWhenWriterPanics(t *testing.T) {
	w := Acquire()
	defer func() {
		if r := recover(); r == nil {
			t.Error("the panic must propagate")
		}
		if !isReleased(w) {
			t.Error("the wrapper was not released when the writer panicked")
		}
	}()
	w.OK().WithBody("x").AutoRelease().Write(&panickingWriter{h: http.Header{}})
}

// TestAutoReleaseOnceThroughNestedWrite covers Write calling WriteJSON (or WriteBinary): the
// wrapper must go back to the pool once, so two later Acquire calls never share it.
func TestAutoReleaseOnceThroughNestedWrite(t *testing.T) {
	bodies := map[string]any{"json": map[string]string{"a": "b"}, "binary": []byte("raw")}
	for name, body := range bodies {
		for i := 0; i < 100; i++ {
			w := Acquire().OK().WithBody(body).AutoRelease()
			w.Write(httptest.NewRecorder())
			a, b := Acquire(), Acquire()
			if a == b {
				t.Fatalf("%s: the wrapper was released twice", name)
			}
			a.Release()
			b.Release()
		}
	}
}

func TestAutoReleaseOtherWriteMethods(t *testing.T) {
	t.Run("WriteJSON", func(t *testing.T) {
		w := Acquire().OK().WithBody("x").AutoRelease()
		w.WriteJSON(httptest.NewRecorder())
		if !isReleased(w) {
			t.Error("not released")
		}
	})
	t.Run("WriteFile with a missing file", func(t *testing.T) {
		w := Acquire().OK().AutoRelease()
		w.filepath = "/does/not/exist.bin"
		out := w.WriteFile(httptest.NewRecorder())
		if !isReleased(w) {
			t.Error("not released")
		}
		if !out.IsError() {
			t.Error("the failure must be visible on the returned result")
		}
	})
}

func TestAutoReleaseNoOpForNewAndNil(t *testing.T) {
	w := New().OK().WithBody("x")
	if w.AutoRelease() != w || w.autoRelease {
		t.Error("AutoRelease on a wrapper made by New must do nothing")
	}
	if out := w.Write(httptest.NewRecorder()); out != w {
		t.Error("Write on a wrapper made by New must return the wrapper")
	}
	var nilW *wrapper
	if nilW.AutoRelease() != nil {
		t.Error("AutoRelease on nil must return nil")
	}
}
