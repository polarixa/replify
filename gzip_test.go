package replify_test

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

var gzipPayload = map[string]any{"name": "replify", "items": strings.Split(strings.Repeat("alpha,beta,gamma,", 40), ",")}

func gzReq(method, ae string) *http.Request {
	r := httptest.NewRequest(method, "/items", nil)
	if ae != "" {
		r.Header.Set("Accept-Encoding", ae)
	}
	return r
}

func gunzipBody(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("invalid gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return out
}

func TestGzip_DisabledIsByteIdentical(t *testing.T) {
	t.Parallel()
	// Everything a default response sends: nothing may be added by the gzip feature.
	wantKeys := []string{"Content-Type", "X-Api-Version", "X-Locale", "X-Request-Id", "X-Request-Time"}
	for _, ae := range []string{"", "gzip", "gzip, br", "*"} {
		w := replify.New().OK().WithRequest(gzReq("GET", ae)).WithBody(gzipPayload)
		rec := httptest.NewRecorder()
		w.Write(rec)
		if !bytes.Equal(rec.Body.Bytes(), w.JSONBytes()) {
			t.Fatalf("AE %q: body is not the plain JSON", ae)
		}
		var keys []string
		for k := range rec.Header() {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if strings.Join(keys, ",") != strings.Join(wantKeys, ",") {
			t.Fatalf("AE %q: headers = %v, want exactly %v", ae, keys, wantKeys)
		}
	}
	// The other writers too.
	rec := httptest.NewRecorder()
	data := []byte("raw")
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(data).Write(rec)
	if rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Vary") != "" || rec.Header().Get("Content-Length") != "3" || rec.Body.String() != "raw" {
		t.Fatalf("binary changed: %v", rec.Header())
	}
}

func TestGzip_JSON(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		ae       string
		noReq    bool
		preset   map[string]string
		wantGzip bool
		wantVary bool
	}{
		{"accepts gzip", "gzip", false, nil, true, true},
		{"no header", "", false, nil, false, true},
		{"q=0", "gzip;q=0", false, nil, false, true},
		{"br, gzip", "br, gzip", false, nil, true, true},
		{"x-gzip", "x-gzip", false, nil, true, true},
		{"wildcard", "*", false, nil, true, true},
		{"gzip refused, wildcard allowed", "gzip;q=0, *", false, nil, false, true},
		{"existing content-encoding", "gzip", false, map[string]string{"Content-Encoding": "br"}, false, true},
		{"no request attached", "gzip", true, nil, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := gzReq("GET", tc.ae)
			rec := httptest.NewRecorder()
			for k, v := range tc.preset {
				rec.Header().Set(k, v)
			}
			w := replify.New().OK().WithBody(gzipPayload).WithGzip()
			if !tc.noReq {
				w.WithRequest(req)
			}
			w.Write(rec)

			res := rec.Result()
			if got := res.Header.Get("Vary"); (got == "Accept-Encoding") != tc.wantVary {
				t.Fatalf("Vary = %q, want present=%v", got, tc.wantVary)
			}
			if !tc.wantGzip {
				if res.Header.Get("Content-Encoding") == "gzip" {
					t.Fatal("must not be gzip")
				}
				if _, err := gzip.NewReader(bytes.NewReader(rec.Body.Bytes())); err == nil {
					t.Fatal("body is gzip")
				}
				return
			}
			if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Content-Length") != "" {
				t.Fatalf("headers: %v", res.Header)
			}
			if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
				t.Fatalf("Content-Type = %q", ct)
			}
			got := gunzipBody(t, rec.Body.Bytes())
			// request id/time differ per wrapper, so compare the payload.
			if !bytes.Contains(got, []byte(`"alpha"`)) || got[0] != '{' {
				t.Fatalf("decompressed body unexpected: %.80s", got)
			}
			if rec.Body.Len() >= len(got) {
				t.Fatalf("not smaller: %d >= %d", rec.Body.Len(), len(got))
			}
		})
	}
}

func TestGzip_NoBodyStatuses(t *testing.T) {
	t.Parallel()
	t.Run("HEAD", func(t *testing.T) {
		rec := httptest.NewRecorder()
		replify.New().OK().WithRequest(gzReq("HEAD", "gzip")).WithBody(gzipPayload).WithGzip().Write(rec)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatal("HEAD must not be compressed")
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal("Vary expected")
		}
	})
	t.Run("204", func(t *testing.T) {
		rec := httptest.NewRecorder()
		replify.New().NoContent().WithRequest(gzReq("GET", "gzip")).WithGzip().Write(rec)
		if rec.Code != 204 || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("code=%d len=%d h=%v", rec.Code, rec.Body.Len(), rec.Header())
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal("Vary expected")
		}
	})
	t.Run("304", func(t *testing.T) {
		rec := httptest.NewRecorder()
		replify.New().NotModified().WithRequest(gzReq("GET", "gzip")).WithGzip().Write(rec)
		if rec.Code != 304 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("code=%d h=%v", rec.Code, rec.Header())
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal("Vary expected on 304")
		}
	})
}

func TestGzip_ErrorResponseIsReadable(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	replify.New().InternalServerError().WithMessage("boom").WithRequest(gzReq("GET", "gzip")).WithGzip().Write(rec)
	if rec.Code != 500 || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("code=%d h=%v", rec.Code, rec.Header())
	}
	if !bytes.Contains(gunzipBody(t, rec.Body.Bytes()), []byte("boom")) {
		t.Fatal("error message lost")
	}
}

func TestGzip_Binary(t *testing.T) {
	t.Parallel()
	data := bytes.Repeat([]byte("binary-data-"), 200)
	rec := httptest.NewRecorder()
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(data).Filename("a.txt").WithGzip().Write(rec)
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("headers %v", rec.Header())
	}
	if !bytes.Equal(gunzipBody(t, rec.Body.Bytes()), data) {
		t.Fatal("binary mismatch")
	}
	if rec.Header().Get("Content-Disposition") == "" {
		t.Fatal("Content-Disposition lost")
	}
	// An already compressed type is left alone.
	rec = httptest.NewRecorder()
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(data).Filename("a.png").WithGzip().Write(rec)
	if rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Content-Length") == "" || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("png must stay plain: %v", rec.Header())
	}
}

func TestGzip_File(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")
	content := bytes.Repeat([]byte("file line\n"), 500)
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).FileAttachment(path, "doc.txt").WithGzip().Write(rec)
	if rec.Header().Get("Content-Encoding") != "gzip" || rec.Header().Get("Content-Length") != "" {
		t.Fatalf("headers %v", rec.Header())
	}
	if !bytes.Equal(gunzipBody(t, rec.Body.Bytes()), content) {
		t.Fatal("file mismatch")
	}
}

func TestGzip_ServeFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "doc.txt")
	content := bytes.Repeat([]byte("served line\n"), 500)
	os.WriteFile(path, content, 0o600)

	t.Run("full", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := gzReq("GET", "gzip")
		replify.New().OK().File(path).WithGzip().ServeFile(rec, req)
		h := rec.Header()
		if h.Get("Content-Encoding") != "gzip" || h.Get("Content-Length") != "" || h.Get("Accept-Ranges") != "" {
			t.Fatalf("headers %v", h)
		}
		if !strings.HasPrefix(h.Get("ETag"), `W/"`) {
			t.Fatalf("ETag = %q, want weak", h.Get("ETag"))
		}
		if !bytes.Equal(gunzipBody(t, rec.Body.Bytes()), content) {
			t.Fatal("mismatch")
		}
	})
	t.Run("range is not compressed", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := gzReq("GET", "gzip")
		req.Header.Set("Range", "bytes=0-9")
		replify.New().OK().File(path).WithGzip().ServeFile(rec, req)
		if rec.Code != 206 || rec.Header().Get("Content-Encoding") != "" || rec.Header().Get("Content-Range") == "" {
			t.Fatalf("code=%d h=%v", rec.Code, rec.Header())
		}
		if !bytes.Equal(rec.Body.Bytes(), content[:10]) {
			t.Fatal("partial body must be plain")
		}
	})
	t.Run("unsatisfiable range", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := gzReq("GET", "gzip")
		req.Header.Set("Range", "bytes=999999-")
		replify.New().OK().File(path).WithGzip().ServeFile(rec, req)
		if rec.Code != 416 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("code=%d h=%v", rec.Code, rec.Header())
		}
	})
	t.Run("conditional 304", func(t *testing.T) {
		first := httptest.NewRecorder()
		replify.New().OK().File(path).ServeFile(first, gzReq("GET", ""))
		etag := first.Header().Get("ETag")
		rec := httptest.NewRecorder()
		req := gzReq("GET", "gzip")
		req.Header.Set("If-None-Match", etag)
		replify.New().OK().File(path).WithGzip().ServeFile(rec, req)
		if rec.Code != 304 || rec.Body.Len() != 0 || rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("code=%d len=%d h=%v", rec.Code, rec.Body.Len(), rec.Header())
		}
		if rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Fatal("Vary expected on 304")
		}
	})
	t.Run("HEAD", func(t *testing.T) {
		rec := httptest.NewRecorder()
		replify.New().OK().File(path).WithGzip().ServeFile(rec, gzReq("HEAD", "gzip"))
		if rec.Header().Get("Content-Encoding") != "" || rec.Body.Len() != 0 {
			t.Fatalf("h=%v", rec.Header())
		}
	})
}

func TestGzip_VaryNotDuplicated(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	rec.Header().Add("Vary", "Origin")
	rec.Header().Add("Vary", "accept-encoding")
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody("x").WithGzip().Write(rec)
	if got := rec.Header().Values("Vary"); len(got) != 2 {
		t.Fatalf("Vary = %q", got)
	}
}

func TestGzip_PreexistingEntityHeaders(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	rec.Header().Set("Content-Length", "5")
	rec.Header().Set("ETag", `"x"`)
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(gzipPayload).WithGzip().Write(rec)
	if rec.Header().Get("Content-Length") != "" {
		t.Fatal("Content-Length must be removed")
	}
	if rec.Header().Get("ETag") != `W/"x"` {
		t.Fatalf("ETag = %q", rec.Header().Get("ETag"))
	}
}

func TestGzip_LevelOption(t *testing.T) {
	t.Parallel()
	sizes := map[int]int{}
	for _, lvl := range []int{gzip.HuffmanOnly, gzip.DefaultCompression, gzip.NoCompression, gzip.BestSpeed, gzip.BestCompression} {
		rec := httptest.NewRecorder()
		w := replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(gzipPayload).WithGzipLevel(lvl)
		w.Write(rec)
		if w.IsError() {
			t.Fatalf("level %d rejected: %v", lvl, w.Cause())
		}
		if !bytes.Contains(gunzipBody(t, rec.Body.Bytes()), []byte("alpha")) {
			t.Fatalf("level %d body invalid", lvl)
		}
		sizes[lvl] = rec.Body.Len()
	}
	if sizes[gzip.NoCompression] <= sizes[gzip.BestCompression] {
		t.Fatalf("sizes not plausible: %v", sizes)
	}
	// Invalid levels: error recorded, gzip not enabled, no panic.
	for _, bad := range []int{-3, 10, 100} {
		w := replify.New().OK().WithGzipLevel(bad)
		if w.Cause() == nil || !strings.Contains(w.Error(), "invalid gzip") {
			t.Fatalf("level %d: want ErrGzipInvalidLevel, got %v", bad, w.Cause())
		}
		rec := httptest.NewRecorder()
		w.WithRequest(gzReq("GET", "gzip")).WithBody("x").Write(rec)
		if rec.Header().Get("Content-Encoding") != "" {
			t.Fatalf("invalid level %d must not enable gzip", bad)
		}
	}
}

func TestGzip_OptionsAndClone(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	replify.Wrap(replify.WithStatusCode(replify.OK), replify.WithGzip(), replify.WithRequest(gzReq("GET", "gzip")), replify.WithBody(gzipPayload)).Write(rec)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("WithGzip option not applied")
	}
	rec = httptest.NewRecorder()
	replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithBody(gzipPayload).WithGzipLevel(9).Clone().Write(rec)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("Clone dropped gzip")
	}
	rec = httptest.NewRecorder()
	replify.Wrap(replify.WithGzipLevel(1), replify.WithRequest(gzReq("GET", "gzip")), replify.WithBody("x")).Write(rec)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatal("WithGzipLevel option not applied")
	}
}

func TestGzip_NilSafety(t *testing.T) {
	t.Parallel()
	if replify.New().WithGzip().WithGzipLevel(5) == nil {
		t.Fatal("nil")
	}
	// A nil ResponseWriter is reported, not a panic.
	if !replify.New().OK().WithRequest(gzReq("GET", "gzip")).WithGzip().Write(nil).IsError() {
		t.Fatal("expected error on nil writer")
	}
}

func TestGzip_PooledWrapperWithAutoRelease(t *testing.T) {
	t.Parallel()
	for i := 0; i < 20; i++ {
		rec := httptest.NewRecorder()
		req := gzReq("GET", "gzip")
		res := replify.Acquire().OK().WithRequest(req).WithBody(gzipPayload).WithGzip().AutoRelease().Write(rec)
		if res.IsError() {
			t.Fatal(res.Cause())
		}
		if rec.Header().Get("Content-Encoding") != "gzip" || !bytes.Contains(gunzipBody(t, rec.Body.Bytes()), []byte("alpha")) {
			t.Fatal("pooled gzip failed")
		}
		// A recycled wrapper starts with gzip off and without a request.
		rec2 := httptest.NewRecorder()
		w2 := replify.Acquire()
		w2.OK().WithBody("plain").Write(rec2)
		w2.Release()
		if rec2.Header().Get("Content-Encoding") != "" || rec2.Header().Get("Vary") != "" {
			t.Fatal("gzip state leaked through the pool")
		}
	}
}

func TestGzip_HandlerPanicClosesWriter(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	func() {
		defer func() { _ = recover() }()
		req := gzReq("GET", "gzip")
		w := replify.New().OK().WithRequest(req).WithBody(gzipPayload).WithGzip()
		// A ResponseWriter that panics on Write: the deferred finish must still run without a second panic.
		w.Write(panicWriter{rec})
	}()
}

type panicWriter struct{ http.ResponseWriter }

func (panicWriter) Write([]byte) (int, error) { panic("write failed") }
