package replify

import (
	"compress/gzip"
	"errors"
	"io"
	"net/http"
)

// gzipResponseWriter wraps an [http.ResponseWriter] and gzip-compresses the body when that is safe.
//
// The decision is lazy. WriteHeader only records the status; the headers and the status line are sent on the
// first non-empty Write (or on Flush or Close), when the real status, the headers and the first bytes are known.
// A response that never writes a body therefore carries no Content-Encoding and no gzip stream bytes.
//
// It compresses unless: the request is HEAD; the status is 1xx, 204, 206 or 304; Content-Encoding or
// Content-Range is already set; or the Content-Type is already compressed (see gzipSkipType). When it
// compresses it removes Content-Length and the other entity headers that describe the plain body.
//
// Memory is bounded: bytes stream through the gzip writer's fixed internal buffers.
//
// It is not safe for concurrent use, like the [http.ResponseWriter] it wraps.
type gzipResponseWriter struct {
	http.ResponseWriter
	level int
	head  bool // request method is HEAD

	status      int  // status recorded by WriteHeader (0: none yet)
	wroteHeader bool // WriteHeader was called
	started     bool // the real WriteHeader has been sent downstream
	closed      bool
	zw          *gzip.Writer // non-nil only while compressing
	err         error        // first compression error
}

// errGzipClosed is returned by Write after the writer has been closed.
var errGzipClosed = errors.New("replify: write to a closed gzip response writer")

// newGzipResponseWriter wraps w. Level must be a valid gzip level.
func newGzipResponseWriter(w http.ResponseWriter, level int, head bool) *gzipResponseWriter {
	return &gzipResponseWriter{
		ResponseWriter: w,
		level:          level, head: head,
	}
}

// WriteHeader records the status; it is sent with the first body bytes. A repeated call is ignored.
// Informational 1xx responses (except 101) are forwarded at once and do not count as the final header.
func (g *gzipResponseWriter) WriteHeader(code int) {
	if code >= 100 && code <= 199 && code != http.StatusSwitchingProtocols {
		g.ResponseWriter.WriteHeader(code)
		return
	}
	if g.wroteHeader || g.started {
		return
	}
	g.wroteHeader, g.status = true, code
}

// Write sends p, compressed when the response qualifies. An empty p writes nothing.
// It returns the number of bytes written and the first error encountered while compressing, if any.
func (g *gzipResponseWriter) Write(p []byte) (int, error) {
	if g.closed {
		return 0, errGzipClosed
	}
	if len(p) == 0 {
		return 0, nil
	}
	if !g.started {
		g.start(p, true)
	}
	if g.zw == nil {
		return g.ResponseWriter.Write(p)
	}
	n, err := g.zw.Write(p)
	if err != nil && g.err == nil {
		g.err = err
	}
	return n, err
}

// start decides, then sends the real status line and headers. first is the first body bytes (may be nil).
// allowGzip is false when there is no body to compress.
func (g *gzipResponseWriter) start(first []byte, allowGzip bool) {
	g.started = true
	if !g.wroteHeader {
		g.status = http.StatusOK
	}
	h := g.Header()
	ctKey := HeaderContentType.String()
	if _, ok := h[ctKey]; !ok && len(first) > 0 {
		// net/http would sniff the compressed bytes and report a wrong type: sniff the plain ones.
		h.Set(ctKey, http.DetectContentType(first))
	}
	// Without a known Content-Type (nothing to sniff yet), stay plain: net/http would sniff the gzip bytes.
	if _, ok := h[ctKey]; allowGzip && ok && g.shouldCompress(h) {
		dropEntityHeaders(h)
		h.Set(HeaderContentEncoding.String(), "gzip")
		g.ResponseWriter.WriteHeader(g.status)
		g.zw = acquireGzip(g.level, g.ResponseWriter)
		return
	}
	g.ResponseWriter.WriteHeader(g.status)
}

// shouldCompress reports whether the response qualifies for gzip compression. It does not check the request.
// It is called after the Content-Type is known, and before the real WriteHeader is sent.
func (g *gzipResponseWriter) shouldCompress(h http.Header) bool {
	switch {
	case g.head, g.status == http.StatusNoContent, g.status == http.StatusNotModified,
		g.status == http.StatusPartialContent, g.status < 200:
		return false
	}
	if ce := h.Get(HeaderContentEncoding.String()); ce != "" && ce != "identity" {
		return false
	}
	if h.Get(HeaderContentRange.String()) != "" {
		return false
	}
	return !gzipSkipType(h.Get(HeaderContentType.String()))
}

// Flush makes everything written so far visible to the client: it sync-flushes the gzip stream, then flushes
// the underlying writer. Without a status or body yet it does nothing.
func (g *gzipResponseWriter) Flush() {
	if g.closed {
		return
	}
	if !g.started {
		if !g.wroteHeader {
			return
		}
		g.start(nil, true)
	}
	if g.zw != nil {
		if err := g.zw.Flush(); err != nil && g.err == nil {
			g.err = err
		}
	}
	http.NewResponseController(g.ResponseWriter).Flush() //nolint:errcheck // unsupported flushing is not an error here
}

// Unwrap returns the underlying writer for [http.ResponseController].
func (g *gzipResponseWriter) Unwrap() http.ResponseWriter {
	return g.ResponseWriter
}

// Close finishes the response: it sends a recorded status that has no body, and writes the gzip trailer. It is
// idempotent and returns the first compression error. The gzip writer is recycled only after a clean Close.
func (g *gzipResponseWriter) Close() error {
	if g.closed {
		return g.err
	}
	g.closed = true
	if !g.started {
		if g.wroteHeader {
			g.start(nil, false) // status only: no body, so no Content-Encoding and no gzip bytes
		}
		return g.err
	}
	if g.zw != nil {
		if err := g.zw.Close(); err != nil && g.err == nil {
			g.err = err
		}
		if g.err == nil {
			releaseGzip(g.level, g.zw)
		}
		g.zw = nil
	}
	return g.err
}

var _ io.Closer = (*gzipResponseWriter)(nil)
