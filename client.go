package replify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// maxEnvelopeBytes bounds how much of a response body is read into memory.
const maxEnvelopeBytes = 32 << 20

// maxPreallocBytes bounds the buffer that is sized from Content-Length, which
// the server chooses, before anything is read.
const maxPreallocBytes = 4 << 20

// The messages of the responses for a call that got no envelope.
const (
	msgNotEnvelope = "response is not a replify envelope"
	msgUnreadable  = "cannot read the response"
)

var errBodyTooLarge = errors.New("body exceeds the limit")

// ErrNotEnvelope reports that no replify envelope was received: the response or
// its Body is missing, the Body cannot be read, or it holds something else.
var ErrNotEnvelope = errors.New("replify: response is not a replify envelope")

// UnwrapHTTP reads and closes the body of response and parses the replify
// envelope in it, as [UnwrapJSON] does.
//
// The result is never nil. For an envelope it has the status code of the
// envelope, and the status of response is not looked at. An envelope that
// reports a failure, such as a 404, is not an error here: check the result with
// IsError.
//
// Without an envelope the result describes that failure and IsError is true. Its
// status code is that of response if it is 400 or more, so that a 503 from a
// proxy stays a 503, and 502 otherwise. Its message is fixed text, which is safe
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
// from 100 to 599. Every error matches [ErrNotEnvelope] with errors.Is, and one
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
// An envelope succeeds if its status code is from 200 to 299; the status of
// response is not looked at. Use [DecodeOr] to also decode the "data" of a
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
//     the message of the envelope.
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
// text holds the status and the message of the envelope. If "data" does not fit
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
		value, err = decodeData[T](data)
		return value, failure, w, err
	}

	err = fmt.Errorf("replify: response has status %d: %s", w.StatusCode(), w.Message())
	failure, decodeErr := decodeData[E](data)
	if decodeErr != nil {
		err = fmt.Errorf("%w; %w", err, decodeErr)
	}
	return value, failure, w, err
}

// decodeData decodes the "data" field of an envelope into a V. It returns the
// zero V if there is no data, or with an error.
func decodeData[V any](data json.RawMessage) (V, error) {
	var value, zero V
	if len(data) == 0 {
		return zero, nil
	}
	if err := json.Unmarshal(data, &value); err != nil {
		// Unmarshal can fill part of a value before it fails.
		return zero, fmt.Errorf("replify: decode response data: %w", err)
	}
	return value, nil
}

// unwrap is the common part of [UnwrapHTTP] and [DecodeOr]. It returns the
// response, which is never nil, and the "data" field exactly as it was received.
// "data" is nil if the envelope has none or the error is not nil.
func unwrap(response *http.Response) (*R, json.RawMessage, error) {
	if response == nil || response.Body == nil {
		err := fmt.Errorf("%w: response has no body", ErrNotEnvelope)
		return unwrapFail(response, msgUnreadable, ReasonCodeDependencyFailed, err), nil, err
	}
	// invalid is the outcome of a body that was read but is not an envelope.
	invalid := func(err error) (*R, json.RawMessage, error) {
		return unwrapFail(response, msgNotEnvelope, ReasonCodeDependencyInvalidResponse, err), nil, err
	}
	body, err := drainBody(response)
	if errors.Is(err, errBodyTooLarge) {
		return invalid(err)
	}
	if err != nil {
		return unwrapFail(response, msgUnreadable, ReasonCodeDependencyFailed, err), nil, err
	}

	// UnwrapJSON repairs some invalid JSON and accepts any object, so the
	// format is checked strictly first.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return invalid(fmt.Errorf("%w: %w", ErrNotEnvelope, err))
	}
	var status int
	if err := json.Unmarshal(fields["status_code"], &status); err != nil || status < 100 || status > 599 {
		return invalid(fmt.Errorf("%w: no valid status_code", ErrNotEnvelope))
	}

	// UnwrapJSON decodes "data" and encodes it again into a string, which is
	// most of its cost for a large response, and sorts its keys, which breaks
	// signatures over structs. An object or an array is stored as the string
	// received instead; the wrapper treats both alike.
	data := fields["data"]
	composite := len(data) > 0 && (data[0] == '{' || data[0] == '[')
	envelope := body
	if composite {
		delete(fields, "data")
		if envelope, err = json.Marshal(fields); err != nil {
			return invalid(fmt.Errorf("%w: %w", ErrNotEnvelope, err))
		}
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

// unwrapFail returns the response for a call that got no envelope. As in
// [fsFail], err is kept for server code and its text is not serialized.
func unwrapFail(response *http.Response, message string, code ReasonCode, err error) *R {
	status, class := http.StatusBadGateway, "Server Error"
	if response != nil && response.StatusCode >= http.StatusBadRequest && response.StatusCode <= 599 {
		status = response.StatusCode
		if status < http.StatusInternalServerError {
			class = "Client Error"
		}
	}
	w := New().
		WithHeader(Header().WithCode(status).WithText(http.StatusText(status)).WithType(class)).
		WithMessage(message).
		WithReasonCode(code).
		WithReasonCategory(CategoryDependencyExternalService)
	w.errors = NewErrorAck(err)

	// Set the issue here: the automatic one would copy the error text.
	w.issue = newIssue().
		WithID(NewIssueID()).
		WithFingerprint(NewFingerprint(string(code), "replify.unwrap", "client.go", 0)).
		WithMessage(message)
	w.autoAdjust()
	return w.ReplyPtr()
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

// errorReader fails every read with err.
type errorReader struct {
	err error
}

// Read reads nothing and returns the error of r.
func (r errorReader) Read([]byte) (int, error) {
	return 0, r.err
}
