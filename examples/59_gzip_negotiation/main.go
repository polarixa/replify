// Package main shows how WithGzip reads the Accept-Encoding header (RFC 9110): lists, any case, x-gzip,
// wildcards, q values, malformed values and several header lines.
//
// Run:      go run ./examples/59_gzip_negotiation
// Expected: one log line per header value with gzip=true or gzip=false. "gzip;q=0", a malformed q, a
// missing header, "identity" and "br, deflate" are plain; an explicit gzip entry wins over "*".
package main

import (
	"net/http"
	"net/http/httptest"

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
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(map[string]string{"hello": "world"}).WithGzip().Write(rw)
	}))
	defer srv.Close()

	values := []string{
		"", "gzip", "GZIP", "x-gzip", "br, gzip", " \t br ,\tgzip \t; \tq=0.8 ",
		"gzip;q=0", "gzip;q=0.0", "gzip;q=0.001", "gzip;q=abc", "gzip;q=1.5",
		"*", "*;q=0", "gzip;q=0, *", "gzip, *;q=0", "identity", "br, deflate",
	}
	for _, v := range values {
		res, err := exutil.Fetch(http.MethodGet, srv.URL, exutil.AE(v))
		if err != nil {
			return err
		}
		slogger.Info("negotiated", slogger.String("accept_encoding", v), slogger.Bool("gzip", res.Compressed),
			slogger.String("vary", res.Header.Get("Vary")))
	}

	// Several Accept-Encoding header lines are read as one combined list.
	h := http.Header{}
	h.Add("Accept-Encoding", "br")
	h.Add("Accept-Encoding", "gzip")
	res, err := exutil.Fetch(http.MethodGet, srv.URL, h)
	if err != nil {
		return err
	}
	slogger.Info("negotiated", slogger.String("accept_encoding", "br + gzip (two header lines)"), slogger.Bool("gzip", res.Compressed))
	return nil
}
