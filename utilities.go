package replify

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/polarixa/replify/pkg/conv"
	"github.com/polarixa/replify/pkg/encoding"
	"github.com/polarixa/replify/pkg/slogger"
	"github.com/polarixa/replify/pkg/strchain"
	"github.com/polarixa/replify/pkg/strutil"
	"github.com/polarixa/replify/pkg/sysx"
)

// calculateSize calculates the size of the marshaled data.
// It uses encoding.Marshal to marshal the data and returns the length of the resulting byte slice.
// If an error occurs during marshaling, it returns 0.
func calculateSize(data any) int {
	_bytes, err := encoding.MarshalJSON(data)
	if err != nil {
		return 0
	}
	return len(_bytes)
}

// compress compresses the given data using gzip and encodes it in base64.
// It first marshals the data using encoding.Marshal, then compresses the resulting byte slice
// using gzip. The compressed data is then encoded in base64 and returned as a string.
// If any error occurs during marshaling or compression, it returns an empty string.
func compress(data any) string {
	_bytes, err := encoding.MarshalJSON(data)
	if err != nil {
		return ""
	}
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err = gz.Write(_bytes)
	if err != nil {
		return ""
	}
	err = gz.Close()
	if err != nil {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// decompress decompresses the given data using gzip and decodes it from base64.
// It first decodes the base64 encoded data using base64.StdEncoding.DecodeString,
// then decompresses the resulting byte slice using gzip. The decompressed data is
// then unmarshaled using encoding.Unmarshal and returned as an interface{}.
// If any error occurs during decoding or decompression, it returns nil.
func decompress(data string) any {
	_bytes, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil
	}
	gz, err := gzip.NewReader(bytes.NewReader(_bytes))
	if err != nil {
		return nil
	}
	defer gz.Close()
	var buf bytes.Buffer
	_, err = buf.ReadFrom(gz)
	if err != nil {
		return nil
	}
	var result any
	if err := encoding.UnmarshalJSON(buf.Bytes(), &result); err != nil {
		return nil
	}
	return result
}

// chunk splits data into independent copies of at most defaultChunkSize bytes
// each. This is useful for streaming large payloads in smaller segments.
// It returns nil for empty input.
func chunk(_bytes []byte) [][]byte {
	var chunks [][]byte
	for i := 0; i < len(_bytes); i += defaultChunkSize {
		end := i + defaultChunkSize
		if end > len(_bytes) {
			end = len(_bytes)
		}
		// Create a copy of the chunk to avoid referencing the underlying array.
		// This is important to ensure that each chunk is independent and can be
		// processed separately without affecting the others.
		chunk := make([]byte, end-i)
		copy(chunk, _bytes[i:end])
		chunks = append(chunks, chunk)
	}
	return chunks
}

// jsonpass converts a Go value to its JSON string representation or returns the value directly if it is already a string.
//
// This function checks if the input data is a string; if so, it returns it directly.
// Otherwise, it marshals the input value `data` into a JSON string using the
// MarshalToString function. If an error occurs during marshalling, it returns an empty string.
//
// Parameters:
//   - `data`: The Go value to be converted to JSON, or a string to be returned directly.
//
// Returns:
//   - A string containing the JSON representation of the input value, or an empty string if an error occurs.
//
// Example:
//
//	jsonStr := jsonpass(myStruct)
func jsonpass(data any) string {
	if s, ok := data.(string); ok {
		return s
	}
	return encoding.JSON(data)
}

// jsonpretty converts a Go value to its pretty-printed JSON string representation or returns the value directly if it is already a string.
//
// This function checks if the input data is a string; if so, it returns it directly.
// Otherwise, it marshals the input value `data` into a formatted JSON string using
// the MarshalIndent function. If an error occurs during marshalling, it returns an empty string.
//
// Parameters:
//   - `data`: The Go value to be converted to pretty-printed JSON, or a string to be returned directly.
//
// Returns:
//   - A string containing the pretty-printed JSON representation of the input value, or an empty string if an error occurs.
//
// Example:
//
//	jsonPrettyStr := jsonpretty(myStruct)
func jsonpretty(data any) string {
	if s, ok := data.(string); ok {
		return s
	}
	return encoding.JSON(data, true)
}

// httpStatusLevel maps an HTTP status code to its corresponding [slogger.Level].
//
//   - 1xx → Debug  (informational)
//   - 2xx → Info   (success)
//   - 3xx → Warn   (redirection)
//   - 4xx → Error  (client error)
//   - 5xx → Error  (server error; Fatal is avoided — it calls os.Exit(1))
//   - other → Trace
func httpStatusLevel(code int) slogger.Level {
	switch {
	case code >= 400:
		return slogger.ErrorLevel
	case code >= 300:
		return slogger.WarnLevel
	case code >= 200:
		return slogger.InfoLevel
	case code >= 100:
		return slogger.DebugLevel
	default:
		return slogger.TraceLevel
	}
}

// gatewayStatus returns the status code and the header type with which to report
// that response, the answer of another server, could not be used. The status of
// response is kept if it is an error status, from 400 to 599. Otherwise, or if
// response is nil, the status is 502 Bad Gateway.
func gatewayStatus(response *http.Response) (code int, class string) {
	code = http.StatusBadGateway
	if response != nil && response.StatusCode >= http.StatusBadRequest && response.StatusCode <= 599 {
		code = response.StatusCode
	}
	if code < http.StatusInternalServerError {
		return code, "Client Error"
	}
	return code, "Server Error"
}

// logAtLevel dispatches a single log entry to l at the given level.
// It uses the appropriate method of the slogger.Logger based on the provided slogger.Level.
//
// Parameters:
//   - `l`: The slogger.Logger instance to which the log entry will be dispatched.
//   - `lvl`: The slogger.Level indicating the severity of the log entry (e.g., ErrorLevel, WarnLevel, InfoLevel, DebugLevel, TraceLevel).
//   - `msg`: The message string to be logged.
//   - `f`: A slogger.Field containing additional structured data to be included in the log entry.
//
// The function uses a switch statement to determine which logging method to call on the logger based on the provided level.
// If the level does not match any of the defined levels (ErrorLevel, WarnLevel, InfoLevel, DebugLevel), it defaults to using Trace.
func logAtLevel(l *slogger.Logger, lvl slogger.Level, msg string, f slogger.Field) {
	switch lvl {
	case slogger.ErrorLevel:
		l.Error(msg, f)
	case slogger.WarnLevel:
		l.Warn(msg, f)
	case slogger.InfoLevel:
		l.Info(msg, f)
	case slogger.DebugLevel:
		l.Debug(msg, f)
	default:
		l.Trace(msg, f)
	}
}

// logFieldsAtLevel dispatches a log entry with multiple structured fields at the given level.
func logFieldsAtLevel(l *slogger.Logger, lvl slogger.Level, msg string, fields []slogger.Field) {
	switch lvl {
	case slogger.ErrorLevel:
		l.Error(msg, fields...)
	case slogger.WarnLevel:
		l.Warn(msg, fields...)
	case slogger.InfoLevel:
		l.Info(msg, fields...)
	case slogger.DebugLevel:
		l.Debug(msg, fields...)
	default:
		l.Trace(msg, fields...)
	}
}

// slogAtLevel dispatches a single log entry to l at the given level without any structured fields.
// It uses the appropriate method of the slogger.Logger based on the provided slogger.Level.
//
// Parameters:
//   - `l`: The slogger.Logger instance to which the log entry will be dispatched.
//   - `lvl`: The slogger.Level indicating the severity of the log entry (e.g., ErrorLevel, WarnLevel, InfoLevel, DebugLevel).
//   - `msg`: The message string to be logged.
//
// The function uses a switch statement to determine which logging method to call on the logger based on the provided level.
// If the level does not match any of the defined levels (ErrorLevel, WarnLevel, InfoLevel, DebugLevel), it defaults to using Trace.
func slogAtLevel(l *slogger.Logger, lvl slogger.Level, msg string) {
	switch lvl {
	case slogger.ErrorLevel:
		l.Error(msg)
	case slogger.WarnLevel:
		l.Warn(msg)
	case slogger.InfoLevel:
		l.Info(msg)
	case slogger.DebugLevel:
		l.Debug(msg)
	default:
		l.Trace(msg)
	}
}

// dumpJSON creates a seekable in-process [sysx.Resource] backed by a
// temporary file from an already-serialized JSON payload. It is the shared
// core used by both [wrapper.Dump] and [wrapper.DumpTo], so the
// [sysx.NewResource] call site exists in exactly one place.
func dumpJSON(payload []byte) (*sysx.Resource, error) {
	return sysx.NewResource().
		WithName("w_snapshot.json").
		WithTempPattern("w_snapshot-*.json").
		WithContentType(sysx.MimeJSON).
		FromTempFile(func(w io.Writer) error {
			_, err := w.Write(payload)
			return err
		})
}

// dumpMarkdown creates a seekable in-process [sysx.Resource] backed by a
// temporary file from an already-serialized Markdown payload.
func dumpMarkdown(payload []byte) (*sysx.Resource, error) {
	return sysx.NewResource().
		WithName("w_snapshot.md").
		WithTempPattern("w_snapshot-*.md").
		WithContentType(sysx.MimeText).
		FromTempFile(func(w io.Writer) error {
			_, err := w.Write(payload)
			return err
		})
}

// dumpHTML creates a seekable in-process [sysx.Resource] backed by a
// temporary file from an already-serialized HTML payload.
func dumpHTML(payload []byte) (*sysx.Resource, error) {
	return sysx.NewResource().
		WithName("w_snapshot.html").
		WithTempPattern("w_snapshot-*.html").
		WithContentType(sysx.MimeHTML).
		FromTempFile(func(w io.Writer) error {
			_, err := w.Write(payload)
			return err
		})
}

// dumpAny creates a seekable in-process [sysx.Resource] backed by a
// temporary file from a generic Go value. The value is first converted to a
// string using [conv.String].
func dumpAny(payload any) (*sysx.Resource, error) {
	var body string
	body, err := conv.String(safeCastValue(payload))
	if err != nil {
		return nil, err
	}
	return sysx.NewResource().
		WithName("w_snapshot_body.txt").
		WithTempPattern("w_snapshot_body-*.txt").
		WithContentType(sysx.MimeText).
		FromTempFile(func(w io.Writer) error {
			_, err := w.Write([]byte(body))
			return err
		})
}

// escapeMarkdownPipe escapes characters that would break Markdown
// table rendering (pipe characters and newlines).
func escapeMarkdownPipe(s string) string {
	if s == "" {
		return s
	}
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// parseStackFrame parses a fully-qualified Go function name into a display name,
// the bare function/method name used as a call label, and whether it is a runtime frame.
//
// It handles package names, receiver types, and method names, including special cases for runtime functions.
//
// Examples:
//
//	"github.com/polarixa/replify/pkg/strutil.(*StringWeaver).Append" → displayName: "strutil.StringWeaver.Append", callLabel: "Append", isRuntime: false
//	"runtime.main" → displayName: "runtime", callLabel: "main", isRuntime: true
//	"net/http.(*Server).Serve" → displayName: "http.Server.Serve", callLabel: "Serve", isRuntime: false
func parseStackFrame(fullName string) (displayName, callLabel string, isRuntime bool) {
	i := strings.LastIndex(fullName, "/")
	short := fullName[i+1:]

	// Special case for runtime package functions
	if after, ok := strings.CutPrefix(short, "runtime."); ok {
		return "runtime", after, true
	}

	before, after, ok := strings.Cut(short, ".")
	if !ok {
		return short, short, false
	}
	pkg := before
	rest := after

	// Receiver method: "(*Type).Method" or "(Type).Method"
	if strings.HasPrefix(rest, "(") {
		closeIdx := strings.Index(rest, ")")
		if closeIdx > 0 {
			typePart := strings.TrimPrefix(rest[1:closeIdx], "*")
			if closeIdx+2 < len(rest) {
				method := rest[closeIdx+2:]
				return typePart + "." + method, method, false
			}
			return typePart, typePart, false
		}
	}

	return pkg + "." + rest, rest, false
}

// parseStackFrameParticipants parses the stack frame lines and extracts the unique participants for the sequence diagram.
// It returns a slice of [sequenceParticipant] structs representing the participants in the call chain.
//
// The function skips frames that are part of the runtime epilogue, as they do not provide meaningful diagnostic information.
// It also ensures that each participant is unique by using a map to track seen display names.
func parseStackFrameParticipants(lines []string) []sequenceParticipant {
	var participants []sequenceParticipant
	seen := make(map[string]bool)

	if len(lines) == 0 {
		return participants
	}

	// Skip frames that are part of the runtime epilogue,
	// as they do not provide meaningful diagnostic information.
	skipFrames := []string{
		"runtime.goexit",
		"runtime.mstart",
	}

	for _, line := range lines {
		spaceIdx := strings.LastIndex(line, " ")
		funcFull := strings.TrimSpace(line)
		location := ""
		if spaceIdx > 0 {
			funcFull = strings.TrimSpace(line[:spaceIdx])
			raw := strings.TrimSpace(line[spaceIdx+1:])
			// Shorten the absolute path to just "file.go:line"
			if slashIdx := strings.LastIndex(raw, "/"); slashIdx >= 0 {
				location = raw[slashIdx+1:]
			} else {
				location = raw
			}
		}
		skip := false

		// Skip frames that are part of the runtime epilogue,
		// as they do not provide meaningful diagnostic information.
		for _, frame := range skipFrames {
			if strings.Contains(funcFull, frame) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}

		// Parse the function name to extract the display name and call label for the sequence diagram.
		displayName, callLabel, isRuntime := parseStackFrame(funcFull)
		if isRuntime {
			displayName = "runtime"
		}
		if seen[displayName] {
			continue
		}
		seen[displayName] = true

		participants = append(participants, sequenceParticipant{
			displayName: displayName,
			callLabel:   callLabel,
			isRuntime:   isRuntime,
			location:    location,
		})
	}

	return participants
}

// castString attempts to convert a string value into a JSON-compatible representation.
// If the string is a valid JSON string, it returns a json.RawMessage containing the compacted JSON.
// If the string is not valid JSON, it returns the original string value.
//
// Parameters:
//   - value: The input string to be cast.
//
// Returns:
//   - as: The resulting value, which may be a json.RawMessage or the original string.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castString(value *string) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "string")
	if value == nil || strutil.IsEmpty(*value) {
		return value, w.OK()
	}

	// try to sanitize the string value for JSON parsing
	sanitizeValue, err := encoding.NormalizeJSON(*value)
	if err != nil {
		if strutil.IsEmpty(sanitizeValue) {
			return value, w.
				WithHeader(BadRequest).
				WithErrorAck(err).
				WithMessage("failed to sanitize string value for JSON parsing")
		}
	}

	// if the sanitized value is a valid JSON string, return it as json.RawMessage
	if encoding.IsValidJSONString(sanitizeValue) {
		val := json.RawMessage(encoding.CompactJSON([]byte(sanitizeValue)))
		as = val
		return as, w.OK()
	}

	as = sanitizeValue
	return as, w.OK()
}

// castBytes attempts to convert a byte slice into a JSON-compatible representation.
// If the byte slice is a valid JSON byte slice, it returns a json.RawMessage containing the compacted JSON.
// If the byte slice is not valid JSON, it returns the original byte slice.
//
// Parameters:
//   - value: A pointer to the input byte slice to be cast.
//
// Returns:
//   - as: The resulting value, which may be a json.RawMessage or the original byte slice.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castBytes(value *[]byte) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "[]byte")
	if value == nil || len(*value) == 0 {
		return value, w.OK()
	}

	sanitizeValue := value

	// if the sanitized value is a valid JSON byte slice, return it as json.RawMessage
	if encoding.IsValidJSON(*sanitizeValue) {
		as = json.RawMessage(encoding.CompactJSON(*sanitizeValue))
		return as, w.OK()
	}
	as = string(*sanitizeValue)
	return as, w.OK()
}

// castBool attempts to convert a boolean pointer into a JSON-compatible representation.
// If the boolean pointer is nil, it returns nil. Otherwise, it returns the dereferenced boolean value.
//
// Parameters:
//   - value: A pointer to the input boolean value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a boolean or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castBool(value *bool) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "bool")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castInt attempts to convert an integer pointer into a JSON-compatible representation.
// If the integer pointer is nil, it returns nil. Otherwise, it returns the dereferenced integer value.
//
// Parameters:
//   - value: A pointer to the input integer value to be cast.
//
// Returns:
//   - as: The resulting value, which may be an integer or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castInt(value *int) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "int")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castInt8 attempts to convert an int8 pointer into a JSON-compatible representation.
// If the int8 pointer is nil, it returns nil. Otherwise, it returns the dereferenced int8 value.
//
// Parameters:
//   - value: A pointer to the input int8 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be an int8 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castInt8(value *int8) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "int8")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castInt16 attempts to convert an int16 pointer into a JSON-compatible representation.
// If the int16 pointer is nil, it returns nil. Otherwise, it returns the dereferenced int16 value.
//
// Parameters:
//   - value: A pointer to the input int16 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be an int16 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castInt16(value *int16) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "int16")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castInt32 attempts to convert an int32 pointer into a JSON-compatible representation.
// If the int32 pointer is nil, it returns nil. Otherwise, it returns the dereferenced int32 value.
//
// Parameters:
//   - value: A pointer to the input int32 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be an int32 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castInt32(value *int32) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "int32")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castInt64 attempts to convert an int64 pointer into a JSON-compatible representation.
// If the int64 pointer is nil, it returns nil. Otherwise, it returns the dereferenced int64 value.
//
// Parameters:
//   - value: A pointer to the input int64 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be an int64 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castInt64(value *int64) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "int64")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castUint attempts to convert a uint pointer into a JSON-compatible representation.
// If the uint pointer is nil, it returns nil. Otherwise, it returns the dereferenced uint value.
//
// Parameters:
//   - value: A pointer to the input uint value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a uint or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castUint(value *uint) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "uint")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castUint8 attempts to convert a uint8 pointer into a JSON-compatible representation.
// If the uint8 pointer is nil, it returns nil. Otherwise, it returns the dereferenced uint8 value.
//
// Parameters:
//   - value: A pointer to the input uint8 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a uint8 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castUint8(value *uint8) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "uint8")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castUint16 attempts to convert a uint16 pointer into a JSON-compatible representation.
// If the uint16 pointer is nil, it returns nil. Otherwise, it returns the dereferenced uint16 value.
//
// Parameters:
//   - value: A pointer to the input uint16 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a uint16 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castUint16(value *uint16) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "uint16")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castUint32 attempts to convert a uint32 pointer into a JSON-compatible representation.
// If the uint32 pointer is nil, it returns nil. Otherwise, it returns the dereferenced uint32 value.
//
// Parameters:
//   - value: A pointer to the input uint32 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a uint32 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castUint32(value *uint32) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "uint32")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castUint64 attempts to convert a uint64 pointer into a JSON-compatible representation.
// If the uint64 pointer is nil, it returns nil. Otherwise, it returns the dereferenced uint64 value.
//
// Parameters:
//   - value: A pointer to the input uint64 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a uint64 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castUint64(value *uint64) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "uint64")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castFloat32 attempts to convert a float32 pointer into a JSON-compatible representation.
// If the float32 pointer is nil, it returns nil. Otherwise, it returns the dereferenced float32 value.
//
// Parameters:
//   - value: A pointer to the input float32 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a float32 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castFloat32(value *float32) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "float32")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castFloat64 attempts to convert a float64 pointer into a JSON-compatible representation.
// If the float64 pointer is nil, it returns nil. Otherwise, it returns the dereferenced float64 value.
//
// Parameters:
//   - value: A pointer to the input float64 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a float64 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castFloat64(value *float64) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "float64")
	if value == nil {
		return value, w.OK()
	}
	as = *value
	return as, w.OK()
}

// castComplex64 attempts to convert a complex64 pointer into a JSON-compatible representation.
// If the complex64 pointer is nil, it returns nil. Otherwise, it converts the complex64 value to a string representation.
//
// Parameters:
//   - value: A pointer to the input complex64 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the complex64 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castComplex64(value *complex64) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "complex64")
	if value == nil {
		return value, w.OK()
	}
	val, err := conv.String(*value)
	if err != nil {
		return nil, w.
			WithHeader(BadRequest).
			WithErrorAck(err).
			WithMessage("failed to convert complex64 to string")
	}
	as = val
	return as, w.OK()
}

// castComplex128 attempts to convert a complex128 pointer into a JSON-compatible representation.
// If the complex128 pointer is nil, it returns nil. Otherwise, it converts the complex128 value to a string representation.
//
// Parameters:
//   - value: A pointer to the input complex128 value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the complex128 or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castComplex128(value *complex128) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "complex128")
	if value == nil {
		return value, w.OK()
	}
	val, err := conv.String(*value)
	if err != nil {
		return nil, w.
			WithHeader(BadRequest).
			WithErrorAck(err).
			WithMessage("failed to convert complex128 to string")
	}
	as = val
	return as, w.OK()
}

// castTime attempts to convert a time.Time pointer into a JSON-compatible representation.
// If the time.Time pointer is nil, it returns nil. Otherwise, it formats the time value as an RFC3339Nano string.
//
// Parameters:
//   - value: A pointer to the input time.Time value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a formatted string representation of the time.Time or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castTime(value *time.Time) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "time.Time")
	if value == nil {
		return value, w.OK()
	}
	as = value.Format(time.RFC3339Nano)
	return as, w.OK()
}

// castDuration attempts to convert a time.Duration pointer into a JSON-compatible representation.
// If the time.Duration pointer is nil, it returns nil. Otherwise, it converts the duration to its string representation.
//
// Parameters:
//   - value: A pointer to the input time.Duration value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the time.Duration or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castDuration(value *time.Duration) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "time.Duration")
	if value == nil {
		return value, w.OK()
	}
	as = value.String()
	return as, w.OK()
}

// castError attempts to convert an error value into a JSON-compatible representation.
// If the error value is nil, it returns nil. Otherwise, it returns the error message as a string.
//
// Parameters:
//   - value: The input error value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the error or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castError(value error) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "error")
	if value == nil {
		return value, w.OK()
	}
	as = value.Error()
	return as, w.OK()
}

// castFmtStringer attempts to convert a fmt.Stringer pointer into a JSON-compatible representation.
// If the fmt.Stringer pointer is nil, it returns nil. Otherwise, it calls the String() method and returns the result.
//
// Parameters:
//   - value: A pointer to the input fmt.Stringer value to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the fmt.Stringer or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castFmtStringer(value *fmt.Stringer) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "fmt.Stringer")
	if value == nil {
		return value, w.OK()
	}
	as = (*value).String()
	return as, w.OK()
}

// castRunes attempts to convert a slice of runes into a JSON-compatible representation.
// If the slice of runes is nil or empty, it returns nil. Otherwise, it converts the slice of runes to a string.
//
// Parameters:
//   - value: A pointer to the input slice of runes to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the slice of runes or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castRunes(value *[]rune) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "[]rune")
	if value == nil || len(*value) == 0 {
		return value, w.OK()
	}

	as = string(*value)
	return as, w.OK()
}

// castJSONRawMessage attempts to convert a json.RawMessage pointer into a JSON-compatible representation.
// If the json.RawMessage pointer is nil or empty, it returns nil. Otherwise, it converts the json.RawMessage to a string.
//
// Parameters:
//   - value: A pointer to the input json.RawMessage to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the json.RawMessage or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castJSONRawMessage(value *json.RawMessage) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "json.RawMessage")
	if value == nil || len(*value) == 0 {
		return value, w.OK()
	}

	as = string(*value)
	return as, w.OK()
}

// castJSONMarshaler attempts to convert a json.Marshaler pointer into a JSON-compatible representation.
// If the json.Marshaler pointer is nil, it returns nil. Otherwise, it calls the MarshalJSON() method and returns the result as a string.
//
// Parameters:
//   - value: A pointer to the input json.Marshaler to be cast.
//
// Returns:
//   - as: The resulting value, which may be a string representation of the json.Marshaler or nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castJSONMarshaler(value *json.Marshaler) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "json.Marshaler")
	if value == nil {
		return value, w.OK()
	}

	bytes, err := (*value).MarshalJSON()
	if err != nil {
		return nil, w.
			WithHeader(BadRequest).
			WithErrorAck(err).
			WithMessagef("MarshalJSON() failed for value of type %T", *value)
	}

	as = string(bytes)
	return as, w.OK()
}

// castJSONNumber attempts to convert a [json.Number] pointer into a JSON-compatible representation.
// It converts the [json.Number] to a [json.RawMessage] to preserve the exact string representation
// without precision loss (e.g., for large integers like Snowflake IDs) and to prevent
// [json.Marshal] from wrapping it in quotes (which would happen if cast to a standard Go string).
//
// Parameters:
//   - value: A pointer to the input [json.Number] to be cast.
//
// Returns:
//   - as: The resulting value, which is a [json.RawMessage] representation of the [json.Number], or nil if the input is nil.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castJSONNumber(value *json.Number) (as any, w *wrapper) {
	w = New().Processing().WithDebuggingKV("type", "json.Number")
	if value == nil {
		return value, w.OK()
	}

	// Use [json.RawMessage] to ensure the number is serialized exactly as it was parsed.
	// This avoids float64 precision loss for large integers and prevents [json.Marshal]
	// from incorrectly wrapping the value in quotes "".
	as = json.RawMessage(value.String())
	return as, w.OK()
}

// castValueBase attempts to convert a generic Go value into a JSON-compatible
// representation by dispatching on its concrete type. It handles strings,
// byte slices, runes, booleans, integers, floats, complex numbers, time
// values, errors, and JSON-related types.
//
// It is the shared dispatch table used by castValue and castValueSupervised;
// callers are responsible for handling the case where the value's type is
// not recognized (matched == false).
//
// Parameters:
//   - value: The input value of any type to be cast.
//
// Returns:
//   - as: The resulting value, when matched is true.
//   - w: A pointer to a wrapper instance indicating the status of the operation, when matched is true.
//   - matched: Whether value's type was recognized and handled.
func castValueBase(value any) (as any, w *wrapper, matched bool) {
	switch v := value.(type) {
	case string:
		as, w = castString(&v)
	case *string:
		as, w = castString(v)
	case []byte:
		as, w = castBytes(&v)
	case *[]byte:
		as, w = castBytes(v)
	case []rune:
		as, w = castRunes(&v)
	case *[]rune:
		as, w = castRunes(v)
	case bool:
		as, w = castBool(&v)
	case *bool:
		as, w = castBool(v)
	case int:
		as, w = castInt(&v)
	case *int:
		as, w = castInt(v)
	case int8:
		as, w = castInt8(&v)
	case *int8:
		as, w = castInt8(v)
	case int16:
		as, w = castInt16(&v)
	case *int16:
		as, w = castInt16(v)
	case int32:
		as, w = castInt32(&v)
	case *int32:
		as, w = castInt32(v)
	case int64:
		as, w = castInt64(&v)
	case *int64:
		as, w = castInt64(v)
	case uint:
		as, w = castUint(&v)
	case *uint:
		as, w = castUint(v)
	case uint8:
		as, w = castUint8(&v)
	case *uint8:
		as, w = castUint8(v)
	case uint16:
		as, w = castUint16(&v)
	case *uint16:
		as, w = castUint16(v)
	case uint32:
		as, w = castUint32(&v)
	case *uint32:
		as, w = castUint32(v)
	case uint64:
		as, w = castUint64(&v)
	case *uint64:
		as, w = castUint64(v)
	case float32:
		as, w = castFloat32(&v)
	case *float32:
		as, w = castFloat32(v)
	case float64:
		as, w = castFloat64(&v)
	case *float64:
		as, w = castFloat64(v)
	case complex64:
		as, w = castComplex64(&v)
	case *complex64:
		as, w = castComplex64(v)
	case complex128:
		as, w = castComplex128(&v)
	case *complex128:
		as, w = castComplex128(v)
	case time.Time:
		as, w = castTime(&v)
	case *time.Time:
		as, w = castTime(v)
	case time.Duration:
		as, w = castDuration(&v)
	case *time.Duration:
		as, w = castDuration(v)
	case error:
		as, w = castError(v)
	case json.Number:
		as, w = castJSONNumber(&v)
	case *json.Number:
		as, w = castJSONNumber(v)
	case fmt.Stringer:
		as, w = castFmtStringer(&v)
	case *fmt.Stringer:
		as, w = castFmtStringer(v)
	case json.RawMessage:
		as, w = castJSONRawMessage(&v)
	case *json.RawMessage:
		as, w = castJSONRawMessage(v)
	case json.Marshaler:
		as, w = castJSONMarshaler(&v)
	case *json.Marshaler:
		as, w = castJSONMarshaler(v)
	default:
		return nil, nil, false
	}
	return as, w, true
}

// castValue attempts to convert a generic Go value into a JSON-compatible representation.
// It handles various types, including strings, byte slices, runes, booleans, integers, floats, complex numbers, time values, errors, and JSON-related types.
// If the value is not one of the recognized types, it attempts to marshal it into JSON.
//
// Parameters:
//   - value: The input value of any type to be cast.
//
// Returns:
//   - as: The resulting value, which may be a JSON-compatible representation or the original value.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castValue(value any) (as any, w *wrapper) {
	if as, w, matched := castValueBase(value); matched {
		return as, w
	}

	w = New().Processing()
	jsonVal, err := encoding.JSONE(value)
	if err != nil {
		return nil, w.
			WithHeader(BadRequest).
			WithErrorAck(err).
			WithMessagef("cannot marshal value of type %T to JSON", value)
	}
	return jsonVal, w.OK()
}

// safeCastValue attempts to convert a generic Go value into a JSON-compatible representation, similar to CastValue.
// It returns only the resulting value, ignoring any wrapper information about the operation's status.
//
// Parameters:
//   - value: The input value of any type to be cast.
//
// Returns:
//   - as: The resulting value, which may be a JSON-compatible representation or the original value.
func safeCastValue(value any) (as any) {
	as, _ = castValue(value)
	return as
}

// castValueSupervised attempts to convert a generic Go value into a JSON-compatible representation, similar to CastValue.
// It returns both the resulting value and a wrapper instance indicating the status of the operation.
//
// Parameters:
//   - value: The input value of any type to be cast.
//
// Returns:
//   - as: The resulting value, which may be a JSON-compatible representation or the original value.
//   - w: A pointer to a wrapper instance indicating the status of the operation.
func castValueSupervised(value any) (as any, w *wrapper) {
	if as, w, matched := castValueBase(value); matched {
		return as, w
	}

	return value, New().Processing().OK()
}

// safeCastValueSupervised attempts to convert a generic Go value into a JSON-compatible representation, similar to CastValueSupervised.
// It returns only the resulting value, ignoring any wrapper information about the operation's status.
//
// Parameters:
//   - value: The input value of any type to be cast.
//
// Returns:
//   - as: The resulting value, which may be a JSON-compatible representation or the original value.
func safeCastValueSupervised(value any) (as any) {
	as, _ = castValueSupervised(value)
	return as
}

// IsSafeFilename checks if the provided filename is safe for use in HTTP headers.
// It returns false if the filename is empty or contains any unsafe characters (CR, LF, or null bytes).
// If the filename is safe, it returns true; otherwise, it returns false along with an error describing the issue.
func IsSafeFilename(filename string) (bool, error) {
	if strutil.IsEmpty(filename) {
		return false, NewError("filename is empty")
	}
	for i, c := range filename {
		if c == '\r' || c == '\n' || c == 0 {
			return false, NewErrorf("filename contains unsafe character at byte position %d", i)
		}
	}
	return true, nil
}

// assembleContentDisposition returns a safe Content-Disposition attachment header value.
// Filenames with CR, LF, or null bytes are rejected to prevent header injection.
// All other characters are properly encoded by the mime package (RFC 5987 for non-ASCII).
func assembleContentDisposition(filename string) (string, error) {
	_, err := IsSafeFilename(filename)
	if err != nil {
		return "", err
	}
	return mime.FormatMediaType("attachment", map[string]string{"filename": filename}), nil
}

// rootCause unwraps err as far as possible using the standard errors.Unwrap
// chain and returns the innermost error. It is used to resolve [issue.Message]
// to the original failure rather than whatever contextual wrapping was
// layered on top (e.g. `fmt.Errorf("query user: %w", sql.ErrNoRows)` resolves
// to sql.ErrNoRows).
//
// Because Replify's own wrapping types ([underlyingStack], [underlyingMessage])
// implement Unwrap(), this walk transparently supports both Replify-created
// errors and errors created with the standard fmt.Errorf("...: %w", err)
// convention — which also means errors.Is, errors.As, and errors.Unwrap all
// work correctly against any error chain built by this package.
func rootCause(err error) error {
	for {
		// A nested response is a boundary: its Error method applies its own
		// scrubber, which unwrapping it would bypass.
		if _, ok := err.(interface{ activeScrubber() *Scrubber }); ok {
			return err
		}
		next := errors.Unwrap(err)
		if next == nil {
			return err
		}
		err = next
	}
}

// shortenFile trims an absolute source path down to its last two path
// segments (e.g. ".../service/user_service.go" -> "service/user_service.go").
// Keeping one directory of context (rather than the bare filename) avoids
// collapsing distinct call sites that happen to share a filename in
// different packages (e.g. multiple "utilities.go" files) into a single
// fingerprint bucket.
func shortenFile(file string) string {
	if strutil.IsEmpty(file) {
		return "unknown"
	}
	idx := strings.LastIndex(file, "/")
	if idx < 0 {
		return file
	}
	idx2 := strings.LastIndex(file[:idx], "/")
	if idx2 < 0 {
		return file
	}
	return file[idx2+1:]
}

// errorOrigin extracts the (function, file, line) triple used to build a
// fingerprint from err's own embedded stack trace, when err was created via a
// stack-capturing constructor. It only inspects the top-level error (not the
// full unwrap chain) because the outermost stack-aware wrapper is always the
// one closest to the actual failure site in this package's error API.
//
// Returns ("unknown", "unknown", 0) when err carries no embedded stack (e.g.
// a bare third-party error, or one created with [AppendError]/[AppendErrorf]).
// In that case [NewFingerprint] still produces a stable, useful grouping key
// from the error's kind alone.
func errorOrigin(err error) (function, file string, line int) {
	if st, ok := err.(stackTracer); ok {
		if trace := st.StackTrace(); len(trace) > 0 {
			f := trace[0]
			displayName, _, isRuntime := parseStackFrame(f.name())
			if isRuntime {
				displayName = "runtime"
			}
			return displayName, shortenFile(f.file()), f.line()
		}
	}
	return "unknown", "unknown", 0
}

// panicOrigin walks the goroutine's call stack, captured at the point of a
// recovered panic, looking for the frame immediately following
// runtime.gopanic — i.e. the actual function whose panic() call triggered
// the recovery.
//
// This is more robust than skipping a fixed number of frames: Go keeps the
// panicking function's frames on the stack until every deferred call along
// the way returns, so a recover() handler (however many internal helper
// calls deep it lives) can always walk back through its own frames, through
// runtime.gopanic, and land on the original call site. Fixed frame-skip
// counts break the moment an extra helper function is added between recover()
// and this call; scanning for runtime.gopanic does not.
//
// Returns ("unknown", "unknown", 0) if no panic frame is found, which only
// happens when this function is (incorrectly) called outside of an active
// panic/recover.
func panicOrigin() (function, file string, line int) {
	const maxDepth = 64
	pcs := make([]uintptr, maxDepth)
	n := runtime.Callers(0, pcs)
	if n == 0 {
		return "unknown", "unknown", 0
	}
	frames := runtime.CallersFrames(pcs[:n])
	seenPanic := false
	for {
		f, more := frames.Next()
		switch {
		case strings.HasPrefix(f.Function, "runtime.gopanic"):
			seenPanic = true
		case seenPanic && !strings.HasPrefix(f.Function, "runtime."):
			displayName, _, isRuntime := parseStackFrame(f.Function)
			if isRuntime {
				displayName = "runtime"
			}
			return displayName, shortenFile(f.File), f.Line
		}
		if !more {
			break
		}
	}
	return "unknown", "unknown", 0
}

// resolveURL resolves a relative URL against the base URL derived from an
// [http.Request]. Useful for generating absolute URLs in HATEOAS links.
//
// It determines scheme and host from the request, honoring X-Forwarded-Proto
// and X-Forwarded-Host when present (reverse proxy environments). When either
// header carries a comma-separated chain (multiple proxies), the first value
// is used, per convention.
//
// SECURITY: X-Forwarded-* headers are attacker-controlled unless your
// reverse proxy is configured to overwrite (not append to) them before
// forwarding. Only call this on requests that pass through a trusted proxy;
// otherwise an attacker can poison generated links (e.g. via a crafted Host
// header used for cache poisoning or phishing links).
//
// Parameters:
//   - r: The [http.Request] to extract base URL from
//   - relativePath: The relative path to resolve
//
// Returns:
//   - The resolved absolute URL string, or relativePath unchanged if r is
//     nil or relativePath is empty.
func resolveURL(r *http.Request, relativePath string) string {
	if r == nil || strutil.IsEmpty(relativePath) {
		return relativePath
	}

	u := &url.URL{
		Scheme: resolveScheme(r),
		Host:   resolveHost(r),
	}

	if !strings.HasPrefix(relativePath, "/") {
		relativePath = fmt.Sprintf("/%s", relativePath)
	}

	// Split off query/fragment so path segments aren't mangled, and let
	// url.URL handle correct escaping/joining.
	rel, err := url.Parse(relativePath)
	if err != nil {
		return fmt.Sprintf("%s://%s%s", u.Scheme, u.Host, relativePath)
	}

	return u.ResolveReference(rel).String()
}

// resolveScheme determines the scheme (http or https) for the given request,
// honoring the X-Forwarded-Proto header if present.
//
// Parameters:
//   - r: The [http.Request] to extract scheme from
//
// Returns:
//   - The scheme as a string ("http" or "https").
func resolveScheme(r *http.Request) string {
	key := HeaderXForwardedProto.String()
	if proto := firstForwardedValue(r.Header.Get(key)); strutil.IsNotEmpty(proto) {
		return proto
	}
	if r.TLS != nil {
		return "https"
	}
	return "http"
}

// resolveHost determines the host for the given request, honoring the
// X-Forwarded-Host header if present.
//
// Parameters:
//   - r: The [http.Request] to extract host from
//
// Returns:
//   - The host as a string.
func resolveHost(r *http.Request) string {
	key := HeaderXForwardedHost.String()
	if host := firstForwardedValue(r.Header.Get(key)); strutil.IsNotEmpty(host) {
		return host
	}
	return r.Host
}

// firstForwardedValue returns the first comma-separated value in a
// X-Forwarded-* header, trimmed of surrounding whitespace.
//
// Parameters:
//   - v: The header value to parse
//
// Returns:
//   - The first comma-separated value, trimmed of whitespace.
func firstForwardedValue(v string) string {
	if strutil.IsEmpty(v) {
		return ""
	}
	if i := strings.IndexByte(v, ','); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// canonicalJSON ensures that the JSON structure is consistently formatted,
// which is useful for tasks like generating signatures or comparing JSON content.
//
// Parameters:
//   - data: The JSON byte slice to canonicalize.
//
// Returns:
//   - The canonicalized JSON byte slice.
//   - A [wrapper] indicating the success or failure of the operation.
func canonicalJSON(data []byte) ([]byte, *wrapper) {
	var generic any
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // UseNumber ensures that numbers are decoded as json.Number instead of float64, preserving precision.
	if err := dec.Decode(&generic); err != nil {
		return nil, New().
			InternalServerError().
			WithErrorAck(err).
			WithMessage("cannot canonicalize JSON while decoding")
	}
	b, err := json.Marshal(generic)
	if err != nil {
		return nil, New().
			InternalServerError().
			WithErrorAck(err).
			WithMessage("cannot canonicalize JSON while marshaling")
	}
	return b, New().OK()
}

// buildSignaturePayload constructs the canonical byte slice to be signed by HMAC.
// It concatenates the body, timestamp (if present), and sorted headers (if present)
// to ensure cryptographic binding and prevent tampering of metadata.
//
// Only the signing timestamp is bound. The optional signature expiry
// ([signature.WithTimeDuration]) is deliberately not part of the payload; it is
// enforced by the verifier after the signature has been verified.
//
// Parameters:
//   - body: The request body as a byte slice.
//   - timestamp: The timestamp to include in the signature payload.
//   - headers: A map of headers to include in the signature payload.
//   - nonce: The single-use nonce to sign (replay protection). When empty nothing is appended, so the
//     payload is byte-identical to the format used before nonces existed.
//
// Returns:
//   - The constructed signature payload as a byte slice.
//
// Example:
//
//	payload := buildSignaturePayload([]byte("body"), 1234567890, map[string]string{"Header": "Value"}, "")
func buildSignaturePayload(body []byte, timestamp int64, headers map[string]string, nonce string) []byte {
	sw := strchain.New()
	sw.AppendBytes(body)

	// Append the timestamp to the signature payload if it is greater than zero.
	if timestamp > 0 {
		sw.AppendF("||ts:%d", timestamp)
	}

	// Append the sorted headers to the signature payload if any headers are present.
	if len(headers) > 0 {
		keys := make([]string, 0, len(headers))
		for k := range headers {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			sw.AppendF("||h:%s:%s", k, headers[k])
		}
	}

	// Append the nonce last; omitted entirely when empty to keep the legacy format unchanged.
	if nonce != "" {
		sw.AppendF("||n:%s", nonce)
	}
	return sw.Bytes()
}

// fileETag returns a strong, quoted ETag derived from a file's size and modification time:
// "<size in hex>-<modtime in unix nanoseconds, hex>".
// sysx.FileETag returns the same format and must be changed with it.
func fileETag(size int64, modTime time.Time) string {
	return fmt.Sprintf("\"%x-%x\"", size, modTime.UnixNano())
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

// sseValidUTF8 returns s with every malformed UTF-8 sequence replaced by U+FFFD.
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

// sseUnsuccessful builds the failure wrapper for err, with the HTTP status that suits it:
// 400 for an invalid event, 415 when the writer cannot flush (it cannot carry an event stream),
// 406 when there is no wrapper to stream, 409 when an event is sent before the stream is open,
// 499 when the client went away (context canceled), 408 for a deadline, and 500 otherwise.
func sseUnsuccessful(msg string, err error) *wrapper {
	h := InternalServerError
	switch {
	case errors.Is(err, ErrSSEInvalidField):
		h = BadRequest
	case errors.Is(err, ErrSSEFlushUnsupported):
		h = UnsupportedMediaType
	case errors.Is(err, ErrSSENotStreamable):
		h = NotAcceptable
	case errors.Is(err, ErrSSENotOpen):
		h = Conflict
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

// isMarshaler reports whether encoding/json would call a method of t to encode a value of t.
func isMarshaler(t reflect.Type) bool {
	return t.Implements(jsonMarshalerType) || t.Implements(textMarshalerType)
}

// scrubKeyString renders a map key the way encoding/json would write it.
func scrubKeyString(k reflect.Value) string {
	switch k.Kind() {
	case reflect.String:
		return k.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(k.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return strconv.FormatUint(k.Uint(), 10)
	}
	return fmt.Sprint(k.Interface())
}

// marshalRecovered is json.Marshal that turns a panic in a user's marshaler into an error. The
// panic value is dropped on purpose: it may contain the data being scrubbed.
func marshalRecovered(v any) (b []byte, err error) {
	defer func() {
		if recover() != nil {
			b, err = nil, fmt.Errorf("replify: value could not be marshaled for scrubbing")
		}
	}()
	return json.Marshal(v)
}

// normalizeScrubKey lowercases k and drops the separators "_", "-" and space, so that api_key,
// api-key, apiKey and API KEY compare equal.
func normalizeScrubKey(k string) string {
	clean := true
	for i := 0; i < len(k); i++ {
		c := k[i]
		if c == '_' || c == '-' || c == ' ' || (c >= 'A' && c <= 'Z') || c >= 0x80 {
			clean = false
			break
		}
	}
	if clean {
		return k
	}
	var b strings.Builder
	b.Grow(len(k))
	for _, r := range k {
		switch r {
		case '_', '-', ' ':
		default:
			b.WriteString(strings.ToLower(string(r)))
		}
	}
	return b.String()
}
