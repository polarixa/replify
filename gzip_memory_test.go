package replify

import (
	"compress/gzip"
	"net/http"
	"runtime"
	"testing"
)

// discardResponse is a ResponseWriter that drops everything.
type discardResponse struct{ h http.Header }

func (d *discardResponse) Header() http.Header         { return d.h }
func (d *discardResponse) WriteHeader(int)             {}
func (d *discardResponse) Write(p []byte) (int, error) { return len(p), nil }

// streamThroughGzip writes total bytes in 32 KiB chunks and returns the bytes allocated while doing it.
func streamThroughGzip(total int) uint64 {
	chunk := make([]byte, 32<<10)
	for i := range chunk {
		chunk[i] = byte(i*7 + i>>3)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	d := &discardResponse{h: http.Header{"Content-Type": {"text/plain"}}}
	g := newGzipResponseWriter(d, gzip.DefaultCompression, false)
	for n := 0; n < total; n += len(chunk) {
		g.Write(chunk)
	}
	g.Close()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestGzipMemoryIsBounded checks that memory does not grow with the body: a 16 MiB body allocates about as
// much as a 1 MiB one (at most one fresh gzip writer, about 800 KB, when the GC emptied the pool), because the data streams through the compressor's fixed buffers.
func TestGzipMemoryIsBounded(t *testing.T) {
	if testing.Short() {
		t.Skip("streams 16 MiB")
	}
	streamThroughGzip(1 << 20) // warm the pool
	small := streamThroughGzip(1 << 20)
	large := streamThroughGzip(16 << 20)
	t.Logf("allocated: 1 MiB body = %d B, 16 MiB body = %d B", small, large)
	if large > small+(2<<20) {
		t.Fatalf("allocation grows with the body: small=%d large=%d", small, large)
	}
}
