package replify_test

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

// benchWriter is a ResponseWriter that drops the body, so the benchmarks measure replify and compression only.
type benchWriter struct{ h http.Header }

func (b *benchWriter) Header() http.Header         { return b.h }
func (b *benchWriter) WriteHeader(int)             {}
func (b *benchWriter) Write(p []byte) (int, error) { return len(p), nil }

func benchBody(items int) []map[string]any {
	out := make([]map[string]any, items)
	for i := range out {
		out[i] = map[string]any{"id": i, "name": "item-" + strings.Repeat("x", i%17), "tags": []string{"a", "b", "c"}, "active": i%2 == 0}
	}
	return out
}

// BenchmarkGzipDisabledWriteJSON is the default path: it must match the numbers measured before the feature.
func BenchmarkGzipDisabledWriteJSON(b *testing.B) {
	body := benchBody(10)
	req, _ := http.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bw := &benchWriter{h: make(http.Header, 8)}
		replify.New().OK().WithRequest(req).WithBody(body).WriteJSON(bw)
	}
}

func BenchmarkGzipWriteJSON(b *testing.B) {
	req, _ := http.NewRequest("GET", "/x", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	for _, size := range []struct {
		name  string
		items int
	}{{"small", 10}, {"large", 5000}} {
		body := benchBody(size.items)
		for _, lvl := range []int{gzip.BestSpeed, gzip.DefaultCompression, gzip.BestCompression} {
			b.Run(fmt.Sprintf("%s/level=%d", size.name, lvl), func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					bw := &benchWriter{h: make(http.Header, 8)}
					replify.New().OK().WithRequest(req).WithBody(body).WithGzipLevel(lvl).WriteJSON(bw)
				}
			})
		}
	}
}

// BenchmarkGzipPooledVsUnpooled compares the pooled writer with creating a gzip.Writer per response.
func BenchmarkGzipPooledVsUnpooled(b *testing.B) {
	payload := []byte(strings.Repeat(`{"id":1,"name":"item","tags":["a","b"]},`, 100))
	b.Run("pooled", func(b *testing.B) {
		req, _ := http.NewRequest("GET", "/x", nil)
		req.Header.Set("Accept-Encoding", "gzip")
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			bw := &benchWriter{h: make(http.Header, 8)}
			replify.New().OK().WithRequest(req).WithBody(payload).Filename("x.json").WithGzip().WriteBinary(bw)
		}
	})
	b.Run("unpooled", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			zw, _ := gzip.NewWriterLevel(io.Discard, gzip.DefaultCompression)
			zw.Write(payload)
			zw.Close()
		}
	})
}
