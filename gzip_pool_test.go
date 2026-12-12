package replify

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestGzipPoolNoLeakBetweenResponses(t *testing.T) {
	for _, level := range []int{gzip.HuffmanOnly, gzip.DefaultCompression, gzip.NoCompression, gzip.BestSpeed, gzip.BestCompression} {
		for i := 0; i < 20; i++ {
			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "text/plain")
			g := newGzipResponseWriter(rec, level, false)
			want := fmt.Sprintf("response-%d-%s", i, strings.Repeat("z", i))
			g.Write([]byte(want))
			if err := g.Close(); err != nil {
				t.Fatal(err)
			}
			if got := gunzip(t, rec.Body.Bytes()); got != want {
				t.Fatalf("level %d iteration %d: got %q want %q", level, i, got, want)
			}
		}
	}
}

func TestGzipPoolReleasedWriterHoldsNoDestination(t *testing.T) {
	var sink countingWriter
	zw := acquireGzip(gzip.DefaultCompression, &sink)
	zw.Write([]byte("data"))
	zw.Close()
	releaseGzip(gzip.DefaultCompression, zw)
	before := sink.n
	// Writing to the released writer must go to io.Discard, never to the old destination.
	zw.Write([]byte("more"))
	zw.Close()
	if sink.n != before {
		t.Fatal("released writer still references its previous destination")
	}
}

type countingWriter struct{ n int }

func (c *countingWriter) Write(p []byte) (int, error) { c.n += len(p); return len(p), nil }

func TestGzipFailedCloseIsNotReturnedToPool(t *testing.T) {
	// Drain the pool for this level so that any Put would be observable.
	level := gzip.BestCompression
	for gzipPools[level-gzip.HuffmanOnly].Get() != nil {
	}
	fw := &failingResponse{}
	fw.Header().Set("Content-Type", "text/plain")
	g := newGzipResponseWriter(fw, level, false)
	g.Write([]byte("hello"))
	if err := g.Close(); err == nil {
		t.Fatal("expected a close error")
	}
	if zw, _ := gzipPools[level-gzip.HuffmanOnly].Get().(*gzip.Writer); zw != nil {
		t.Fatal("writer was returned to the pool after a failed Close")
	}
}

type failingResponse struct{ hdr http.Header }

func (f *failingResponse) Header() http.Header {
	if f.hdr == nil {
		f.hdr = http.Header{}
	}
	return f.hdr
}
func (f *failingResponse) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (f *failingResponse) WriteHeader(int)           {}

func TestGzipPoolStress(t *testing.T) {
	levels := []int{-2, -1, 0, 1, 5, 9}
	var wg sync.WaitGroup
	for g := 0; g < 32; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				rec := httptest.NewRecorder()
				rec.Header().Set("Content-Type", "text/plain")
				w := newGzipResponseWriter(rec, levels[(g+i)%len(levels)], false)
				want := fmt.Sprintf("g%d-i%d-%s", g, i, strings.Repeat("q", (g*i)%300))
				w.Write([]byte(want))
				w.Close()
				zr, err := gzip.NewReader(rec.Body)
				if err != nil {
					t.Error(err)
					return
				}
				got, _ := io.ReadAll(zr)
				if string(got) != want {
					t.Errorf("leak: got %q want %q", got, want)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
