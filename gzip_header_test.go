package replify

import (
	"net/http"
	"testing"
)

func TestAddVary(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		lines []string
		want  []string
	}{
		{"absent", nil, []string{"Accept-Encoding"}},
		{"present", []string{"Accept-Encoding"}, []string{"Accept-Encoding"}},
		{"different case", []string{"accept-encoding"}, []string{"accept-encoding"}},
		{"in list", []string{"Accept, Accept-Encoding"}, []string{"Accept, Accept-Encoding"}},
		{"in list with tabs", []string{"Accept,\tACCEPT-ENCODING "}, []string{"Accept,\tACCEPT-ENCODING "}},
		{"several lines", []string{"Accept", "Accept-Encoding"}, []string{"Accept", "Accept-Encoding"}},
		{"other only", []string{"Origin"}, []string{"Origin", "Accept-Encoding"}},
		{"star", []string{"*"}, []string{"*"}},
		{"prefix is not a match", []string{"Accept-Encoding-X"}, []string{"Accept-Encoding-X", "Accept-Encoding"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := http.Header{}
			for _, l := range tc.lines {
				h.Add("Vary", l)
			}
			addVary(h, "Accept-Encoding")
			addVary(h, "Accept-Encoding") // never duplicated
			got := h.Values("Vary")
			if len(got) != len(tc.want) {
				t.Fatalf("Vary = %q, want %q", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("Vary = %q, want %q", got, tc.want)
				}
			}
		})
	}
}

func TestDropEntityHeaders(t *testing.T) {
	t.Parallel()
	h := http.Header{}
	h.Set("Content-Length", "10")
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-MD5", "x")
	h.Set("ETag", `"abc"`)
	dropEntityHeaders(h)
	for _, k := range []string{"Content-Length", "Accept-Ranges", "Content-MD5"} {
		if h.Get(k) != "" {
			t.Errorf("%s not removed", k)
		}
	}
	if got := h.Get("ETag"); got != `W/"abc"` {
		t.Errorf("ETag = %q, want weak", got)
	}
	dropEntityHeaders(h)
	if got := h.Get("ETag"); got != `W/"abc"` {
		t.Errorf("weak ETag changed: %q", got)
	}
}

func TestGzipSkipType(t *testing.T) {
	t.Parallel()
	skip := []string{"image/png", "IMAGE/JPEG", "video/mp4", "audio/mpeg", "application/zip", "application/gzip",
		"application/pdf", "font/woff2", "text/event-stream", "text/event-stream; charset=utf-8", "application/x-7z-compressed"}
	for _, ct := range skip {
		if !gzipSkipType(ct) {
			t.Errorf("%q should be skipped", ct)
		}
	}
	keep := []string{"", "application/json; charset=utf-8", "text/html", "image/svg+xml", "application/octet-stream", "text/plain", "font/ttf"}
	for _, ct := range keep {
		if gzipSkipType(ct) {
			t.Errorf("%q should be compressed", ct)
		}
	}
}
