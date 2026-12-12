// Package main shows how gzip treats headers that already exist on the ResponseWriter: Vary is added once
// (never duplicated, "*" is respected), a preset Content-Length, Accept-Ranges and Content-MD5 are removed,
// and a strong ETag becomes weak.
//
// Run:      go run ./examples/64_gzip_headers
// Expected: for every Vary preset, Accept-Encoding appears exactly once (or "*" stays alone); the entity
// headers line shows accept_ranges="" content_md5="" and etag=W/"v1". The 9999 Content-Length is gone;
// the value logged is the true compressed length that net/http adds itself for a small buffered body.
package main

import (
	"net/http"
	"net/http/httptest"
	"strings"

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
	mux := http.NewServeMux()
	mux.HandleFunc("/vary", func(rw http.ResponseWriter, r *http.Request) {
		// Simulate headers set earlier in the handler chain: one Vary line per "v" query value.
		for _, v := range r.URL.Query()["v"] {
			rw.Header().Add("Vary", v)
		}
		replify.New().OK().WithRequest(r).WithBody(map[string]string{"k": "v"}).WithGzip().Write(rw)
	})
	mux.HandleFunc("/entity", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Length", "9999") // would be wrong for the compressed body
		rw.Header().Set("Accept-Ranges", "bytes") // ranges of the plain body do not apply
		rw.Header().Set("Content-MD5", "Q2hlY2sgSW50ZWdyaXR5IQ==")
		rw.Header().Set("ETag", `"v1"`)
		replify.New().OK().WithRequest(r).WithBody(strings.Repeat("entity ", 200)).WithGzip().Write(rw)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	for _, presets := range [][]string{
		nil, {"Origin"}, {"Accept-Encoding"}, {"accept-encoding"}, {"Accept, Accept-Encoding"},
		{"Accept", "Accept-Encoding"}, {"*"}, {"Accept-Encoding-X"},
	} {
		url := srv.URL + "/vary?"
		for _, v := range presets {
			url += "v=" + strings.ReplaceAll(v, " ", "%20") + "&"
		}
		res, err := exutil.Fetch(http.MethodGet, url, exutil.AE("gzip"))
		if err != nil {
			return err
		}
		slogger.Info("vary", slogger.String("preset", strings.Join(presets, " | ")),
			slogger.String("result", strings.Join(res.Header.Values("Vary"), " | ")))
	}

	res, err := exutil.Fetch(http.MethodGet, srv.URL+"/entity", exutil.AE("gzip"))
	if err != nil {
		return err
	}
	slogger.Info("entity headers", slogger.Bool("compressed", res.Compressed),
		slogger.String("content_length", res.Header.Get("Content-Length")), // the server may add the true one
		slogger.String("accept_ranges", res.Header.Get("Accept-Ranges")),
		slogger.String("content_md5", res.Header.Get("Content-MD5")),
		slogger.String("etag", res.Header.Get("ETag")))
	return nil
}
