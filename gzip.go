package replify

import (
	"compress/gzip"
	"errors"
	"fmt"
	"net/http"
)

// ErrGzipInvalidLevel is recorded on the [wrapper] (see [wrapper.WithGzipLevel]) when the requested gzip
// compression level is not one of [gzip.HuffmanOnly] (-2), [gzip.DefaultCompression] (-1) or 0 to 9
// ([gzip.NoCompression] to [gzip.BestCompression]). The previous setting is kept.
var ErrGzipInvalidLevel = errors.New("replify: invalid gzip compression level")

// gzipModeOffset maps a gzip level to the stored gzipMode: mode = level + offset, so that the zero value
// means "gzip not enabled" and the default path costs one integer comparison.
const gzipModeOffset = 3

// gzipModeDefault is the gzipMode of [gzip.DefaultCompression].
const gzipModeDefault = int8(gzip.DefaultCompression + gzipModeOffset)

// WithGzip opts in to gzip compression of the response body. Without it nothing changes: responses are never
// compressed by default.
//
// Compression needs to know what the client accepts, so the request must be attached with
// [wrapper.WithRequest] (or passed to [wrapper.ServeFile]). Without a request nothing is compressed, because
// compressing for a client that did not ask for it would break it. The response is compressed by Write,
// WriteJSON, WriteBinary, WriteFile, ServeFile and the WriteJSONSignature methods when all of these hold:
//   - the request's Accept-Encoding accepts gzip with a positive q value ("gzip;q=0" refuses it, "x-gzip" is
//     an alias, and "*" accepts it unless gzip is listed explicitly);
//   - the request is not HEAD, the status is not 1xx, 204, 206 or 304, and the body is not empty;
//   - Content-Encoding and Content-Range are not already set;
//   - the Content-Type is not already compressed (images except SVG, audio, video, archives, PDF, WOFF
//     fonts) and is not text/event-stream.
//
// When it compresses, the response carries "Content-Encoding: gzip" and no Content-Length, "Accept-Ranges"
// and digest headers are removed, and a strong ETag becomes weak ("W/"). "Vary: Accept-Encoding" is added
// (once) whenever gzip is enabled and the request is known, also when the response is not compressed.
//
// Limitations: SSE and [StreamingWrapper] write outside these methods and are never compressed. [wrapper.ServeFile]
// does not compress partial (206) responses. [wrapper.WriteFile] loses any sendfile-style optimization of the
// server, because the bytes pass through the compressor.
//
// Security: compressing a response that mixes secrets with attacker-influenced content over TLS can enable
// BREACH-style attacks. That is why compression is opt-in; do not enable it for such responses.
//
// The default level is [gzip.DefaultCompression]; see [wrapper.WithGzipLevel] to change it.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
//
// Example:
//
//	replify.New().OK().WithRequest(r).WithBody(payload).WithGzip().Write(rw)
func (w *wrapper) WithGzip() *wrapper {
	if !w.Available() {
		return w
	}
	if w.gzipMode == 0 {
		w.gzipMode = gzipModeDefault
	}
	return w
}

// WithGzipLevel enables gzip compression (like [wrapper.WithGzip]) with the given level: [gzip.HuffmanOnly],
// [gzip.DefaultCompression], [gzip.NoCompression], [gzip.BestSpeed], [gzip.BestCompression] or any level from 0 to 9.
//
// [gzip.BestSpeed] uses noticeably less CPU than the default for a somewhat larger body; [gzip.BestCompression]
// costs more CPU for a small gain. An invalid level records [ErrGzipInvalidLevel] on the wrapper (see
// [wrapper.Cause]) and leaves the previous setting unchanged; it never panics.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithGzipLevel(level int) *wrapper {
	if !w.Available() {
		return w
	}
	if !validGzipLevel(level) {
		return w.WithErrorAck(fmt.Errorf("%w: %d", ErrGzipInvalidLevel, level))
	}
	w.gzipMode = int8(level + gzipModeOffset)
	return w
}

// gzipWrap returns w wrapped in a gzip writer when gzip is enabled and the client accepts it; otherwise it
// returns w and a nil writer. The caller must defer r.gzipFinish(gz) when gz is not nil.
//
// With gzip disabled (the default) this is one comparison. req is used when not nil, else the request stored
// by WithRequest. An already wrapped w is never wrapped twice (Write calls WriteJSON, and so on).
func (r *wrapper) gzipWrap(w http.ResponseWriter, req *http.Request) (http.ResponseWriter, *gzipResponseWriter) {
	if r.gzipMode == 0 {
		return w, nil
	}
	return r.gzipWrapEnabled(w, req)
}

// gzipWrapEnabled returns w wrapped in a gzip writer when the client accepts it; otherwise it returns w and a nil writer.
// The caller must defer r.gzipFinish(gz) when gz is not nil.
//
// With gzip disabled (the default) this is one comparison. req is used when not nil, else the request stored
// by WithRequest. An already wrapped w is never wrapped twice (Write calls WriteJSON, and so on).
func (r *wrapper) gzipWrapEnabled(w http.ResponseWriter, req *http.Request) (http.ResponseWriter, *gzipResponseWriter) {
	if _, ok := w.(*gzipResponseWriter); ok {
		return w, nil
	}
	if req == nil {
		req = r.request
	}
	if req == nil {
		return w, nil // never compress without knowing that the client accepts it
	}
	addVary(w.Header(), HeaderAcceptEncoding.String())
	if !acceptsGzip(req.Header) {
		return w, nil
	}
	g := newGzipResponseWriter(w, int(r.gzipMode)-gzipModeOffset, req.Method == http.MethodHead)
	return g, g
}

// gzipFinish completes the compressed response (gzip trailer, or a bare status for a response without a body)
// and records a failure on the wrapper. It is deferred, so it also runs when the handler panics.
func (r *wrapper) gzipFinish(g *gzipResponseWriter) {
	if err := g.Close(); err != nil {
		r.WithErrorAck(err)
	}
}
