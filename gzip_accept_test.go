package replify

import (
	"net/http"
	"strings"
	"testing"
)

func TestAcceptsGzip(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		lines []string
		want  bool
	}{
		{"missing", nil, false},
		{"empty", []string{""}, false},
		{"gzip", []string{"gzip"}, true},
		{"upper case", []string{"GZIP"}, true},
		{"mixed case with q", []string{"GzIp;Q=0.5"}, true},
		{"x-gzip alias", []string{"x-gzip"}, true},
		{"x-gzip q=0", []string{"x-gzip;q=0"}, false},
		{"list", []string{"br, gzip"}, true},
		{"list no gzip", []string{"br, deflate"}, false},
		{"q=0", []string{"gzip;q=0"}, false},
		{"q=0.0", []string{"gzip;q=0.0"}, false},
		{"q=0.000", []string{"gzip;q=0.000"}, false},
		{"q=0.001", []string{"gzip;q=0.001"}, true},
		{"q=1.000", []string{"gzip;q=1.000"}, true},
		{"q=1.5 invalid", []string{"gzip;q=1.5"}, false},
		{"q=abc invalid", []string{"gzip;q=abc"}, false},
		{"q empty invalid", []string{"gzip;q="}, false},
		{"q four decimals invalid", []string{"gzip;q=0.5000"}, false},
		{"q trailing dot invalid", []string{"gzip;q=1."}, false},
		{"wildcard", []string{"*"}, true},
		{"wildcard q=0", []string{"*;q=0"}, false},
		{"wildcard with explicit gzip q=0", []string{"*, gzip;q=0"}, false},
		{"explicit gzip wins over wildcard q=0", []string{"gzip, *;q=0"}, true},
		{"identity only", []string{"identity"}, false},
		{"identity and wildcard", []string{"identity, *"}, true},
		{"spaces and tabs", []string{" \t br ,\tgzip \t; \tq=0.8 "}, true},
		{"space around equals", []string{"gzip;q = 0"}, false},
		{"other params", []string{"gzip;level=1;q=0"}, false},
		{"several lines", []string{"br", "deflate", "gzip"}, true},
		{"several lines, last denies", []string{"gzip;q=0", "br"}, false},
		{"trailing comma", []string{"gzip,"}, true},
		{"only commas", []string{",,,"}, false},
		{"gzipx is not gzip", []string{"gzipx"}, false},
		{"very long", []string{strings.Repeat("br, ", 20000) + "gzip"}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := http.Header{}
			for _, l := range tc.lines {
				h.Add("Accept-Encoding", l)
			}
			if got := acceptsGzip(h); got != tc.want {
				t.Fatalf("acceptsGzip(%q) = %v, want %v", tc.lines, got, tc.want)
			}
		})
	}
}

func TestAcceptsGzipNoAlloc(t *testing.T) {
	h := http.Header{"Accept-Encoding": {"br;q=1.0, gzip;q=0.8, deflate"}}
	if n := testing.AllocsPerRun(100, func() { _ = acceptsGzip(h) }); n != 0 {
		t.Fatalf("acceptsGzip allocated %v times, want 0", n)
	}
}

func FuzzAcceptsGzip(f *testing.F) {
	for _, s := range []string{"", "gzip", "gzip;q=0", "*;q=0.5, br", "\t,;=q", "gzip;q=", ";;;", "x-gzip;Q=1.000"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		h := http.Header{"Accept-Encoding": {a, b}}
		_ = acceptsGzip(h)
	})
}
