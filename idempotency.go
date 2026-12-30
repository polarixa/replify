package replify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/polarixa/replify/pkg/slogger"
)

// Defaults and limits of [IdempotencyMiddleware].
const (
	defaultIdempotencyLockTTL = 5 * time.Minute
	defaultIdempotencyMaxBody = 1 << 20 // 1 MiB
	maxIdempotencyKeyLength   = 255
	idempotencySaveTimeout    = 10 * time.Second
)

// IdempotencyOption configures [IdempotencyMiddleware]. A nil option is ignored.
type IdempotencyOption func(*idempotencyConfig)

// idempotencyConfig holds the settings built from the options. It is not modified
// after [IdempotencyMiddleware] returns.
type idempotencyConfig struct {
	lockTTL  time.Duration
	maxBody  int64
	required bool
	scope    func(*http.Request) string
}

// WithIdempotencyLockTTL sets how long a key stays locked while its handler runs.
// The default is 5 minutes. Set it above the longest time the handler can take: the
// lock is not renewed, so one that expires early lets a retry run the handler a
// second time, and the first response is then not stored. A ttl of zero or less is
// ignored.
func WithIdempotencyLockTTL(ttl time.Duration) IdempotencyOption {
	return func(c *idempotencyConfig) {
		if ttl > 0 {
			c.lockTTL = ttl
		}
	}
}

// WithIdempotencyRequired rejects a POST, PUT or PATCH that has no
// Idempotency-Key header, or an empty one, with 400. By default such a request
// passes through.
func WithIdempotencyRequired() IdempotencyOption {
	return func(c *idempotencyConfig) { c.required = true }
}

// WithIdempotencyScope sets the function that returns the owner of a request, so
// that equal keys sent by different owners never share a response. A nil scope is
// ignored.
//
// The default is the value of the Authorization header. Override it when callers
// are identified another way, for example by a cookie, or when their token can
// change between a request and its retry: return a stable user or tenant ID. With
// the default, all callers without that header share one scope.
//
// scope is called concurrently, once for each POST, PUT or PATCH that has a valid
// key and an acceptable body. The middleware has consumed r.Body by then, so scope
// must not depend on the body, for example through r.FormValue.
func WithIdempotencyScope(scope func(*http.Request) string) IdempotencyOption {
	return func(c *idempotencyConfig) {
		if scope != nil {
			c.scope = scope
		}
	}
}

// WithIdempotencyMaxRequestBody sets the largest request body, in bytes, accepted
// with an Idempotency-Key. The default is 1 MiB; a larger body gets 413. A value
// of zero or less is ignored. The limit does not apply to requests that pass
// through, and responses are not limited.
func WithIdempotencyMaxRequestBody(n int64) IdempotencyOption {
	return func(c *idempotencyConfig) {
		if n > 0 {
			c.maxBody = n
		}
	}
}

// IdempotencyMiddleware returns a net/http middleware that lets clients retry a
// POST, PUT or PATCH without repeating its side effects. The first request with a
// given Idempotency-Key header runs the handler and its response is stored; a
// repeat gets the stored response with the header "X-Idempotent-Replayed: true"
// and, for a replify envelope, "meta.idempotent_replay": true.
//
// A key is scoped to the owner (see [WithIdempotencyScope]), the method and the
// path. Other methods, and requests without the header, pass through unchanged.
//
// Responses of the middleware itself:
//   - 400: the key is longer than 255 characters or not printable ASCII, the
//     body cannot be read, or the key is missing and required.
//   - 409 with Retry-After: a request with the same key is still running.
//   - 413: the request body is over the limit.
//   - 422: the key was already used with a different body or query string.
//   - 503: the store failed before the handler ran; the handler is not run.
//
// Responses with status 408, 425, 429 or 500 and above are not stored, and a
// panic releases the key, so the client can retry. Place [Recovery] outside this
// middleware to turn the panic into a 500. If storing a successful response
// fails, it is still sent and the key stays locked until the lock TTL expires, so
// that a retry does not repeat the side effect at once.
//
// The response is buffered until the handler returns, so the writer given to the
// handler implements neither [http.Flusher] nor [http.Hijacker]: do not wrap
// streaming, SSE or WebSocket handlers. Set-Cookie headers are sent with the
// first response but never stored. Accept-Encoding is removed from the request
// the handler sees; compress outside this middleware instead.
//
// Usage:
//
//	store := memorystore.New(24 * time.Hour) // integrations/idempotency/memorystore
//	mux.Handle("/api/v1/payments", replify.IdempotencyMiddleware(store)(paymentHandler))
func IdempotencyMiddleware(store IdempotencyStore, opts ...IdempotencyOption) func(http.Handler) http.Handler {
	cfg := idempotencyConfig{
		lockTTL: defaultIdempotencyLockTTL,
		maxBody: defaultIdempotencyMaxBody,
		scope: func(r *http.Request) string {
			return r.Header.Get(HeaderAuthorization.String())
		},
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	m := &idempotency{store: store, cfg: cfg, log: slogger.S().Named("replify::idempotency")}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			m.serve(w, r, next)
		})
	}
}

// idempotency is the state shared by all requests of one middleware instance.
type idempotency struct {
	store IdempotencyStore
	cfg   idempotencyConfig
	log   *slogger.Logger
}

// serve handles one request. It passes through requests that idempotency does not
// apply to; otherwise it replays the stored response of the key, or locks the key,
// runs next on a buffered writer, stores the response when it is cacheable and
// sends it.
//
// The lock is released by a deferred call, so a panic in next frees the key and
// keeps propagating. The lock is deliberately left to expire when storing a
// cacheable response fails.
func (m *idempotency) serve(w http.ResponseWriter, r *http.Request, next http.Handler) {
	switch r.Method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		next.ServeHTTP(w, r)
		return
	}

	header := r.Header.Get(HeaderIdempotencyKey.String())
	if header == "" {
		if m.cfg.required {
			m.fail(w, r, http.StatusBadRequest, ReasonCodeIdempotencyKeyRequired, "the Idempotency-Key header is required")
			return
		}
		next.ServeHTTP(w, r)
		return
	}
	if !isValidIdempotencyKey(header) {
		m.fail(w, r, http.StatusBadRequest, ReasonCodeIdempotencyKeyInvalid, "the Idempotency-Key header is invalid")
		return
	}
	if m.store == nil {
		m.unavailable(w, r, errors.New("replify: idempotency store is nil"))
		return
	}

	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, m.cfg.maxBody))
		if err != nil {
			if tooLarge := new(http.MaxBytesError); errors.As(err, &tooLarge) {
				m.fail(w, r, http.StatusRequestEntityTooLarge, "", "the request body is too large")
				return
			}
			m.fail(w, r, http.StatusBadRequest, "", "the request body could not be read")
			return
		}
	}

	ctx := r.Context()
	key := hashIdempotency(m.cfg.scope(r), r.Method, r.URL.EscapedPath(), header)
	fingerprint := hashIdempotency(r.URL.RawQuery, string(body))

	record, err := m.store.Get(ctx, key)
	if err != nil {
		m.unavailable(w, r, err)
		return
	}
	if record != nil {
		m.replay(w, r, record, fingerprint)
		return
	}

	token, locked, err := m.store.Lock(ctx, key, m.cfg.lockTTL)
	if err != nil {
		m.unavailable(w, r, err)
		return
	}

	// release is cleared once the lock is released, or must be left to expire.
	release := locked
	unlock := func() {
		if !release {
			return
		}
		release = false
		ctx, cancel := detachedIdempotencyContext(r)
		defer cancel()
		if err := m.store.Unlock(ctx, key, token); err != nil {
			m.logError("idempotency lock could not be released", r, err)
		}
	}
	defer unlock() // also runs while a handler panic propagates

	// Look again: the request that held the key may have finished since the first Get.
	record, err = m.store.Get(ctx, key)
	if err != nil {
		unlock()
		m.unavailable(w, r, err)
		return
	}
	if record != nil {
		unlock()
		m.replay(w, r, record, fingerprint)
		return
	}
	if !locked {
		w.Header().Set(HeaderRetryAfter.String(), "1")
		m.fail(w, r, http.StatusConflict, ReasonCodeIdempotencyConflict, "a request with this Idempotency-Key is still being processed")
		return
	}

	req := r.Clone(ctx)
	req.Header.Del(HeaderAcceptEncoding.String())
	req.Body = io.NopCloser(bytes.NewReader(body))

	initial := w.Header().Clone()
	rec := &idempotencyWriter{header: w.Header().Clone()}
	next.ServeHTTP(rec, req)
	rec.WriteHeader(http.StatusOK) // no-op when the handler already set a status

	if isIdempotencyCacheable(rec.status) {
		release = false
		ctx, cancel := detachedIdempotencyContext(r)
		defer cancel()
		err := m.store.Save(ctx, key, token, &IdempotencyRecord{
			StatusCode:  rec.status,
			Header:      storableIdempotencyHeader(initial, rec.snapshot),
			Body:        rec.body.Bytes(),
			Fingerprint: fingerprint,
		})
		if err != nil {
			m.logError("idempotent response could not be stored; the key stays locked until it expires", r, err)
		}
	} else {
		unlock()
	}

	rec.send(w)
}

// replay writes record to w with the X-Idempotent-Replayed header, marking a
// replify envelope as a replay. When fingerprint differs from the one of record,
// the key belongs to another payload and replay writes 422 instead. Stored headers
// overwrite headers of the same name already on w. A write error is logged, unless
// it is [http.ErrBodyNotAllowed].
func (m *idempotency) replay(w http.ResponseWriter, r *http.Request, record *IdempotencyRecord, fingerprint string) {
	if record.Fingerprint != fingerprint {
		m.fail(w, r, http.StatusUnprocessableEntity, ReasonCodeIdempotencyKeyReused, "this Idempotency-Key was already used with a different request")
		return
	}
	header := w.Header()
	for k, v := range record.Header {
		header[k] = slices.Clone(v)
	}
	header.Set(HeaderXIdempotentReplayed.String(), "true")

	body := record.Body
	if patched, ok := markIdempotentReplay(body); ok {
		body = patched
		header.Del(HeaderContentLength.String())
	}
	w.WriteHeader(record.StatusCode)
	if _, err := w.Write(body); err != nil && !errors.Is(err, http.ErrBodyNotAllowed) {
		m.logError("idempotent replay could not be written", r, err)
	}
}

// fail writes an error envelope with status and message. An empty code leaves the
// reason out of the envelope.
func (m *idempotency) fail(w http.ResponseWriter, r *http.Request, status int, code ReasonCode, message string) {
	res := New().
		WithRequest(r).
		WithStatusCode(status).
		WithMessage(message)
	if code != "" {
		category, _ := ReasonCategoryOf(code)
		res.WithReasonCode(code).WithReasonCategory(category)
	}
	res.WriteJSON(w)
}

// unavailable logs err and answers 503 with a generic message, so that store
// details do not reach the client.
func (m *idempotency) unavailable(w http.ResponseWriter, r *http.Request, err error) {
	m.logError("idempotency store failed", r, err)
	m.fail(w, r, http.StatusServiceUnavailable, "", "idempotency could not be checked, please retry")
}

// logError logs err with the request ID header, method and path of r. The query,
// the Idempotency-Key and the body are not logged.
func (m *idempotency) logError(message string, r *http.Request, err error) {
	m.log.Error(message,
		slogger.String("request_id", r.Header.Get(HeaderXRequestID.String())),
		slogger.String("method", r.Method),
		slogger.String("path", r.URL.Path),
		slogger.String("error", err.Error()),
	)
}

// detachedIdempotencyContext returns a context that keeps the values of the
// request context but not its cancellation, so that a client disconnect does not
// lose the record or the unlock. It expires after idempotencySaveTimeout. The
// caller must call cancel.
func detachedIdempotencyContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.Context()), idempotencySaveTimeout)
}

// isValidIdempotencyKey reports whether key is at most 255 bytes long and holds
// only printable ASCII, including spaces. It accepts the empty string, which the
// caller handles as a missing key.
func isValidIdempotencyKey(key string) bool {
	if len(key) > maxIdempotencyKeyLength {
		return false
	}
	for i := range len(key) {
		if key[i] < 0x20 || key[i] > 0x7e {
			return false
		}
	}
	return true
}

// hashIdempotency returns the hexadecimal SHA-256 of parts. Each part is prefixed
// by its length, so that different splits of the same text do not collide.
func hashIdempotency(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		io.WriteString(h, strconv.Itoa(len(p))+":")
		io.WriteString(h, p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// isIdempotencyCacheable reports whether a response with status is stored: any
// status below 500 except 408, 425 and 429, which invite a retry.
func isIdempotencyCacheable(status int) bool {
	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return status < http.StatusInternalServerError
}

// storableIdempotencyHeader returns a copy of the headers of final that are absent
// from initial or differ from it. It drops Set-Cookie, Date, the hop-by-hop headers
// and any header named by Connection. A header that the handler removed is not
// recorded.
func storableIdempotencyHeader(initial, final http.Header) http.Header {
	stored := make(http.Header)
	for k, v := range final {
		if !slices.Equal(initial[k], v) {
			stored[k] = slices.Clone(v)
		}
	}
	for _, v := range final.Values("Connection") {
		for name := range strings.SplitSeq(v, ",") {
			stored.Del(strings.TrimSpace(name))
		}
	}
	for _, k := range []string{
		"Set-Cookie", "Date", "Connection", "Keep-Alive", "Proxy-Authenticate",
		"Proxy-Authorization", "Te", "Trailer", "Transfer-Encoding", "Upgrade",
	} {
		stored.Del(k)
	}
	return stored
}

// markIdempotentReplay returns body with meta.idempotent_replay set to true, adding
// meta when it is missing or null. A body counts as a replify envelope when it is a
// JSON object with a status_code, header or meta field.
//
// It reports false, and the caller keeps the original bytes, for any other body and
// when meta is not an object. Only the top level and meta are decoded, so numbers
// in data keep their exact text, but the object is rewritten compactly with its
// keys sorted.
func markIdempotentReplay(body []byte) ([]byte, bool) {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(body, &envelope) != nil {
		return nil, false
	}
	_, hasStatus := envelope["status_code"]
	_, hasHeader := envelope["header"]
	raw, hasMeta := envelope["meta"]
	if !hasStatus && !hasHeader && !hasMeta {
		return nil, false
	}
	meta := make(map[string]json.RawMessage)
	if hasMeta && json.Unmarshal(raw, &meta) != nil {
		return nil, false
	}
	if meta == nil { // "meta": null
		meta = make(map[string]json.RawMessage)
	}
	meta["idempotent_replay"] = json.RawMessage("true")

	encoded, err := marshalIdempotencyJSON(meta)
	if err != nil {
		return nil, false
	}
	envelope["meta"] = encoded
	out, err := marshalIdempotencyJSON(envelope)
	if err != nil {
		return nil, false
	}
	return out, true
}

// marshalIdempotencyJSON is [json.Marshal] without the HTML escaping of <, >
// and &.
func marshalIdempotencyJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// idempotencyWriter is an [http.ResponseWriter] that buffers a handler's response
// so that it can be stored before it is sent. Like the writer of net/http, it is
// not safe for concurrent use.
type idempotencyWriter struct {
	header   http.Header
	snapshot http.Header // header as it was when the status was set
	status   int
	body     bytes.Buffer
}

// Header implements [http.ResponseWriter]. Changes made after the status is set
// are not sent.
func (w *idempotencyWriter) Header() http.Header { return w.header }

// WriteHeader implements [http.ResponseWriter]. It records the first final status
// and the headers at that moment; later calls and informational statuses are
// ignored. It panics when status is outside 100 to 999.
func (w *idempotencyWriter) WriteHeader(status int) {
	if status < 100 || status > 999 {
		panic("replify: invalid WriteHeader code " + strconv.Itoa(status))
	}
	if w.status != 0 || status < http.StatusOK {
		return
	}
	w.status = status
	w.snapshot = w.header.Clone()
}

// Write implements [http.ResponseWriter] by buffering b, setting status 200 first
// when none is set. The buffer is not limited and the error is always nil.
func (w *idempotencyWriter) Write(b []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	return w.body.Write(b)
}

// send replaces the headers of dst with the recorded ones and writes the status and
// body. The status must be set. A write error is ignored, because the response can
// no longer be changed.
func (w *idempotencyWriter) send(dst http.ResponseWriter) {
	header := dst.Header()
	clear(header)
	maps.Copy(header, w.snapshot)
	dst.WriteHeader(w.status)
	if w.body.Len() > 0 {
		_, _ = dst.Write(w.body.Bytes())
	}
}
