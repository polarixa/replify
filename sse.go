package replify

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/polarixa/replify/pkg/encoding"
)

// ErrSSEInvalidField is returned (wrapped) when an [SSEEvent] cannot be encoded safely: an
// event name or id containing a line break, an id containing NUL, or an event with no fields.
var ErrSSEInvalidField = errors.New("replify: invalid SSE event field")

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
//   - The encoded event, or an error wrapping [ErrSSEInvalidField] (or the JSON error when the
//     payload cannot be marshaled).
func (e *SSEEvent) Encode() ([]byte, error) {
	if e == nil {
		return nil, fmt.Errorf("%w: nil event", ErrSSEInvalidField)
	}
	payload, hasData, err := ssePayload(e.data)
	if err != nil {
		return nil, err
	}
	return e.encodeWith(payload, hasData)
}

// encodeWith renders the event using an already resolved data payload.
func (e *SSEEvent) encodeWith(payload string, hasData bool) ([]byte, error) {
	if e.hasID && strings.ContainsAny(e.id, "\r\n\x00") {
		return nil, fmt.Errorf("%w: id must not contain CR, LF or NUL", ErrSSEInvalidField)
	}
	if e.hasEvent && strings.ContainsAny(e.event, "\r\n") {
		return nil, fmt.Errorf("%w: event must not contain CR or LF", ErrSSEInvalidField)
	}
	hasRetry := e.retry > 0
	if !e.hasComm && !e.hasID && !e.hasEvent && !hasRetry && !hasData {
		return nil, fmt.Errorf("%w: event has no fields", ErrSSEInvalidField)
	}

	var b strings.Builder
	if e.hasComm {
		for _, line := range sseSplitLines(sseValidUTF8(e.comment)) {
			b.WriteByte(':')
			if line != "" {
				b.WriteByte(' ')
				b.WriteString(line)
			}
			b.WriteByte('\n')
		}
	}
	if e.hasID {
		b.WriteString("id:")
		sseWriteValue(&b, sseValidUTF8(e.id))
		b.WriteByte('\n')
	}
	if e.hasEvent {
		b.WriteString("event:")
		sseWriteValue(&b, sseValidUTF8(e.event))
		b.WriteByte('\n')
	}
	if hasRetry {
		b.WriteString("retry: ")
		b.WriteString(strconv.Itoa(e.retry))
		b.WriteByte('\n')
	}
	if hasData {
		for _, line := range sseSplitLines(sseValidUTF8(payload)) {
			b.WriteString("data:")
			sseWriteValue(&b, line)
			b.WriteByte('\n')
		}
	}
	b.WriteByte('\n')
	return []byte(b.String()), nil
}

// sseWriteValue writes " value" (or nothing for an empty value).
func sseWriteValue(b *strings.Builder, v string) {
	if v != "" {
		b.WriteByte(' ')
		b.WriteString(v)
	}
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

// ssePayload resolves a data value into the text of the data field.
func ssePayload(v any) (string, bool, error) {
	switch d := v.(type) {
	case nil:
		return "", false, nil
	case string:
		return d, true, nil
	case []byte:
		return string(d), true, nil
	}
	b, err := encoding.MarshalJSON(v)
	if err != nil {
		return "", false, fmt.Errorf("replify: SSE data cannot be marshaled: %w", err)
	}
	return string(b), true, nil
}
