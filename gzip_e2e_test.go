package replify_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

func TestGzip_EndToEnd(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		replify.New().OK().WithRequest(r).WithBody(gzipPayload).WithGzip().Write(rw)
	}))
	defer srv.Close()

	t.Run("manual decode", func(t *testing.T) {
		c := &http.Client{Transport: &http.Transport{DisableCompression: true}}
		req, _ := http.NewRequest("GET", srv.URL, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		res, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.Header.Get("Content-Encoding") != "gzip" || res.Header.Get("Vary") != "Accept-Encoding" {
			t.Fatalf("headers %v", res.Header)
		}
		// replify never sets Content-Length; net/http may add the true (compressed) length itself for a small
		// buffered body, which is correct. It must never describe the plain body.
		if res.ContentLength != -1 && res.ContentLength != int64(len(raw)) {
			t.Fatalf("Content-Length %d does not match the %d compressed bytes", res.ContentLength, len(raw))
		}
		if !bytes.Contains(gunzipBody(t, raw), []byte(`"alpha"`)) {
			t.Fatal("decoded body wrong")
		}
	})
	t.Run("transparent decode", func(t *testing.T) {
		res, err := http.Get(srv.URL) // net/http asks for gzip and decodes it
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if !res.Uncompressed || !strings.Contains(string(raw), `"alpha"`) {
			t.Fatalf("uncompressed=%v body=%.60s", res.Uncompressed, raw)
		}
	})
	t.Run("client without gzip", func(t *testing.T) {
		c := &http.Client{Transport: &http.Transport{DisableCompression: true}}
		res, err := c.Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.Header.Get("Content-Encoding") != "" || !strings.Contains(string(raw), `"alpha"`) {
			t.Fatalf("expected plain body, headers %v", res.Header)
		}
	})
}
