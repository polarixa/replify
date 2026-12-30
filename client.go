package replify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// The maximum bytes of the responses for a call that got a response body
const (
	// maxEnvelopeBytes bounds how much of a response body is read into memory.
	maxEnvelopeBytes = 32 << 20

	// maxPreallocBytes bounds the buffer that is sized from Content-Length, which
	// the server chooses, before anything is read.
	maxPreallocBytes = 4 << 20

	// maxEnvelopeFields bounds the number of top-level fields of an envelope,
	// which is far more than one has. Each costs memory to parse, whatever its
	// size.
	maxEnvelopeFields = 64

	// maxMetadataBytes bounds the fields of an envelope other than "data", which
	// are decoded into maps that can take many times their size.
	maxMetadataBytes = 1 << 20

	// maxMessageRunes bounds how much of the "message" of a server an error
	// repeats.
	maxMessageRunes = 256
)

// The messages of the responses for a call that got no envelope.
const (
	defaultMessageNotEnvelope = "response is not a replify envelope"
	defaultMessageUnreadable  = "cannot read the response"
)

var (
	errBodyTooLarge = errors.New("body exceeds the limit")

	// ErrNotEnvelope reports that no usable replify envelope was received: the
	// response or its Body is missing, the Body cannot be read, it holds something
	// else or too much, or it claims a success that the HTTP status denies.
	ErrNotEnvelope = errors.New("replify: response is not a replify envelope")
)

// UnwrapHTTP reads and closes the body of response and parses the replify
// envelope in it, as [UnwrapJSON] does.
//
// The result is never nil. For an envelope it has the status code of the
// envelope. An envelope that reports a failure, such as a 404, is not an error
// here: check the result with IsError. One that reports success, with a status
// code from 200 to 299, in a response with a status of 400 or more is rejected
// as no envelope.
//
// Without an envelope the result describes that failure and IsError is true. Its
// status code is that of response if it is 400 or more, so that a 503 from a
// proxy stays a 503, and 502 otherwise, also without a response. Its message is fixed text, which is safe
// to forward; the detail is only in the error and in Cause.
//
// Whenever response has a Body, it is replaced by one that yields the same bytes
// again, so that the response can still be logged or forwarded. The new Body is
// held in memory and needs no Close. If reading failed or the body is too large,
// it yields what was read and then that error, so that a shortened body does not
// look complete. ContentLength and the headers are not changed.
//
// The body of the result is meant to be read with methods such as
// QueryJSONBody, or with [Decode]. The Go type that Body returns depends on the
// content: an object or array is a string holding the JSON as sent, with its key
// order and any duplicate keys, where [UnwrapJSON] sorts the keys. Keeping them
// lets a signature over a struct still verify. Like any response, the result
// omits a "data" of false or null when it is written again.
//
// The result holds what the server sent, including "debug", "reason" and "meta",
// which may describe its internals. Do not write it to your own clients: send
// them a response of your own.
//
// Calls for different responses may run at the same time. A response must not
// be used elsewhere during the call. Cancelling the context of its request makes
// the read fail.
//
// Parameters:
//   - `response`: the response of an HTTP client.
//
// Returns:
//
// The response and an error, which is nil if an envelope was parsed. The body
// must be one JSON object of at most 32 MiB whose "status_code" is an integer
// from 100 to 599, with at most 64 fields and at most 1 MiB in the fields other
// than "data". Fields that are not part of an envelope are ignored. Every error matches [ErrNotEnvelope] with errors.Is, and one
// from reading also matches the error of the Body. The text of an error does not
// repeat the body, apart from at most one character of a syntax error.
//
// A compressed body is not decoded: leave that to the transport by not setting
// Accept-Encoding on the request.
func UnwrapHTTP(response *http.Response) (*R, error) {
	w, _, err := unwrap(response)
	return w, err
}

// Decode is [UnwrapHTTP] followed by decoding the "data" field of a successful
// envelope into a T with encoding/json.
//
// "data" is decoded from the bytes received, by the rules of json.Unmarshal. So
// a string stays a string, and an integer keeps its precision if T has an
// integer type there. In an any it becomes a float64, which is exact only up to
// 2^53.
//
// An envelope succeeds if its status code is from 200 to 299. Use [DecodeOr] to also decode the "data" of a
// failure.
//
// Parameters:
//   - `response`: the response of an HTTP client. Its Body is read, closed and
//     replaced as by [UnwrapHTTP].
//
// Returns:
//
// The value, the response and nil. On failure the value is the zero T. The
// response is never nil, and an error is one of these:
//
//   - for an envelope that does not succeed. The error text holds the status and
//     the message of the envelope, quoted and cut to 256 characters.
//
//   - for "data" that does not fit T. The error wraps that of encoding/json, so
//     errors.As finds a *json.UnmarshalTypeError. Its text can quote a number
//     from the data.
//
//   - without an envelope, that of [UnwrapHTTP], with its failure response.
//
// A successful envelope without "data", or with null, gives the zero T and no error.
func Decode[T any](response *http.Response) (T, *R, error) {
	// A RawMessage takes any "data" of a failure, which Decode does not use.
	value, _, w, err := DecodeOr[T, json.RawMessage](response)
	return value, w, err
}

// DecodeOr is [Decode] with a second type for failures: it decodes "data"
// into a T if the envelope succeeds, with a status code from 200 to 299, and
// into an E otherwise. Only one of the two is filled.
//
//	user, problem, r, err := replify.DecodeOr[User, Problem](resp)
//	switch {
//	case err == nil:
//		// use user
//	case errors.Is(err, replify.ErrNotEnvelope):
//		// no envelope: r.StatusCode() is that of the transport, or 502
//	case !r.IsSuccess():
//		// the server reported a failure: use r.StatusCode() and problem
//	default:
//		// "data" does not fit User
//	}
//
// Parameters:
//   - `response`: the response of an HTTP client. Its Body is read, closed and
//     replaced as by [UnwrapHTTP].
//
// Returns:
//
// The success value, the failure value, the response and an error. The response
// is never nil.
//
// The error is nil only for a successful envelope whose "data" fits T. For an
// envelope that does not succeed it is never nil, also when E was filled: its
// text holds the status and the message of the envelope, quoted and cut. If "data" does not fit
// E, E is zero and the error wraps that of encoding/json too. Without "data",
// or with null, the value is zero. Without an envelope, both values are zero and
// the response and error are those of [UnwrapHTTP].
func DecodeOr[T, E any](response *http.Response) (T, E, *R, error) {
	var (
		value   T
		failure E
	)
	w, data, err := unwrap(response)
	if err != nil {
		return value, failure, w, err
	}
	if w.IsSuccess() {
		value, err = decodeBody[T](data)
		return value, failure, w, err
	}

	// The message is chosen by the server: it is quoted so that it cannot add
	// lines to a log, and cut so that it cannot flood one.
	err = fmt.Errorf("replify: response has status %d: %.*q", w.StatusCode(), maxMessageRunes, w.Message())
	failure, decodeErr := decodeBody[E](data)
	if decodeErr != nil {
		err = fmt.Errorf("%w; %w", err, decodeErr)
	}
	return value, failure, w, err
}

// drainBody reads the body of response, closes it and replaces it with a reader
// of what was read. At most maxEnvelopeBytes+1 bytes are read, the extra byte
// showing that the body is too large. Content-Length only sizes the buffer, up
// to maxPreallocBytes.
//
// response and its Body must not be nil. The returned bytes are also those that
// the new Body yields, so they must not be modified.
//
// The error reports a failed read or a body that is too large, and matches
// [ErrNotEnvelope] in both cases. The bytes read so far are returned with
// it, and the new Body fails with the same error after them. An error of Close
// is ignored.
func drainBody(response *http.Response) ([]byte, error) {
	original := response.Body
	defer original.Close()

	var buf bytes.Buffer
	if n := response.ContentLength; n > 0 {
		// The extra room lets ReadFrom see the end without growing the buffer.
		buf.Grow(int(min(n, maxPreallocBytes)) + bytes.MinRead)
	}
	_, err := buf.ReadFrom(io.LimitReader(original, maxEnvelopeBytes+1))
	body := buf.Bytes()
	switch {
	case err != nil:
		err = fmt.Errorf("%w: read response: %w", ErrNotEnvelope, err)
	case len(body) > maxEnvelopeBytes:
		err = fmt.Errorf("%w: %w of %d bytes", ErrNotEnvelope, errBodyTooLarge, maxEnvelopeBytes)
	}
	var replay io.Reader = bytes.NewReader(body)
	if err != nil {
		replay = io.MultiReader(replay, errorReader{err})
	}
	response.Body = io.NopCloser(replay)
	return body, err
}

// decodeBody decodes the "data" field of an envelope into a V. It returns the
// zero V if there is no data, or with an error.
func decodeBody[V any](data json.RawMessage) (V, error) {
	var value, zero V
	if len(data) == 0 {
		return zero, nil
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return zero, fmt.Errorf("replify: decode response data: %w", err)
	}
	return value, nil
}

// unwrapCast returns the response for a call that got no envelope. As in
// [fsFail], err is kept for server code and its text is not serialized.
func unwrapCast(response *http.Response, message string, code ReasonCode, err error) *R {
	// The status of the transport is kept only if it is an error status.
	status, class := http.StatusBadGateway, "Server Error"
	if response != nil && response.StatusCode >= http.StatusBadRequest && response.StatusCode <= 599 {
		status = response.StatusCode
		if status < http.StatusInternalServerError {
			class = "Client Error"
		}
	}
	header := Header().WithCode(status).WithText(http.StatusText(status)).WithType(class)
	fingerprint := NewFingerprint(code.String(), "replify.unwrap", "client.go", 0)
	w := New().
		WithHeader(header).
		WithMessage(message).
		WithReasonCode(code).
		WithReasonCategory(CategoryDependencyExternalService)
	w.errors = NewErrorAck(err)
	w.issue = newIssue().
		WithID(NewIssueID()).
		WithFingerprint(fingerprint).
		WithMessage(message)
	w.autoAdjust()
	return w.ReplyPtr()
}

// unwrap is the common part of [UnwrapHTTP] and [DecodeOr]. It returns the
// response, which is never nil, and the "data" field exactly as it was received.
// "data" is nil if the envelope has none or the error is not nil.
func unwrap(response *http.Response) (*R, json.RawMessage, error) {
	if response == nil || response.Body == nil {
		err := fmt.Errorf("%w: response has no body", ErrNotEnvelope)
		return unwrapCast(response, defaultMessageUnreadable, ReasonCodeDependencyFailed, err), nil, err
	}
	// invalid is the outcome of a body that was read but is not an envelope.
	invalid := func(err error) (*R, json.RawMessage, error) {
		return unwrapCast(response, defaultMessageNotEnvelope, ReasonCodeDependencyInvalidResponse, err), nil, err
	}
	body, err := drainBody(response)
	if errors.Is(err, errBodyTooLarge) {
		return invalid(err)
	}
	if err != nil {
		return unwrapCast(response, defaultMessageUnreadable, ReasonCodeDependencyFailed, err), nil, err
	}

	// UnwrapJSON repairs some invalid JSON and accepts any object, so the
	// format is checked strictly first. The fields are counted before that, so
	// that a body with millions of them does not fill a map.
	if hasMoreFields(body, maxEnvelopeFields) {
		return invalid(fmt.Errorf("%w: more than %d fields", ErrNotEnvelope, maxEnvelopeFields))
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return invalid(fmt.Errorf("%w: %w", ErrNotEnvelope, err))
	}
	var status int
	if err := json.Unmarshal(fields["status_code"], &status); err != nil || status < 100 || status > 599 {
		return invalid(fmt.Errorf("%w: no valid status_code", ErrNotEnvelope))
	}
	if status >= http.StatusOK && status < http.StatusMultipleChoices && response.StatusCode >= http.StatusBadRequest {
		return invalid(fmt.Errorf("%w: status_code %d in a response with HTTP status %d", ErrNotEnvelope, status, response.StatusCode))
	}
	size := 0
	for key, value := range fields {
		if key != "data" {
			size += len(value)
		}
	}
	if size > maxMetadataBytes {
		return invalid(fmt.Errorf("%w: fields other than data exceed %d bytes", ErrNotEnvelope, maxMetadataBytes))
	}

	// UnwrapJSON decodes "data" and encodes it again into a string, which is
	// most of its cost for a large response, and sorts its keys, which breaks
	// signatures over structs. An object or an array is stored as the string
	// received instead; the wrapper treats both alike.
	data := fields["data"]
	composite := len(data) > 0 && (data[0] == '{' || data[0] == '[')
	if composite {
		delete(fields, "data")
	}
	envelope, err := json.Marshal(fields)
	if err != nil {
		return invalid(fmt.Errorf("%w: %w", ErrNotEnvelope, err))
	}
	w, err := UnwrapJSON(string(envelope))
	if err != nil {
		// The error of UnwrapJSON can quote the whole body.
		return invalid(ErrNotEnvelope)
	}
	if composite {
		w.data = string(data)
	}
	return w.ReplyPtr(), data, nil
}

// hasMoreFields reports whether the object in body has more than limit
// top-level fields. It counts the commas between them and allocates nothing.
// body need not be valid JSON, which json.Unmarshal checks before it allocates;
// the answer is exact if it is.
func hasMoreFields(body []byte, limit int) bool {
	depth, commas := 0, 0
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '"':
			// Skip the string, whose commas and brackets do not count.
			for i++; i < len(body) && body[i] != '"'; i++ {
				if body[i] == '\\' {
					i++ // the escaped byte cannot end the string
				}
			}
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		case ',':
			if depth == 1 {
				if commas++; commas >= limit {
					return true
				}
			}
		}
	}
	return false
}

// errorReader fails every read with err.
type errorReader struct {
	err error
}

// Read reads nothing and returns the error of r.
func (r errorReader) Read([]byte) (int, error) {
	return 0, r.err
}
