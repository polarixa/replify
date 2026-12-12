// Package main combines gzip with the other builders: Wrap(...) options, Clone, and pooled wrappers
// (Acquire + AutoRelease) under 200 concurrent requests at different levels. Run it with -race.
//
// Run:      go run -race ./examples/65_gzip_options_pooling
// Expected: the Wrap and Clone responses are gzip; "mismatches=0" for 200 concurrent pooled requests (no
// data leaks between responses, no gzip state left on a recycled wrapper).
package main

import (
	"compress/gzip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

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
	levels := []int{-2, -1, 1, 9}
	mux := http.NewServeMux()
	mux.HandleFunc("/wrap", func(rw http.ResponseWriter, r *http.Request) {
		replify.Wrap(replify.WithStatusCode(replify.OK), replify.WithRequest(r), replify.WithBody(strings.Repeat("wrap ", 200)), replify.WithGzip()).Write(rw)
	})
	mux.HandleFunc("/clone", func(rw http.ResponseWriter, r *http.Request) {
		// Clone copies the gzip setting, so a template can be prepared once and reused.
		tmpl := replify.New().OK().WithRequest(r).WithGzipLevel(gzip.BestSpeed)
		tmpl.Clone().WithBody(strings.Repeat("clone ", 200)).Write(rw)
	})
	mux.HandleFunc("/pooled", func(rw http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		// AutoRelease returns the wrapper to the pool after Write; gzip state is cleared with it.
		replify.Acquire().OK().WithRequest(r).WithBody(map[string]any{"id": id, "pad": strings.Repeat("p", id%50)}).
			WithGzipLevel(levels[id%len(levels)]).AutoRelease().Write(rw)
	})
	mux.HandleFunc("/pooled-plain", func(rw http.ResponseWriter, r *http.Request) {
		// A recycled wrapper must start with gzip off.
		w := replify.Acquire()
		w.OK().WithRequest(r).WithBody("plain").Write(rw)
		w.Release()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, path := range []string{"/wrap", "/clone"} {
		res, err := exutil.Fetch(http.MethodGet, srv.URL+path, exutil.AE("gzip"))
		if err != nil {
			return err
		}
		slogger.Info(path, slogger.Bool("compressed", res.Compressed), slogger.Int("wire_bytes", len(res.Raw)))
	}

	var wg sync.WaitGroup
	var mismatches, failures atomic.Int64
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			res, err := exutil.Fetch(http.MethodGet, fmt.Sprintf("%s/pooled?id=%d", srv.URL, id), exutil.AE("gzip"))
			if err != nil {
				failures.Add(1)
				return
			}
			if !res.Compressed || !strings.Contains(string(res.Body), fmt.Sprintf(`"id":%d,`, id)) {
				mismatches.Add(1)
			}
		}(i)
	}
	wg.Wait()
	slogger.Info("200 concurrent pooled requests", slogger.Int("mismatches", int(mismatches.Load())), slogger.Int("failures", int(failures.Load())))
	if mismatches.Load() != 0 || failures.Load() != 0 {
		return fmt.Errorf("pooled gzip responses were wrong")
	}

	res, err := exutil.Fetch(http.MethodGet, srv.URL+"/pooled-plain", exutil.AE("gzip"))
	if err != nil {
		return err
	}
	slogger.Info("recycled wrapper", slogger.Bool("compressed", res.Compressed), slogger.String("vary", res.Header.Get("Vary")))
	return nil
}
