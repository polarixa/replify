package replify_test

import (
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/polarixa/replify"
)

// Compression is opt-in: attach the request, call WithGzip, and the response is compressed when the client
// accepts gzip.
func ExampleWithGzip() {
	r := httptest.NewRequest(http.MethodGet, "/users", nil)
	r.Header.Set("Accept-Encoding", "br, gzip")

	rw := httptest.NewRecorder()
	replify.New().OK().
		WithRequest(r).
		WithBody(strings.Repeat("hello ", 100)).
		WithGzip().
		Write(rw)

	zr, _ := gzip.NewReader(rw.Body)
	plain, _ := io.ReadAll(zr)
	fmt.Println(rw.Header().Get("Content-Encoding"))
	fmt.Println(rw.Header().Get("Vary"))
	fmt.Println(rw.Header().Get("Content-Length") == "")
	fmt.Println(strings.Contains(string(plain), "hello hello"))
	// Output:
	// gzip
	// Accept-Encoding
	// true
	// true
}

// A client that does not accept gzip gets the plain response, still marked with Vary.
func ExampleWithGzipLevel() {
	r := httptest.NewRequest(http.MethodGet, "/users", nil)
	r.Header.Set("Accept-Encoding", "gzip;q=0")

	rw := httptest.NewRecorder()
	replify.New().OK().
		WithRequest(r).
		WithBody("plain").
		WithGzipLevel(gzip.BestSpeed).
		Write(rw)

	fmt.Printf("%q %q\n", rw.Header().Get("Content-Encoding"), rw.Header().Get("Vary"))
	// Output:
	// "" "Accept-Encoding"
}
