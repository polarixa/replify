package replify

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func gunzip(t *testing.T, b []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not valid gzip: %v (body %q)", err, b)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return string(out)
}

func TestGzipWriterDecisions(t *testing.T) {
	t.Parallel()
	body := strings.Repeat("hello gzip ", 50)
	tests := []struct {
		name     string
		head     bool
		status   int
		pre      map[string]string
		body     string
		wantGzip bool
	}{
		{"json 200", false, 200, map[string]string{"Content-Type": "application/json"}, body, true},
		{"no status implies 200", false, 0, map[string]string{"Content-Type": "text/plain"}, body, true},
		{"HEAD", true, 200, map[string]string{"Content-Type": "text/plain"}, body, false},
		{"204", false, 204, map[string]string{"Content-Type": "text/plain"}, "", false},
		{"304", false, 304, nil, "", false},
		{"206", false, 206, map[string]string{"Content-Type": "text/plain", "Content-Range": "bytes 0-9/20"}, body, false},
		{"Content-Range", false, 200, map[string]string{"Content-Type": "text/plain", "Content-Range": "bytes 0-9/20"}, body, false},
		{"existing encoding", false, 200, map[string]string{"Content-Type": "text/plain", "Content-Encoding": "br"}, body, false},
		{"identity encoding is not encoding", false, 200, map[string]string{"Content-Type": "text/plain", "Content-Encoding": "identity"}, body, true},
		{"already compressed type", false, 200, map[string]string{"Content-Type": "image/png"}, body, false},
		{"zip", false, 200, map[string]string{"Content-Type": "application/zip"}, body, false},
		{"empty body", false, 200, map[string]string{"Content-Type": "text/plain"}, "", false},
		{"error status still compressed", false, 500, map[string]string{"Content-Type": "application/json"}, body, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			for k, v := range tc.pre {
				rec.Header().Set(k, v)
			}
			rec.Header().Set("Content-Length", "999")
			g := newGzipResponseWriter(rec, gzip.DefaultCompression, tc.head)
			if tc.status != 0 {
				g.WriteHeader(tc.status)
			}
			if tc.body != "" {
				if _, err := g.Write([]byte(tc.body)); err != nil {
					t.Fatal(err)
				}
			}
			if err := g.Close(); err != nil {
				t.Fatal(err)
			}
			res := rec.Result()
			got, _ := io.ReadAll(res.Body)
			ce := res.Header.Get("Content-Encoding")
			if tc.wantGzip {
				if ce != "gzip" {
					t.Fatalf("Content-Encoding = %q, want gzip", ce)
				}
				if res.Header.Get("Content-Length") != "" {
					t.Fatal("Content-Length must be removed")
				}
				if gunzip(t, got) != tc.body {
					t.Fatal("body mismatch")
				}
				return
			}
			if ce == "gzip" {
				t.Fatal("must not be compressed")
			}
			if string(got) != tc.body {
				t.Fatalf("plain body = %q, want %q", got, tc.body)
			}
			if tc.body == "" && len(got) != 0 {
				t.Fatalf("empty response has %d bytes", len(got))
			}
			if tc.status != 0 && res.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.status)
			}
		})
	}
}

func TestGzipWriterContentTypeSniffedFromPlainBytes(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	g := newGzipResponseWriter(rec, -1, false)
	g.Write([]byte("<html><body>" + strings.Repeat("x", 100) + "</body></html>"))
	g.Close()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html (not the gzip type)", ct)
	}
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("expected gzip")
	}
}

func TestGzipWriterLazyStart(t *testing.T) {
	t.Parallel()
	t.Run("WriteHeader without Write", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "application/json")
		g := newGzipResponseWriter(rec, -1, false)
		g.WriteHeader(201)
		if rec.Flushed || rec.Body.Len() != 0 {
			t.Fatal("nothing must be sent before Close")
		}
		g.Close()
		if rec.Code != 201 || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("code=%d len=%d ce=%q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Encoding"))
		}
	})
	t.Run("nothing at all", func(t *testing.T) {
		rec := httptest.NewRecorder()
		g := newGzipResponseWriter(rec, -1, false)
		g.Close()
		if rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatal("must stay untouched")
		}
	})
	t.Run("repeated WriteHeader is ignored", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/plain")
		g := newGzipResponseWriter(rec, -1, false)
		g.WriteHeader(202)
		g.WriteHeader(500)
		g.Write([]byte("x"))
		g.WriteHeader(404)
		g.Close()
		if rec.Code != 202 {
			t.Fatalf("code = %d, want 202", rec.Code)
		}
	})
	t.Run("write after close", func(t *testing.T) {
		rec := httptest.NewRecorder()
		rec.Header().Set("Content-Type", "text/plain")
		g := newGzipResponseWriter(rec, -1, false)
		g.Write([]byte("x"))
		g.Close()
		if _, err := g.Write([]byte("y")); err == nil {
			t.Fatal("expected error")
		}
		if err := g.Close(); err != nil {
			t.Fatalf("second Close: %v", err)
		}
	})
	t.Run("1xx is forwarded immediately", func(t *testing.T) {
		rec := &codeRecorder{ResponseRecorder: httptest.NewRecorder()}
		rec.Header().Set("Content-Type", "text/plain")
		g := newGzipResponseWriter(rec, -1, false)
		g.WriteHeader(103)
		if len(rec.codes) != 1 || rec.codes[0] != 103 {
			t.Fatalf("codes = %v, want [103]", rec.codes)
		}
		g.WriteHeader(200)
		g.Write([]byte("x"))
		g.Close()
		if len(rec.codes) != 2 || rec.codes[1] != 200 || gunzip(t, rec.Body.Bytes()) != "x" {
			t.Fatalf("codes = %v", rec.codes)
		}
	})
}

// codeRecorder records every WriteHeader call, including 1xx.
type codeRecorder struct {
	*httptest.ResponseRecorder
	codes []int
}

func (c *codeRecorder) WriteHeader(code int) {
	c.codes = append(c.codes, code)
	// Like a server, unlike ResponseRecorder, do not take a 1xx as final.
	if code >= http.StatusOK {
		c.ResponseRecorder.WriteHeader(code)
	}
}

func TestGzipWriterMultipleWritesAndETag(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Type", "text/plain")
	rec.Header().Set("ETag", `"v1"`)
	rec.Header().Set("Accept-Ranges", "bytes")
	g := newGzipResponseWriter(rec, gzip.BestSpeed, false)
	var want strings.Builder
	for i := 0; i < 100; i++ {
		s := strings.Repeat("ab", i)
		want.WriteString(s)
		g.Write([]byte(s))
	}
	g.Close()
	if gunzip(t, rec.Body.Bytes()) != want.String() {
		t.Fatal("multi-write mismatch")
	}
	if rec.Header().Get("ETag") != `W/"v1"` || rec.Header().Get("Accept-Ranges") != "" {
		t.Fatalf("entity headers: %v", rec.Header())
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushes int
}

func (f *flushRecorder) Flush() { f.flushes++; f.ResponseRecorder.Flush() }

func TestGzipWriterFlushAndUnwrap(t *testing.T) {
	t.Parallel()
	fr := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	fr.Header().Set("Content-Type", "text/plain")
	g := newGzipResponseWriter(fr, -1, false)
	g.Write([]byte("first chunk"))
	g.Flush()
	// After a flush the data so far is decodable without the trailer.
	zr, err := gzip.NewReader(bytes.NewReader(fr.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 11)
	if _, err := io.ReadFull(zr, buf); err != nil || string(buf) != "first chunk" {
		t.Fatalf("partial read = %q, %v", buf, err)
	}
	if fr.flushes != 1 {
		t.Fatalf("underlying flushes = %d", fr.flushes)
	}
	g.Write([]byte(" and more"))
	g.Close()
	if gunzip(t, fr.Body.Bytes()) != "first chunk and more" {
		t.Fatal("final body mismatch")
	}
	if http.NewResponseController(g) == nil || g.Unwrap() != http.ResponseWriter(fr) {
		t.Fatal("Unwrap must expose the underlying writer")
	}
	if err := http.NewResponseController(g).Flush(); err != nil {
		t.Fatalf("ResponseController.Flush: %v", err)
	}
}
