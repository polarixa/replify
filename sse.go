package replify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/polarixa/replify/pkg/conv"
	"github.com/polarixa/replify/pkg/encoding"
	"github.com/polarixa/replify/pkg/strchain"
	"github.com/polarixa/replify/pkg/translit"
)

// ErrSSEInvalidField is returned (wrapped) when an [SSEEvent] cannot be encoded safely: an
// event name or id containing a line break, an id containing NUL, or an event with no fields.
var ErrSSEInvalidField = errors.New("replify: invalid SSE event field")

// ErrSSEFlushUnsupported is returned by [SSEWriter.Open] when the [http.ResponseWriter] (and
// anything it wraps through Unwrap) cannot flush. Nothing has been written to the response when
// it is returned, so the handler can still answer with a normal response.
var ErrSSEFlushUnsupported = errors.New("replify: http.ResponseWriter does not support flushing, SSE needs it")

// ErrSSENotStreamable is returned (wrapped, with the status code) by [SSEWriter.Open] when the
// wrapper does not describe a successful response. In that case the normal replify JSON
// response has been written instead and no stream was started.
var ErrSSENotStreamable = errors.New("replify: wrapper status is not streamable, JSON response written instead")

// ErrSSENotOpen is returned by [SSEWriter.Send] before [SSEWriter.Open] succeeded.
var ErrSSENotOpen = errors.New("replify: SSE stream is not open")

// SSEEnvelope selects how the replify envelope (status, message, header, meta, debug, ...) is
// carried in an SSE stream.
type SSEEnvelope int

const (
	// SSEEnvelopeInitial (the default) sends the envelope once, as the first event of the
	// stream (event name [SSEEnvelopeEvent], the "data" field left out), and then raw payloads.
	// It keeps per-token overhead at zero while still delivering header, meta and debug.
	SSEEnvelopeInitial SSEEnvelope = iota

	// SSEEnvelopeNone sends raw payloads only; the envelope is not part of the stream (the
	// metadata headers are still sent as HTTP headers).
	SSEEnvelopeNone

	// SSEEnvelopeEach wraps every event's payload in the full envelope, with the payload as the
	// envelope's "data". It costs one envelope serialization per event; prefer
	// [SSEEnvelopeInitial] for token streaming. Events without data (comments, pings) are not wrapped.
	SSEEnvelopeEach
)

// SSEEnvelopeEvent is the event name of the initial envelope event of [SSEEnvelopeInitial].
const SSEEnvelopeEvent = "replify"

// SSEEvent is a single Server-Sent Events message, as defined by the WHATWG HTML Living
// Standard ("Server-sent events"). It supports the standard fields id, event, data, retry and
// comment, and is built with chainable setters:
//
//	ev := replify.NewSSEEvent().WithEvent("token").WithID("42").WithData(map[string]string{"content": "Hello"})
//
// An SSEEvent is not safe for concurrent mutation.
type SSEEvent struct {
	id       string
	event    string
	data     any
	retry    int
	comment  string
	hasID    bool
	hasEvent bool
	hasComm  bool
	ascii    bool // opt-in: transliterate text fields to ASCII on Encode
}

// NewSSEEvent creates an empty [SSEEvent].
//
// Returns:
//   - A pointer to a new, empty [SSEEvent].
func NewSSEEvent() *SSEEvent {
	return &SSEEvent{}
}

// WithID sets the event id (the client echoes it back as Last-Event-ID on reconnect).
// The value must not contain a line break or NUL; [SSEEvent.Encode] reports
// [ErrSSEInvalidField] otherwise instead of emitting an injectable stream.
func (e *SSEEvent) WithID(id string) *SSEEvent {
	if e == nil {
		return e
	}
	e.id, e.hasID = id, true
	return e
}

// WithEvent sets the event type (the client dispatches it under this name instead of "message").
// The value must not contain a line break; [SSEEvent.Encode] reports [ErrSSEInvalidField] otherwise.
func (e *SSEEvent) WithEvent(name string) *SSEEvent {
	if e == nil {
		return e
	}
	e.event, e.hasEvent = name, true
	return e
}

// WithData sets the event payload. A string or []byte is written as-is, nil writes no data
// field, and any other value is JSON-encoded. Multi-line payloads are split on \n, \r\n and \r
// and written as one "data:" line per line.
func (e *SSEEvent) WithData(v any) *SSEEvent {
	if e == nil {
		return e
	}
	e.data = v
	return e
}

// WithRetry sets the client reconnection delay in milliseconds. A zero or negative value is
// ignored (no retry field is written), because the spec only accepts non-negative digits and a
// zero delay would make clients reconnect in a tight loop.
func (e *SSEEvent) WithRetry(ms int) *SSEEvent {
	if e == nil {
		return e
	}
	e.retry = ms
	return e
}

// WithComment sets a comment, written as lines starting with ":". Comments are ignored by
// clients and are useful as keep-alives. A multi-line comment is split into one line per
// line, so a comment can never inject another field.
func (e *SSEEvent) WithComment(text string) *SSEEvent {
	if e == nil {
		return e
	}
	e.comment, e.hasComm = text, true
	return e
}

// WithTransliteration opts in to ASCII output: on Encode the event name, id, comment and any
// string or []byte data are transliterated to 7-bit ASCII with [translit] (for example
// "xin chào" becomes "xin chao"; characters without a mapping are dropped). It is off by
// default, because the stream is UTF-8 and clients decode it fine; use it only for consumers
// that need plain ASCII.
//
// Data that is JSON-encoded (maps, structs, ...) and the envelope are NOT transliterated: a
// replacement could contain a quote or backslash and break the JSON. Transliterate such values
// yourself, or pass them as a string. Transliteration runs before the line-break checks, so a
// replacement can never smuggle a line break into an event name or id.
func (e *SSEEvent) WithTransliteration() *SSEEvent {
	if e == nil {
		return e
	}
	e.ascii = true
	return e
}

// text returns s as valid UTF-8, transliterated to ASCII when [SSEEvent.WithTransliteration] is set.
func (e *SSEEvent) text(s string) string {
	s = sseValidUTF8(s)
	if e.ascii {
		s = translit.Unidecode(s)
	}
	return s
}

// dataValue returns the payload to encode: string and []byte values are transliterated when
// [SSEEvent.WithTransliteration] is set, anything else is returned as is.
func (e *SSEEvent) dataValue() any {
	if !e.ascii {
		return e.data
	}
	switch d := e.data.(type) {
	case string:
		return e.text(d)
	case []byte:
		return e.text(string(d))
	}
	return e.data
}

// ID returns the event id.
func (e *SSEEvent) ID() string {
	if e == nil {
		return ""
	}
	return e.id
}

// Event returns the event type.
func (e *SSEEvent) Event() string {
	if e == nil {
		return ""
	}
	return e.event
}

// Data returns the payload as set by [SSEEvent.WithData].
func (e *SSEEvent) Data() any {
	if e == nil {
		return nil
	}
	return e.data
}

// Retry returns the reconnection delay in milliseconds (0 when unset).
func (e *SSEEvent) Retry() int {
	if e == nil {
		return 0
	}
	return e.retry
}

// Comment returns the comment text.
func (e *SSEEvent) Comment() string {
	if e == nil {
		return ""
	}
	return e.comment
}

// Encode renders the event in the SSE wire format, terminated by a blank line.
//
// Fields are written in the order comment, id, event, retry, data. The whole event is built in
// one buffer so that it can be sent with a single Write. Invalid UTF-8 is replaced with U+FFFD.
//
// A data string that is empty is written as a single "data:" line; per the spec a client does
// not dispatch an event whose data is empty, so use a comment for keep-alives.
//
// Returns:
//   - The encoded event (nil on failure).
//   - A [wrapper]: 200 on success; 400 with an error wrapping [ErrSSEInvalidField] for an
//     invalid event; 500 with the JSON error when the payload cannot be marshaled.
func (e *SSEEvent) Encode() ([]byte, *wrapper) {
	b, err := e.encode()
	if err != nil {
		return nil, sseFail("SSEEvent.Encode: event cannot be encoded", err)
	}
	return b, New().OK().WithMessage("SSEEvent.Encode: event encoded")
}

// encode is the error-returning core of [SSEEvent.Encode].
func (e *SSEEvent) encode() ([]byte, error) {
	if e == nil {
		return nil, fmt.Errorf("%w: nil event", ErrSSEInvalidField)
	}
	payload, hasData, err := ssePayload(e.dataValue())
	if err != nil {
		return nil, err
	}
	return e.encodeWith(payload, hasData)
}

// encodeWith renders the event using an already resolved data payload.
func (e *SSEEvent) encodeWith(payload string, hasData bool) ([]byte, error) {
	id, event := e.text(e.id), e.text(e.event)
	if e.hasID && strings.ContainsAny(id, "\r\n\x00") {
		return nil, fmt.Errorf("%w: id must not contain CR, LF or NUL", ErrSSEInvalidField)
	}
	if e.hasEvent && strings.ContainsAny(event, "\r\n") {
		return nil, fmt.Errorf("%w: event must not contain CR or LF", ErrSSEInvalidField)
	}
	hasRetry := e.retry > 0
	if !e.hasComm && !e.hasID && !e.hasEvent && !hasRetry && !hasData {
		return nil, fmt.Errorf("%w: event has no fields", ErrSSEInvalidField)
	}

	sw := strchain.New()
	if e.hasComm {
		for _, line := range sseSplitLines(e.text(e.comment)) {
			sseWriteField(sw, "", line) // a comment is a line starting with ":"
		}
	}
	if e.hasID {
		sseWriteField(sw, "id", id)
	}
	if e.hasEvent {
		sseWriteField(sw, "event", event)
	}
	if hasRetry {
		sseWriteField(sw, "retry", strconv.Itoa(e.retry))
	}
	if hasData {
		for _, line := range sseSplitLines(sseValidUTF8(payload)) {
			sseWriteField(sw, "data", line)
		}
	}
	sw.Line("") // the blank line that ends the event
	return sw.Bytes(), nil
}

// sseWriteField writes one "name: value" line; an empty value is written as "name:" and an
// empty name produces a comment line (":" or ": text").
func sseWriteField(sw strchain.Weaver, name, value string) {
	sw.Append(name).Append(":")
	if value != "" {
		sw.Space().Append(value)
	}
	sw.Line("")
}

// sseSplitLines splits on \r\n, \r and \n, keeping empty lines; a trailing line break
// yields a final empty line, which round-trips to a trailing newline in the data.
func sseSplitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.Split(s, "\n")
}

func sseValidUTF8(s string) string {
	return strings.ToValidUTF8(s, "�")
}

// ssePayload resolves a data value into the text of the data field. Strings, []byte and the
// basic scalar types (bool, integers, floats) are converted with [conv.String], so they are
// written as plain text; everything else is JSON-encoded. conv.String is deliberately not used
// for maps, slices, structs, times or errors: it would render them with fmt ("map[a:1]")
// instead of JSON.
func ssePayload(v any) (string, bool, error) {
	switch d := v.(type) {
	case nil:
		return "", false, nil
	case string, []byte, bool,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64:
		s, err := conv.String(d)
		if err != nil {
			return "", false, fmt.Errorf("replify: SSE data cannot be converted to text: %w", err)
		}
		return s, true, nil
	}
	b, err := encoding.MarshalJSON(v)
	if err != nil {
		return "", false, fmt.Errorf("replify: SSE data cannot be marshaled: %w", err)
	}
	return string(b), true, nil
}

// SSEWriter streams [SSEEvent] values to an [http.ResponseWriter]. It is created by
// [wrapper.SSE], opened with [SSEWriter.Open], and fed with [SSEWriter.Send] or
// [SSEWriter.Stream]. Each event is written with a single Write call and flushed immediately.
//
// A SSEWriter serializes its own writes with a mutex, so Send may be called from several
// goroutines, but the order of events is then up to the caller. Configure it before Open.
type SSEWriter struct {
	w *wrapper

	mu           sync.Mutex
	rw           http.ResponseWriter
	rc           *http.ResponseController
	opened       bool
	keepAlive    bool           // also set "Connection: keep-alive" (HTTP/1.x only)
	noAccel      bool           // do NOT set "X-Accel-Buffering: no"
	writeTimeout time.Duration  // per-event write deadline; 0 clears the server's deadline on Open
	envelope     SSEEnvelope    // how the replify envelope is carried
	base         map[string]any // envelope snapshot taken on Open (SSEEnvelopeEach)
}

// SSE creates an [SSEWriter] that streams on behalf of this wrapper: its status decides
// whether a stream may start, and its metadata headers are sent with the stream.
//
// Returns:
//   - A new [SSEWriter], or nil when the wrapper is not available (a nil writer is safe to use;
//     its methods return [ErrSSENotStreamable]).
//
// Example:
//
//	s := replify.New().OK().WithMessage("Streaming").SSE()
//	if err := s.Open(rw); err != nil {
//	    return
//	}
//	_ = s.Send(replify.NewSSEEvent().WithEvent("token").WithData("Hello"))
func (w *wrapper) SSE() *SSEWriter {
	if !w.Available() {
		return nil
	}
	return &SSEWriter{w: w}
}

// WithKeepAliveHeader also sends "Connection: keep-alive". It is off by default because the
// header is connection-specific and forbidden in HTTP/2, where Go's server would drop it, and
// because HTTP/1.1 connections are persistent anyway. Enable it for HTTP/1.0 clients or proxies.
func (s *SSEWriter) WithKeepAliveHeader() *SSEWriter {
	if s != nil {
		s.keepAlive = true
	}
	return s
}

// WithoutAccelBuffering stops [SSEWriter.Open] from sending "X-Accel-Buffering: no", the header
// that tells nginx not to buffer the stream.
func (s *SSEWriter) WithoutAccelBuffering() *SSEWriter {
	if s != nil {
		s.noAccel = true
	}
	return s
}

// WithEnvelope selects how the replify envelope is carried; the default is [SSEEnvelopeInitial].
// The envelope is a snapshot of the wrapper taken when the stream opens, so later changes to the
// wrapper do not affect it.
func (s *SSEWriter) WithEnvelope(mode SSEEnvelope) *SSEWriter {
	if s != nil {
		s.envelope = mode
	}
	return s
}

// WithWriteTimeout sets a deadline applied before every event is written, using
// [http.ResponseController.SetWriteDeadline]. When it is not set (the default), Open clears the
// server's WriteTimeout for this response so a long-lived stream is not cut off. Writers that do
// not support deadlines are ignored silently.
func (s *SSEWriter) WithWriteTimeout(d time.Duration) *SSEWriter {
	if s != nil && d > 0 {
		s.writeTimeout = d
	}
	return s
}

// Open validates the wrapper, sets the stream headers, writes status 200 and flushes, so that
// the client sees the stream open before the first event.
//
// Headers: "Content-Type: text/event-stream; charset=utf-8", "Cache-Control: no-cache",
// "X-Accel-Buffering: no" (see [SSEWriter.WithoutAccelBuffering]), optionally "Connection:
// keep-alive" (see [SSEWriter.WithKeepAliveHeader]), plus the wrapper's metadata headers.
// "Content-Length" is never set. All are applied before the first write.
//
// The status of a stream is always 200 (EventSource accepts nothing else and the status cannot
// change after the headers are flushed). If the wrapper is not a 2xx response, or is 204, Open
// writes the normal replify JSON response instead and returns a wrapper carrying [ErrSSENotStreamable].
//
// Open fails with [ErrSSEFlushUnsupported], before writing anything, if the writer cannot flush.
// Calling Open again on an open stream is a no-op.
//
// Returns:
//   - A [wrapper]: 200 when the stream is open. Otherwise it carries the failure: the status of
//     the original wrapper plus [ErrSSENotStreamable] when no stream was started, 500 plus
//     [ErrSSEFlushUnsupported] when the writer cannot flush, or 500 with the write error.
//     Inspect it with IsError and Cause.
func (s *SSEWriter) Open(rw http.ResponseWriter) *wrapper {
	if s == nil || !s.w.Available() {
		return sseFail("SSEWriter.Open: no wrapper to stream", ErrSSENotStreamable)
	}
	if rw == nil {
		return sseFail("SSEWriter.Open: http.ResponseWriter is required", errors.New("replify: SSE requires a non-nil http.ResponseWriter"))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.opened {
		return New().OK().WithMessage("SSEWriter.Open: stream is already open")
	}
	if !s.w.IsSuccess() || s.w.EqualHeader(NoContent) {
		code := s.w.StatusCode()
		s.w.WriteJSON(rw)
		return New().WithStatusCode(code).
			WithMessage("SSEWriter.Open: wrapper is not a streamable response, JSON written instead").
			WithErrorAck(fmt.Errorf("%w: status %d", ErrSSENotStreamable, code))
	}
	if err := s.openLocked(rw); err != nil {
		return sseFail("SSEWriter.Open: stream cannot be opened", err)
	}
	return New().OK().WithMessage("SSEWriter.Open: stream opened")
}

// openLocked sets the headers and starts the stream. The caller holds s.mu and has validated the wrapper.
func (s *SSEWriter) openLocked(rw http.ResponseWriter) error {
	if !sseCanFlush(rw) {
		return ErrSSEFlushUnsupported
	}

	h := rw.Header()
	h.Del(HeaderContentLength.String())
	h.Set(HeaderContentType.String(), MediaTypeTextEventStream.String())
	h.Set(HeaderCacheControl.String(), "no-cache")
	if s.keepAlive {
		h.Set(HeaderConnection.String(), "keep-alive")
	}
	if !s.noAccel {
		h.Set(HeaderXAccelBuffering.String(), "no")
	}
	s.w.attachMetadata(rw)

	rc := http.NewResponseController(rw)
	if s.writeTimeout == 0 {
		_ = rc.SetWriteDeadline(time.Time{}) // lift the server's WriteTimeout for this stream
	}
	rw.WriteHeader(http.StatusOK)
	if err := rc.Flush(); err != nil {
		return fmt.Errorf("replify: SSE flush failed: %w", err)
	}
	s.rw, s.rc, s.opened = rw, rc, true

	switch s.envelope {
	case SSEEnvelopeInitial:
		env := s.snapshot()
		buf, err := NewSSEEvent().WithEvent(SSEEnvelopeEvent).WithData(env).encode()
		if err != nil {
			return err
		}
		return s.writeLocked(buf)
	case SSEEnvelopeEach:
		s.base = s.snapshot()
	}
	return nil
}

// snapshot returns a private copy of the wrapper's envelope without the "data" field.
func (s *SSEWriter) snapshot() map[string]any {
	src := s.w.Respond()
	m := make(map[string]any, len(src))
	for k, v := range src {
		if k != "data" {
			m[k] = v
		}
	}
	return m
}

// Send encodes one event, writes it with a single Write call and flushes.
//
// Returns:
//   - A [wrapper]: 200 on success. On failure it carries the error: 400 with
//     [ErrSSEInvalidField] for an invalid event (the stream is left untouched), 500 with
//     [ErrSSENotOpen] before Open, or 500 with the write/flush error, which usually means that
//     the client has gone away.
func (s *SSEWriter) Send(ev *SSEEvent) *wrapper {
	if err := s.send(ev); err != nil {
		return sseFail("SSEWriter.Send: event cannot be sent", err)
	}
	return New().OK().WithMessage("SSEWriter.Send: event sent")
}

// send is the error-returning core of [SSEWriter.Send].
func (s *SSEWriter) send(ev *SSEEvent) error {
	if s == nil {
		return ErrSSENotStreamable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.opened {
		return ErrSSENotOpen
	}
	buf, err := s.encodeLocked(ev)
	if err != nil {
		return err
	}
	return s.writeLocked(buf)
}

// encodeLocked encodes ev, wrapping its payload in the envelope in [SSEEnvelopeEach] mode.
func (s *SSEWriter) encodeLocked(ev *SSEEvent) ([]byte, error) {
	if s.envelope != SSEEnvelopeEach || ev == nil || ev.data == nil {
		return ev.encode()
	}
	// Reuse the snapshot map: Send holds s.mu, so only one event is encoded at a time.
	s.base["data"] = ev.dataValue()
	payload, err := encoding.MarshalJSON(s.base)
	delete(s.base, "data")
	if err != nil {
		return nil, fmt.Errorf("replify: SSE envelope cannot be marshaled: %w", err)
	}
	return ev.encodeWith(string(payload), true)
}

// writeLocked writes one encoded event and flushes. The caller holds s.mu.
func (s *SSEWriter) writeLocked(buf []byte) error {
	if s.writeTimeout > 0 {
		_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	}
	if _, err := s.rw.Write(buf); err != nil {
		return fmt.Errorf("replify: SSE write failed: %w", err)
	}
	if err := s.rc.Flush(); err != nil {
		return fmt.Errorf("replify: SSE flush failed: %w", err)
	}
	return nil
}

// WriteSSE opens an SSE stream on rw and sends the given events, one flush per event. It is the
// one-shot form of [wrapper.SSE] + [SSEWriter.Open] + [SSEWriter.Send], with the default
// [SSEEnvelopeInitial] mode (an initial envelope event, then the given events). A nil event is skipped.
//
// Returns:
//   - A [wrapper]: 200 on success. Otherwise the result of the step that failed, as described
//     for [SSEWriter.Open] (for example [ErrSSENotStreamable] with the JSON response written, or
//     [ErrSSEFlushUnsupported]) and [SSEWriter.Send].
//
// Example:
//
//	res := replify.New().OK().WriteSSE(rw,
//	    replify.NewSSEEvent().WithEvent("token").WithID("msg-123").WithData(map[string]string{"content": "Hello"}).WithRetry(3000))
//	if res.IsError() {
//	    log.Println(res.Cause())
//	}
func (w *wrapper) WriteSSE(rw http.ResponseWriter, events ...*SSEEvent) *wrapper {
	s := w.SSE()
	if res := s.Open(rw); res.IsError() {
		return res
	}
	for _, ev := range events {
		if ev == nil {
			continue
		}
		if res := s.Send(ev); res.IsError() {
			return res
		}
	}
	return New().OK().WithMessage("wrapper.WriteSSE: events written")
}

// sseFail builds the failure wrapper for err: 400 for an invalid event, 499 when the client
// went away (context canceled), 408 for a deadline, and 500 otherwise.
func sseFail(msg string, err error) *wrapper {
	h := InternalServerError
	switch {
	case errors.Is(err, ErrSSEInvalidField):
		h = BadRequest
	case errors.Is(err, context.Canceled):
		h = ClientClosedRequest
	case errors.Is(err, context.DeadlineExceeded):
		h = RequestTimeout
	}
	return New().WithHeader(h).WithMessage(msg).WithErrorAck(err)
}

// sseCanFlush reports whether rw, or a writer it wraps through Unwrap, can flush.
func sseCanFlush(rw http.ResponseWriter) bool {
	for rw != nil {
		switch w := rw.(type) {
		case interface{ FlushError() error }:
			return true
		case http.Flusher:
			return true
		case interface{ Unwrap() http.ResponseWriter }:
			rw = w.Unwrap()
		default:
			return false
		}
	}
	return false
}

// SSEStream opens the stream on rw (if it is not open yet) and forwards every value received
// from ch as an event built by mapper, flushing after each one. It runs in the caller's
// goroutine and starts none, so nothing can leak.
//
// It returns when:
//   - ch is closed: a 200 wrapper (normal completion);
//   - ctx is done, for example because the client disconnected and ctx is the request context
//     (pass r.Context()): a wrapper carrying ctx.Err() (499 for context.Canceled, 408 for a
//     deadline);
//   - the stream cannot be opened: the wrapper returned by [SSEWriter.Open];
//   - an event cannot be encoded or written: a wrapper carrying that error (a write error
//     usually means that the client has gone away).
//
// A mapper that returns nil skips the value. The sender is responsible for closing ch; if the
// stream stops early, the sender should also watch ctx so that it never blocks on a send.
//
// Example:
//
//	func handler(rw http.ResponseWriter, r *http.Request) {
//	    tokens := generate(r.Context()) // <-chan string, closed when done
//	    res := replify.SSEStream(r.Context(), replify.New().OK().SSE(), rw, tokens,
//	        func(tok string) *replify.SSEEvent {
//	            return replify.NewSSEEvent().WithEvent("token").WithData(tok)
//	        })
//	    _ = res // res.Cause() is context.Canceled when the client left
//	}
func SSEStream[T any](ctx context.Context, s *SSEWriter, rw http.ResponseWriter, ch <-chan T, mapper func(T) *SSEEvent) *wrapper {
	if ch == nil || mapper == nil {
		return sseFail("SSEStream: invalid arguments", errors.New("replify: SSEStream requires a non-nil channel and mapper")).
			WithHeader(BadRequest)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return sseFail("SSEStream: context is already done", err)
	}
	if res := s.Open(rw); res.IsError() {
		return res
	}
	for {
		select {
		case <-ctx.Done():
			return sseFail("SSEStream: stream stopped, context is done", ctx.Err())
		case v, ok := <-ch:
			if !ok {
				return New().OK().WithMessage("SSEStream: stream completed")
			}
			// select picks randomly when both are ready; never send after cancellation.
			if err := ctx.Err(); err != nil {
				return sseFail("SSEStream: stream stopped, context is done", err)
			}
			ev := mapper(v)
			if ev == nil {
				continue
			}
			if res := s.Send(ev); res.IsError() {
				return res
			}
		}
	}
}

// Stream is the non-generic form of [SSEStream] for a channel of any values. See [SSEStream]
// for the return values.
func (s *SSEWriter) Stream(ctx context.Context, rw http.ResponseWriter, ch <-chan any, mapper func(any) *SSEEvent) *wrapper {
	return SSEStream(ctx, s, rw, ch, mapper)
}
