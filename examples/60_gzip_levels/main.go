// Package main demonstrates WithGzipLevel: every valid level, and an invalid one, which records
// ErrGzipInvalidLevel on the wrapper and leaves gzip off.
//
// Run:      go run ./examples/60_gzip_levels
// Expected: the wire size for each level (-2 Huffman only is larger, 0 only stores the data and is bigger than the plain body, 9 is the smallest) and, for
// levels -3 and 10, an ErrGzipInvalidLevel cause with a plain (uncompressed) response.
package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func run() error {
	body := make([]map[string]any, 300)
	for i := range body {
		body[i] = map[string]any{"id": i, "name": fmt.Sprintf("item-%04d", i*7919%10007), "tags": []string{"a", "b"}}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		level, _ := strconv.Atoi(r.URL.Query().Get("level"))
		w := replify.New().OK().WithRequest(r).WithBody(body).WithGzipLevel(level)
		if errors.Is(w.Cause(), replify.ErrGzipInvalidLevel) {
			// The level is rejected, the previous setting (gzip off here) is kept, and nothing panics.
			slogger.Warn("gzip level rejected", slogger.Int("level", level), slogger.String("cause", w.Cause().Error()))
		}
		w.Write(rw)
	}))
	defer srv.Close()

	for _, level := range []int{-2, -1, 0, 1, 5, 9, -3, 10} {
		res, err := exutil.Fetch(http.MethodGet, fmt.Sprintf("%s/?level=%d", srv.URL, level), exutil.AE("gzip"))
		if err != nil {
			return err
		}
		slogger.Info("level", slogger.Int("level", level), slogger.Bool("gzip", res.Compressed), slogger.Int("wire_bytes", len(res.Raw)))
	}
	return nil
}
