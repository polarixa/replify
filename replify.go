package replify

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/polarixa/replify/pkg/coll"
	"github.com/polarixa/replify/pkg/common"
	"github.com/polarixa/replify/pkg/conv"
	"github.com/polarixa/replify/pkg/encoding"
	"github.com/polarixa/replify/pkg/fj"
	"github.com/polarixa/replify/pkg/hashy"
	"github.com/polarixa/replify/pkg/mapbuilder"
	"github.com/polarixa/replify/pkg/slogger"
	"github.com/polarixa/replify/pkg/strchain"
	"github.com/polarixa/replify/pkg/strutil"
	"github.com/polarixa/replify/pkg/translit"
)

// Available checks whether the [wrapper] instance is non-nil.
//
// This function ensures that the [wrapper] object exists and is not nil.
// It serves as a safety check to avoid null pointer dereferences when accessing the instance's fields or methods.
//
// Returns:
//   - A boolean value indicating whether the [wrapper] instance is non-nil:
//   - `true` if the [wrapper] instance is non-nil.
//   - `false` if the [wrapper] instance is nil.
func (w *wrapper) Available() bool {
	return w != nil
}

// Error returns the message of the underlying error as a string.
//
// It resolves the innermost cause (see [wrapper.Cause]) and returns its text, or
// an empty string when the [wrapper] is unavailable or carries no error. It does
// not return an error value; use [wrapper.Cause] when you need an `error`.
//
// Note: because this method has the signature `Error() string`, *wrapper
// satisfies the standard [error] interface. A non-nil *wrapper is therefore
// always a non-nil `error`, even when the response is successful. Do not assign
// a wrapper to an `error` variable to test for failure; call [wrapper.IsError]
// (or compare [wrapper.Error] to "") instead.
//
// With a [Scrubber] that covers [ScrubIssue] (the default), the text is scrubbed, because fmt calls
// this method to print a wrapper (%v, %s) and the text can hold a secret. [wrapper.Cause] returns the
// original error value, unscrubbed.
//
// Returns:
//   - The error message, or an empty string if no error is present.
func (w *wrapper) Error() string {
	if !w.Available() {
		return ""
	}
	cause := w.Cause()
	if cause == nil {
		return ""
	}
	msg := cause.Error()
	if sc := w.activeScrubber(); sc.has(ScrubIssue) {
		return sc.scrubText(msg)
	}
	return msg
}

// Cause traverses the error chain and returns the underlying cause of the error
// associated with the [wrapper] instance.
//
// This function checks if the error stored in the [wrapper] is itself another
// [wrapper] instance. If so, it recursively calls `Cause` on the inner error
// to find the ultimate cause. Otherwise, it returns the current error.
//
// Returns:
//   - The underlying cause of the error, which can be another error or the original error.
func (w *wrapper) Cause() error {
	// Return an untyped nil when there is no error so that callers
	// can rely on the standard `err != nil` check.
	if !w.Available() {
		return nil
	}
	w.autoAdjust() // ensure auto-adjustment of the error chain before retrieving the cause
	if w.errors == nil {
		return nil
	}

	// Traverse through wrapped errors.
	// We will use Unwrap() method to unwrap errors instead of checking for *wrapper explicitly.
	// This way, we can traverse to the innermost cause regardless of error type.
	visited := make(map[error]bool)
	cause := w.errors
	for cause != nil && !visited[cause] {
		visited[cause] = true
		// Prefer standard Go unwrapping (fmt.Errorf %w, errors.Join single chains, ...).
		next := errors.Unwrap(cause)
		if next == nil {
			// Fall back to the pkg/errors style Cause() for backward compatibility.
			c, ok := cause.(interface{ Cause() error })
			if !ok {
				break
			}
			next = c.Cause()
		}
		if next == nil || next == cause { // Keep the deepest non-nil cause; prevent self-reference
			break
		}
		cause = next
	}
	return cause
}

// Unwrap returns the error recorded on the [wrapper], so that errors.Is and
// errors.As can inspect the error chain of a response:
//
//	errors.Is(r, fs.ErrNotExist)
//
// It returns nil when no error is recorded. The error is not scrubbed; do not
// send its text to a client.
//
// Returns:
//   - The recorded error, or nil.
func (w *wrapper) Unwrap() error {
	if !w.Available() {
		return nil
	}
	return w.errors
}

// StatusCode retrieves the HTTP status code associated with the [wrapper] instance.
//
// This function returns the `statusCode` field of the [wrapper], which represents
// the HTTP status code for the response, indicating the outcome of the request.
//
// Returns:
//   - An integer representing the HTTP status code.
func (w *wrapper) StatusCode() int {
	if !w.Available() {
		return 0
	}
	if w.IsHeaderPresent() && w.statusCode <= 0 {
		w.statusCode = w.header.Code()
	}
	return w.statusCode
}

// StatusText returns a human-readable string representation of the HTTP status.
//
// This function combines the status code with its associated status text, which
// is retrieved using the `http.StatusText` function from the `net/http` package.
// The returned string follows the format "statusCode (statusText)".
//
// For example, if the status code is 200, the function will return "200 (OK)".
// If the status code is 404, it will return "404 (Not Found)".
//
// Returns:
//   - A string formatted as "statusCode (statusText)", where `statusCode` is the
//     numeric HTTP status code and `statusText` is the corresponding textual description.
func (w *wrapper) StatusText() string {
	code := w.StatusCode()
	return fmt.Sprintf("%d (%s)", code, http.StatusText(code))
}

// Message retrieves the message associated with the [wrapper] instance.
//
// This function returns the `message` field of the [wrapper], which typically
// provides additional context or a description of the operation's outcome.
//
// Returns:
//   - A string representing the message.
func (w *wrapper) Message() string {
	if !w.Available() {
		return ""
	}
	return w.message
}

// Total retrieves the total number of items associated with the [wrapper] instance.
//
// This function returns the `total` field of the [wrapper], which indicates
// the total number of items available, often used in paginated responses.
// When no total has been set, it returns 0; use [wrapper.IsTotalPresent] to
// tell an unset total apart from an explicit total of 0.
//
// Returns:
//   - An integer representing the total number of items (0 when unset).
func (w *wrapper) Total() int {
	if !w.Available() || w.total < 0 {
		return 0
	}
	return w.total
}

// Body retrieves the body data associated with the [wrapper] instance.
//
// This function returns the `data` field of the [wrapper], which contains
// the primary data payload of the response.
//
// Returns:
//   - The body data (of any type), or `nil` if no body data is present.
func (w *wrapper) Body() any {
	if !w.Available() {
		return nil
	}
	return w.data
}

// BodyString retrieves the body data as a string from the [wrapper] instance.
//
// This function checks if the [wrapper] instance is available and then attempts to convert the body data to a string.
// If the conversion is successful, it returns the string representation of the body data. If the conversion fails or if the [wrapper] instance is not available, it returns an empty string.
// This is useful for cases where the body data is expected to be a string or when a string representation of the body is needed for logging or debugging purposes.
//
// Returns:
//   - A string representation of the body data, or an empty string if the [wrapper] instance is not available or if the body data cannot be converted to a string.
func (w *wrapper) BodyString() string {
	if !w.Available() {
		return ""
	}
	d, err := conv.String(w.data) // conv.StringOrDefault(safeCastValueSupervised(w.data), "<empty>")
	if err != nil {
		slogger.Errorf("response body could not be converted to a string: %v", err)
		return ""
	}
	return d
}

// BodyBytes retrieves the body data as a byte slice from the [wrapper] instance.
//
// This function checks if the [wrapper] instance is available and then attempts to return the body data as a byte slice.
// If the body data is already a byte slice, it returns it directly. Otherwise, it converts the body data to a string and then to a byte slice.
// If the [wrapper] instance is not available, it returns `nil`.
//
// Returns:
//   - A byte slice representation of the body data, or `nil` if the [wrapper] instance is not available.
func (w *wrapper) BodyBytes() []byte {
	if !w.Available() {
		return nil
	}
	if b, ok := w.data.([]byte); ok {
		return b
	}
	return []byte(w.BodyString())
}

// BodyType returns the type of the body data in the [wrapper] instance as a string.
//
// This function checks if the [wrapper] instance is available and if the body data is present.
// If both conditions are met, it retrieves the type of the body data using reflection and returns it as a string.
//
// Returns:
//   - A string representing the type of the body data, or an empty string if the [wrapper] instance is not available or if the body data is not present.
func (w *wrapper) BodyType() string {
	if !w.Available() || !w.IsBodyPresent() {
		return ""
	}
	typename := reflect.TypeOf(w.data).String()
	return typename
}

// CompressSafe compresses the body data if it exceeds a specified threshold.
//
// This function checks if the [wrapper] instance is available and if the body data
// exceeds the specified threshold for compression. If the body data is larger than
// the threshold, it compresses the data using gzip and updates the body with the
// compressed data. It also adds debugging information about the compression process,
// including the original and compressed sizes.
// If the threshold is not specified or is less than or equal to zero, it defaults to 1024 bytes (1KB).
//
// Parameters:
//   - `threshold`: An integer representing the size threshold for compression.
//     If the body data size exceeds this threshold, it will be compressed.
//
// Returns:
//   - A pointer to the [wrapper] instance, allowing for method chaining.
//
// If the [wrapper] is not available, it returns the original instance without modifications.
// It also skips compression if the compressed data ends up being larger than or equal to the original size.
func (w *wrapper) CompressSafe(threshold int) *wrapper {
	if !w.Available() {
		return w
	}
	if threshold <= 0 {
		threshold = 1024 // 1KB threshold for compression
	}

	var originalSize int
	if s, ok := w.data.(string); ok {
		originalSize = len(s)
	} else if w.data != nil {
		originalSize = calculateSize(w.data)
	}

	// If the body data size is less than or equal to the threshold, return the original instance.
	if originalSize <= threshold {
		return w
	}

	// Compress the body data and update the instance with the compressed data.
	// If the compression fails, return the original instance without modifications.
	compressed := compress(w.data)
	if strutil.IsEmpty(compressed) {
		return w // compression failed, leave body unchanged
	}

	// "Safe" check: If the compressed size is not smaller than the original size,
	// compression is counterproductive (due to gzip headers + base64 overhead), so we skip it.
	if len(compressed) >= originalSize {
		return w
	}

	// Update the instance with the compressed data and debugging information.
	w.
		WithBody(compressed).
		WithDebuggingKV("compression", "gzip").
		WithDebuggingKV("original_size", originalSize).
		WithDebuggingKV("compressed_size", len(compressed))
	return w
}

// DecompressSafe decompresses the body data if it is compressed.
//
// This function checks if the [wrapper] instance is available and if the body data
// is compressed. If the body data is compressed, it decompresses the data using gzip
// and updates the instance with the decompressed data. It also adds debugging information
// about the decompression process, including the original and decompressed sizes.
// If the body data is not compressed, it returns the original instance without modifications.
//
// Returns:
//   - A pointer to the [wrapper] instance, allowing for method chaining.
//
// If the [wrapper] is not available, it returns the original instance without modifications.
func (w *wrapper) DecompressSafe() *wrapper {
	if !w.Available() {
		return w
	}
	if s, ok := w.data.(string); ok {
		decompressedData := decompress(s)

		// Check if data was actually compressed.
		// If decompress returns nil, it means 's' is just a regular string (not base64+gzip encoded).
		// Leave the body completely unchanged to avoid data corruption.
		if decompressedData == nil {
			return w
		}

		originalSize := len(s)

		// Calculate the true decompressed size depending on the underlying type
		// (handles strings, maps, slices, etc. seamlessly).
		var decompressedSize int
		if ds, ok := decompressedData.(string); ok {
			decompressedSize = len(ds)
		} else {
			decompressedSize = calculateSize(decompressedData)
		}

		// Update the instance with the decompressed data and debugging information.
		w.
			WithBody(decompressedData).
			WithDebuggingKV("decompression", "gzip").
			WithDebuggingKV("original_size", originalSize).
			WithDebuggingKV("decompressed_size", decompressedSize)
	}

	return w
}

// Stream retrieves a channel that streams the body data of the [wrapper] instance.
//
// This function checks if the body data is present and, if so, streams the data
// in chunks. It creates a buffered channel to hold the streamed data, allowing
// for asynchronous processing of the response body.
// If the body is not present, it returns an empty channel.
// The streaming is done in a separate goroutine to avoid blocking the main execution flow.
// Only the body is streamed, never the full response envelope. []byte and string
// bodies are streamed as-is; any other value is streamed as its JSON encoding.
// The body reference is read under the wrapper's read lock.
//
// Returns:
//   - A channel of byte slices that streams the body data.
//   - An empty channel if the body data is not present.
//
// This is useful for handling large responses in a memory-efficient manner,
// allowing the consumer to process each chunk as it becomes available.
// Note: The channel is closed automatically when the streaming is complete.
// If the body is not present, it returns an empty channel.
func (w *wrapper) Stream() <-chan []byte {
	ch := make(chan []byte, 1)
	if w == nil {
		close(ch)
		return ch
	}
	// Take a reference to the body under the read lock and release it
	// immediately; serialization and chunking happen outside the lock.
	w.mu.RLock()
	body := w.data
	w.mu.RUnlock()

	if common.IsEmptyValue(reflect.ValueOf(body)) {
		close(ch)
		return ch
	}
	go func() {
		defer close(ch)
		var raw []byte
		switch v := body.(type) {
		case []byte:
			raw = v
		case string:
			raw = []byte(v)
		default:
			b, err := encoding.MarshalJSON(v)
			if err != nil {
				return
			}
			raw = b
		}
		for _, c := range chunk(raw) {
			ch <- c
		}
	}()
	return ch
}

// Debugging retrieves the debugging information from the [wrapper] instance.
//
// This function checks if the [wrapper] instance is available (non-nil) before returning
// the value of the `debug` field. If the [wrapper] is not available, it returns an
// empty map to ensure safe usage.
//
// Returns:
//   - A `map[string]interface{}` containing the debugging information.
//   - An empty map if the [wrapper] instance is not available.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned map; the map itself is never cleared or reused.
func (w *wrapper) Debugging() map[string]any {
	if !w.Available() {
		return nil
	}
	return w.debug
}

// JSONDebugging retrieves the debugging information from the [wrapper] instance as a JSON string.
//
// This function checks if the [wrapper] instance is available (non-nil) before returning
// the value of the `debug` field as a JSON string. If the [wrapper] is not available, it returns an
// empty string to ensure safe usage.
//
// Returns:
//   - A `string` containing the debugging information as a JSON string.
//   - An empty string if the [wrapper] instance is not available.
func (w *wrapper) JSONDebugging() string {
	if !w.Available() {
		return ""
	}
	return jsonpass(w.debug)
}

// OnDebugging retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `nil` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//
// Returns:
//   - The value associated with the specified debugging key if it exists.
//   - `nil` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) OnDebugging(key string) any {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return nil
	}
	return w.debug[key]
}

// DebuggingBool retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A boolean value to return if the key is not available.
//
// Returns:
//   - The boolean value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingBool(key string, defaultValue bool) bool {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.BoolOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingBool retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A boolean value to return if the key is not available.
//
// Returns:
//   - The boolean value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingBool(path string, defaultValue bool) bool {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Bool()
	}
	return defaultValue
}

// DebuggingString retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A string value to return if the key is not available.
//
// Returns:
//   - The string value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingString(key string, defaultValue string) string {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.StringOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingString retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A string value to return if the key is not available.
//
// Returns:
//   - The string value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingString(path string, defaultValue string) string {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.String()
	}
	return defaultValue
}

// DebuggingTime retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A time.Time value to return if the key is not available.
//
// Returns:
//   - The time.Time value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingTime(key string, defaultValue time.Time) time.Time {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.TimeOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingTime retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A time.Time value to return if the key is not available.
//
// Returns:
//   - The time.Time value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingTime(path string, defaultValue time.Time) time.Time {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Time()
	}
	return defaultValue
}

// DebuggingInt retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An integer value to return if the key is not available.
//
// Returns:
//   - The integer value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingInt(key string, defaultValue int) int {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.IntOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingInt retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An integer value to return if the key is not available.
//
// Returns:
//   - The integer value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingInt(path string, defaultValue int) int {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Int()
	}
	return defaultValue
}

// DebuggingInt8 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int8 value to return if the key is not available.
//
// Returns:
//   - The int8 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingInt8(key string, defaultValue int8) int8 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Int8OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingInt8 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int8 value to return if the key is not available.
//
// Returns:
//   - The int8 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingInt8(path string, defaultValue int8) int8 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Int8()
	}
	return defaultValue
}

// DebuggingInt16 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int16 value to return if the key is not available.
//
// Returns:
//   - The int16 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingInt16(key string, defaultValue int16) int16 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Int16OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingInt16 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int16 value to return if the key is not available.
//
// Returns:
//   - The int16 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingInt16(path string, defaultValue int16) int16 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Int16()
	}
	return defaultValue
}

// DebuggingInt32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int32 value to return if the key is not available.
//
// Returns:
//   - The int32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingInt32(key string, defaultValue int32) int32 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Int32OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingInt32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int32 value to return if the key is not available.
//
// Returns:
//   - The int32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingInt32(path string, defaultValue int32) int32 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Int32()
	}
	return defaultValue
}

// DebuggingInt64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int64 value to return if the key is not available.
//
// Returns:
//   - The int64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingInt64(key string, defaultValue int64) int64 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Int64OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingInt64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: An int64 value to return if the key is not available.
//
// Returns:
//   - The int64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingInt64(path string, defaultValue int64) int64 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Int64()
	}
	return defaultValue
}

// DebuggingUint retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint value to return if the key is not available.
//
// Returns:
//   - The uint value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingUint(key string, defaultValue uint) uint {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.UintOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingUint retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint value to return if the key is not available.
//
// Returns:
//   - The uint value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingUint(path string, defaultValue uint) uint {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Uint()
	}
	return defaultValue
}

// DebuggingUint8 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint8 value to return if the key is not available.
//
// Returns:
//   - The uint8 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingUint8(key string, defaultValue uint8) uint8 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Uint8OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingUint8 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint8 value to return if the key is not available.
//
// Returns:
//   - The uint8 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingUint8(path string, defaultValue uint8) uint8 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Uint8()
	}
	return defaultValue
}

// DebuggingUint16 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint16 value to return if the key is not available.
//
// Returns:
//   - The uint16 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingUint16(key string, defaultValue uint16) uint16 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Uint16OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingUint16 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint16 value to return if the key is not available.
//
// Returns:
//   - The uint16 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingUint16(path string, defaultValue uint16) uint16 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Uint16()
	}
	return defaultValue
}

// DebuggingUint32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint32 value to return if the key is not available.
//
// Returns:
//   - The uint32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingUint32(key string, defaultValue uint32) uint32 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Uint32OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingUint32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint32 value to return if the key is not available.
//
// Returns:
//   - The uint32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingUint32(path string, defaultValue uint32) uint32 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Uint32()
	}
	return defaultValue
}

// DebuggingUint64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint64 value to return if the key is not available.
//
// Returns:
//   - The uint64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingUint64(key string, defaultValue uint64) uint64 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Uint64OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingUint64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A uint64 value to return if the key is not available.
//
// Returns:
//   - The uint64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingUint64(path string, defaultValue uint64) uint64 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Uint64()
	}
	return defaultValue
}

// DebuggingFloat32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A float32 value to return if the key is not available.
//
// Returns:
//   - The float32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingFloat32(key string, defaultValue float32) float32 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Float32OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingFloat32 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A float32 value to return if the key is not available.
//
// Returns:
//   - The float32 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingFloat32(path string, defaultValue float32) float32 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Float32()
	}
	return defaultValue
}

// DebuggingFloat64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A float64 value to return if the key is not available.
//
// Returns:
//   - The float64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingFloat64(key string, defaultValue float64) float64 {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.Float64OrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingFloat64 retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A float64 value to return if the key is not available.
//
// Returns:
//   - The float64 value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingFloat64(path string, defaultValue float64) float64 {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Float64()
	}
	return defaultValue
}

// DebuggingDuration retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `key`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A time.Duration value to return if the key is not available.
//
// Returns:
//   - The time.Duration value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) DebuggingDuration(key string, defaultValue time.Duration) time.Duration {
	if !w.Available() || !w.IsDebuggingKeyPresent(key) {
		return defaultValue
	}
	return conv.DurationOrDefault(w.debug[key], defaultValue)
}

// JSONDebuggingDuration retrieves the value of a specific debugging key from the [wrapper] instance.
//
// This function checks if the [wrapper] is available (non-nil) and if the specified debugging key
// is present in the `debug` map. If both conditions are met, it returns the value associated with
// the specified key. Otherwise, it returns `defaultValue` to indicate the key is not available.
//
// Parameters:
//   - `path`: A string representing the debugging key to retrieve.
//   - `defaultValue`: A time.Duration value to return if the key is not available.
//
// Returns:
//   - The time.Duration value associated with the specified debugging key if it exists.
//   - `defaultValue` if the [wrapper] is unavailable or the key is not present in the `debug` map.
func (w *wrapper) JSONDebuggingDuration(path string, defaultValue time.Duration) time.Duration {
	if !w.Available() {
		return defaultValue
	}
	ctx := fj.Get(w.JSONDebugging(), path)
	if ctx.Exists() {
		return ctx.Duration()
	}
	return defaultValue
}

// Link retrieves a specific HATEOAS link by its relation type from the [wrapper] instance.
//
// This function checks if HATEOAS links are present in the [wrapper] and returns the link
// corresponding to the specified relation type. If the link is not available or the [wrapper]
// does not contain links, it returns `nil`.
//
// Parameters:
//   - `rel`: A string representing the relation type of the link to retrieve.
//
// Returns:
//   - A pointer to the [link] instance if available.
//   - `nil` if the link is not present or the [wrapper] does not contain links.
func (w *wrapper) Link(rel string) *link {
	if !w.IsLinksPresent() {
		return nil
	}
	return w.links.Link(rel)
}

// Pagination retrieves the [pagination] instance associated with the [wrapper].
//
// This function returns the [pagination] field of the [wrapper], allowing access to
// pagination details such as the current page, total pages, and total items. If no
// pagination information is available, it returns `nil`.
//
// Returns:
//   - A pointer to the [pagination] instance if available.
//   - `nil` if the [pagination] field is not set.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Pagination() *pagination {
	return w.pagination
}

// Cursor retrieves the [cursor] instance associated with the [wrapper].
//
// This function returns the [cursor] field of the [wrapper], which may contain information
// related to cursor-based pagination or navigation. If no cursor information is available,
// it returns `nil`.
//
// Returns:
//   - A pointer to the [cursor] instance if available.
//   - `nil` if the [cursor] field is not set.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Cursor() *cursor {
	return w.cursor
}

// Meta retrieves the [meta] information from the [wrapper] instance.
//
// This function returns the [meta] field, which contains metadata related to the response or data
// in the [wrapper] instance. If no [meta] information is set, it returns `nil`.
//
// Returns:
//   - A pointer to the [meta] instance associated with the [wrapper].
//   - `nil` if no [meta] information is available.
//
// Pooling: for a wrapper from [Acquire] the returned meta lives in storage that [wrapper.Release] zeroes and a later [Acquire] reuses, so do not use it after [wrapper.Release].
func (w *wrapper) Meta() *meta {
	return w.meta
}

// Header retrieves the [header] associated with the [wrapper] instance.
//
// This function returns the [header] field from the [wrapper] instance, which contains
// information about the HTTP response or any other relevant metadata. If the [wrapper]
// instance is correctly initialized, it will return the [header]; otherwise, it may
// return `nil` if the [header] has not been set.
//
// Returns:
//   - A pointer to the [header] instance associated with the [wrapper].
//   - `nil` if the [header] is not set or the [wrapper] is uninitialized.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned header; it is often a shared package-level value such as [OK], so do not modify it.
func (w *wrapper) Header() *header {
	return w.header
}

// Links retrieves the [links] collection associated with the [wrapper] instance.
//
// This function returns the [links] field from the [wrapper] instance, which contains
// HATEOAS links keyed by relation type. If no links are available or the [wrapper] is
// not available, it returns `nil`.
//
// Returns:
//   - A pointer to the [links] instance if available.
//   - `nil` if the [links] field is not set or the [wrapper] is not available.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Links() *links {
	if !w.Available() {
		return nil
	}
	return w.links
}

// Signature retrieves the [signature] associated with the [wrapper] instance.
//
// This function returns the [signature] field from the [wrapper] instance, which contains
// the signature configuration. If the [wrapper] instance is correctly initialized, it will return the [signature];
// otherwise, it may return `nil` if the [signature] has not been set.
//
// Returns:
//   - A pointer to the [signature] instance associated with the [wrapper].
//   - `nil` if the [signature] is not set or the [wrapper] is uninitialized.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Signature() *signature {
	return w.signature
}

// Reason retrieves the [reason] associated with the [wrapper] instance.
//
// This function returns the [reason] field from the [wrapper] instance, which contains
// information about the business logic failure or any other relevant metadata. If the [wrapper]
// instance is correctly initialized, it will return the [reason]; otherwise, it may
// return `nil` if the [reason] has not been set.
//
// Returns:
//   - A pointer to the [reason] instance associated with the [wrapper].
//   - `nil` if the [reason] is not set or the [wrapper] is uninitialized.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Reason() *reason {
	return w.reason
}

// IsDebuggingPresent checks whether debugging information is present in the [wrapper] instance.
//
// This function verifies if the `debug` field of the [wrapper] is not nil and contains at least one entry.
// It returns `true` if debugging information is available; otherwise, it returns `false`.
//
// Returns:
//   - A boolean value indicating whether debugging information is present:
//   - `true` if `debug` is not nil and contains data.
//   - `false` if `debug` is nil or empty.
func (w *wrapper) IsDebuggingPresent() bool {
	return w.Available() && w.debug != nil && len(w.debug) > 0
}

// IsDebuggingKeyPresent checks whether a specific key exists in the `debug` information.
//
// This function first checks if debugging information is present using `IsDebuggingPresent()`.
// Then it uses `coll.MapContainsKey` to verify if the given key is present within the `debug` map.
//
// Parameters:
//   - `key`: The key to search for within the `debug` field.
//
// Returns:
//   - A boolean value indicating whether the specified key is present in the `debug` map:
//   - `true` if the `debug` field is present and contains the specified key.
//   - `false` if `debug` is nil or does not contain the key.
func (w *wrapper) IsDebuggingKeyPresent(key string) bool {
	return w.IsDebuggingPresent() && coll.ContainsKeyComp(w.debug, key)
}

// IsBodyPresent checks whether the body data is present in the [wrapper] instance.
//
// This function checks if the `data` field of the [wrapper] is not nil, indicating that the body contains data.
//
// Returns:
//   - A boolean value indicating whether the body data is present:
//   - `true` if `data` is not nil.
//   - `false` if `data` is nil.
func (w *wrapper) IsBodyPresent() bool {
	if w == nil {
		return false
	}
	value := reflect.ValueOf(w.data)
	return !common.IsEmptyValue(value)
}

// IsJSONBody checks whether the body data is a valid JSON string.
//
// This function first checks if the [wrapper] is available and if the body data is present using `IsBodyPresent()`.
// Then it uses the `JSON()` function to retrieve the body data as a JSON string and checks if it is valid using `fj.IsValidJSON()`.
//
// Returns:
//   - A boolean value indicating whether the body data is a valid JSON string:
//   - `true` if the [wrapper] is available, the body data is present, and the body data is a valid JSON string.
//   - `false` if the [wrapper] is not available, the body data is not present, or the body data is not a valid JSON string.
func (w *wrapper) IsJSONBody() bool {
	if !w.Available() || !w.IsBodyPresent() {
		return false
	}
	json := jsonpass(w.data)
	return fj.IsValidJSONString(json) && encoding.IsValidJSONString(json)
}

// IsBinaryBody checks whether the body data is binary.
//
// This function first checks if the [wrapper] is available and if the body data is present using `IsBodyPresent()`.
// Then it uses the `isBinaryValue()` function to determine if the body data is binary.
//
// Detection proceeds in tiers, from cheapest to most expensive:
//
//  1. Type-based fast path: concrete types that are unambiguously textual
//     (json.RawMessage, error, fmt.Stringer) or in-memory byte containers
//     ([]byte, *bytes.Buffer, ...) are resolved by type alone.
//  2. Content sniffing for strings and byte slices: the payload's leading
//     bytes are checked for a NUL byte or invalid UTF-8, either of which
//     is a strong binary signal — the same heuristic git and most diff
//     tools use to classify files.
//  3. Reader-based sniffing: for io.ReadSeeker payloads (files, buffers,
//     sysx.Resource-style ReadSeekCloser content), a bounded sample is
//     peeked and the position is restored via Seek so callers can still
//     consume the full payload afterward. Non-seekable io.Reader payloads
//     cannot be sampled without consuming data meant for the response
//     body, so they are conservatively treated as binary.
//
// Any type not covered by the above (structs, maps, numbers, slices other
// than []byte, ...) is treated as text, since such values are destined to
// be JSON-marshaled rather than streamed as raw bytes.
//
// Returns:
//   - A boolean value indicating whether the body data is binary:
//   - `true` if the [wrapper] is available, the body data is present, and the body data is binary.
//   - `false` if the [wrapper] is not available, the body data is not present, or the body data is not binary.
func (w *wrapper) IsBinaryBody() bool {
	if !w.Available() || !w.IsBodyPresent() {
		return false
	}
	return encoding.IsBinary(w.data)
}

// IsBodyBase64 checks whether the body data is Base64-encoded in the [wrapper] instance.
//
// This function checks the `bodyBase64` field of the [wrapper] to determine if the body data is marked as Base64-encoded.
//
// Returns:
//   - A boolean value indicating whether the body data is Base64-encoded:
//   - `true` if the body data is marked as Base64-encoded.
//   - `false` if the body data is not marked as Base64-encoded.
func (w *wrapper) IsBodyBase64() bool {
	return w.Available() && w.bodyBase64
}

// IsHeaderPresent checks whether header information is present in the [wrapper] instance.
//
// This function checks if the [header] field of the [wrapper] is not nil, indicating that header information is included.
//
// Returns:
//   - A boolean value indicating whether header information is present:
//   - `true` if [header] is not nil.
//   - `false` if [header] is nil.
func (w *wrapper) IsHeaderPresent() bool {
	return w.Available() && w.header != nil
}

// IsMetaPresent checks whether metadata information is present in the [wrapper] instance.
//
// This function checks if the [meta] field of the [wrapper] is not nil, indicating that metadata is available.
//
// Returns:
//   - A boolean value indicating whether metadata is present:
//   - `true` if [meta] is not nil.
//   - `false` if [meta] is nil.
func (w *wrapper) IsMetaPresent() bool {
	return w.Available() && w.meta != nil
}

// IsPagingPresent checks whether pagination information is present in the [wrapper] instance.
//
// This function checks if the [pagination] field of the [wrapper] is not nil, indicating that pagination details are included.
//
// Returns:
//   - A boolean value indicating whether pagination information is present:
//   - `true` if [pagination] is not nil.
//   - `false` if [pagination] is nil.
func (w *wrapper) IsPagingPresent() bool {
	return w.Available() && w.pagination != nil
}

// IsCursorPresent checks whether a cursor is present in the [wrapper] instance.
//
// This function checks if the `cursor` field of the [wrapper] is not nil, indicating that a cursor is available for pagination or data retrieval.
//
// Returns:
//   - A boolean value indicating whether a cursor is present:
//   - `true` if [cursor] is not nil.
//   - `false` if [cursor] is nil.
func (w *wrapper) IsCursorPresent() bool {
	return w.Available() && w.cursor != nil
}

// IsIssuePresent checks whether an issue is present in the [wrapper] instance.
//
// This function checks if the `issue` field of the [wrapper] is not nil, indicating that an issue has been recorded.
//
// Returns:
//   - A boolean value indicating whether an issue is present:
//   - `true` if [issue] is not nil.
//   - `false` if [issue] is nil.
func (w *wrapper) IsIssuePresent() bool {
	return w.Available() && w.issue != nil
}

// IsLinksPresent checks whether HATEOAS links are present in the [wrapper] instance.
//
// This function checks if the `links` field of the [wrapper] is not nil and contains available links.
//
// Returns:
//   - A boolean value indicating whether HATEOAS links are present:
//   - `true` if `links` is not nil and contains available links.
//   - `false` if `links` is nil or contains no available links.
func (w *wrapper) IsLinksPresent() bool {
	if !w.Available() {
		return false
	}
	return w.links != nil && w.links.Available()
}

// IsSelfLinkPresent checks whether a "self" link is present in the [wrapper] instance.
//
// This function checks if the `links` field of the [wrapper] contains a "self" link.
//
// Returns:
//   - A boolean value indicating whether a "self" link is present:
//   - `true` if a "self" link is present.
//   - `false` if a "self" link is not present.
func (w *wrapper) IsSelfLinkPresent() bool {
	if !w.Available() {
		return false
	}
	return w.links != nil && w.links.Has("self")
}

// IsLinkPresent checks whether a link with the specified relation is present in the [wrapper] instance.
//
// This function checks if the `links` field of the [wrapper] contains a link with the given relation.
//
// Parameters:
//   - rel: The relation of the link to check for.
//
// Returns:
//   - A boolean value indicating whether the link is present:
//   - `true` if a link with the specified relation is present.
//   - `false` if a link with the specified relation is not present.
func (w *wrapper) IsLinkPresent(rel string) bool {
	if !w.Available() {
		return false
	}
	return w.links != nil && w.links.Has(rel)
}

// IsSignaturePresent checks whether a signature is present in the [wrapper] instance.
//
// This function checks if the `signature` field of the [wrapper] is not nil, indicating that a signature has been set.
//
// Returns:
//   - A boolean value indicating whether a signature is present:
//   - `true` if `signature` is not nil.
//   - `false` if `signature` is nil.
func (w *wrapper) IsSignaturePresent() bool {
	if !w.Available() {
		return false
	}
	return w.signature != nil
}

// IsReasonPresent checks whether a reason is present in the [wrapper] instance.
//
// This function checks if the `reason` field of the [wrapper] is not nil, indicating that a reason has been set.
//
// Returns:
//   - A boolean value indicating whether a reason is present:
//   - `true` if `reason` is not nil.
//   - `false` if `reason` is nil.
func (w *wrapper) IsReasonPresent() bool {
	if !w.Available() {
		return false
	}
	return w.reason != nil
}

// IsHTTPRequestPresent checks whether an HTTP request is present in the [wrapper] instance.
//
// This function checks if the `request` field of the [wrapper] is not nil, indicating that an HTTP request has been set.
//
// Returns:
//   - A boolean value indicating whether an HTTP request is present:
//   - `true` if `request` is not nil.
//   - `false` if `request` is nil.
func (w *wrapper) IsHTTPRequestPresent() bool {
	if !w.Available() {
		return false
	}
	return w.request != nil
}

// IsErrorPresent checks whether an error is present in the [wrapper] instance.
//
// This function checks if the `errors` field of the [wrapper] is not nil, indicating that an error has occurred.
//
// Returns:
//   - A boolean value indicating whether an error is present:
//   - `true` if `errors` is not nil.
//   - `false` if `errors` is nil.
func (w *wrapper) IsErrorPresent() bool {
	return w.Available() && w.errors != nil
}

// IsTotalPresent checks whether the total number of items is present in the [wrapper] instance.
//
// This function checks if the `total` field of the [wrapper] is greater than or equal to 0,
// indicating that a valid total number of items has been set. A new [wrapper] starts
// with the total unset, so this returns false until [wrapper.WithTotal] is called
// (or the total is synchronized from a slice body or parsed from JSON).
//
// Returns:
//   - A boolean value indicating whether the total is present:
//   - `true` if `total` is greater than or equal to 0.
//   - `false` if `total` is negative (indicating no total value).
func (w *wrapper) IsTotalPresent() bool {
	return w.Available() && w.total >= 0
}

// IsStatusCodePresent checks whether a valid status code is present in the [wrapper] instance.
//
// This function checks if the `statusCode` field of the [wrapper] is greater than 0,
// indicating that a valid HTTP status code has been set.
//
// Returns:
//   - A boolean value indicating whether the status code is present:
//   - `true` if `statusCode` is greater than 0.
//   - `false` if `statusCode` is less than or equal to 0.
func (w *wrapper) IsStatusCodePresent() bool {
	return w.Available() && w.statusCode > 0
}

// IsError checks whether there is an error present in the [wrapper] instance.
//
// This function returns `true` if the [wrapper] contains an error, which can be any of the following:
//   - An error present in the `errors` field.
//   - A client error (4xx status code) or a server error (5xx status code).
//
// Returns:
//   - A boolean value indicating whether there is an error:
//   - `true` if there is an error present, either in the `errors` field or as an HTTP client/server error.
//   - `false` if no error is found.
func (w *wrapper) IsError() bool {
	return w.IsErrorPresent() || w.IsClientError() || w.IsServerError()
}

// IsSuccess checks whether the HTTP status code indicates a successful response.
//
// This function checks if the `statusCode` is between 200 and 299, inclusive, which indicates a successful HTTP response.
//
// Returns:
//   - A boolean value indicating whether the HTTP response was successful:
//   - `true` if the status code is between 200 and 299 (inclusive).
//   - `false` if the status code is outside of this range.
func (w *wrapper) IsSuccess() bool {
	return w.Available() && (200 <= w.statusCode) && (w.statusCode <= 299)
}

// IsInformational checks whether the HTTP status code indicates an informational response.
//
// This function checks if the `statusCode` is between 100 and 199, inclusive, which indicates an informational HTTP response.
//
// Returns:
//   - A boolean value indicating whether the HTTP response is informational:
//   - `true` if the status code is between 100 and 199 (inclusive).
//   - `false` if the status code is outside of this range.
func (w *wrapper) IsInformational() bool {
	return w.Available() && (100 <= w.statusCode) && (w.statusCode <= 199)
}

// IsRedirection checks whether the HTTP status code indicates a redirection response.
//
// This function checks if the `statusCode` is between 300 and 399, inclusive, which indicates a redirection HTTP response.
//
// Returns:
//   - A boolean value indicating whether the HTTP response is a redirection:
//   - `true` if the status code is between 300 and 399 (inclusive).
//   - `false` if the status code is outside of this range.
func (w *wrapper) IsRedirection() bool {
	return w.Available() && (300 <= w.statusCode) && (w.statusCode <= 399)
}

// IsClientError checks whether the HTTP status code indicates a client error.
//
// This function checks if the `statusCode` is between 400 and 499, inclusive, which indicates a client error HTTP response.
//
// Returns:
//   - A boolean value indicating whether the HTTP response is a client error:
//   - `true` if the status code is between 400 and 499 (inclusive).
//   - `false` if the status code is outside of this range.
func (w *wrapper) IsClientError() bool {
	return w.Available() && (400 <= w.statusCode) && (w.statusCode <= 499)
}

// IsServerError checks whether the HTTP status code indicates a server error.
//
// This function checks if the `statusCode` is between 500 and 599, inclusive, which indicates a server error HTTP response.
//
// Returns:
//   - A boolean value indicating whether the HTTP response is a server error:
//   - `true` if the status code is between 500 and 599 (inclusive).
//   - `false` if the status code is outside of this range.
func (w *wrapper) IsServerError() bool {
	return w.Available() && (500 <= w.statusCode) && (w.statusCode <= 599)
}

// IsLastPage checks whether the current page is the last page of results.
//
// This function verifies that pagination information is present and then checks if the current page is the last page.
// It combines the checks of `IsPagingPresent()` and `IsLast()` to ensure that the pagination structure exists
// and that it represents the last page.
//
// Returns:
//   - A boolean value indicating whether the current page is the last page:
//   - `true` if pagination is present and the current page is the last one.
//   - `false` if pagination is not present or the current page is not the last.
func (w *wrapper) IsLastPage() bool {
	return w.Available() && w.IsPagingPresent() && w.pagination.IsLast()
}

// EqualHeader compares the header information of the [wrapper] instance with another [header] instance.
//
// This function checks if the [wrapper] is available and if the provided [header] instance is not nil.
// It then compares the `code` and `text` fields of the [wrapper]'s header with those of the provided [header].
// The comparison of the `text` field is case-insensitive.
//
// Parameters:
//   - `h`: A pointer to a [header] instance to compare with the [wrapper]'s header.
//
// Returns:
//   - A boolean value indicating whether the headers are equal:
//   - `true` if both headers have the same code and text (case-insensitive).
//   - `false` if the [wrapper] is not available, the provided header is nil, or the headers do not match.
func (w *wrapper) EqualHeader(h *header) bool {
	if !w.Available() || h == nil {
		return false
	}
	if w.header == nil {
		return false
	}
	return w.header.Equal(h)
}

// EqualPages compares the pagination information of the [wrapper] instance with another [pagination] instance.
//
// This function checks if the [wrapper] is available and if the provided [pagination] instance is not nil.
// It then compares the pagination details of the [wrapper] with those of the provided [pagination] instance.
//
// Parameters:
//   - `p`: A pointer to a [pagination] instance to compare with the [wrapper]'s pagination.
//
// Returns:
//   - A boolean value indicating whether the pagination information is equal:
//   - `true` if both pagination instances have the same pagination details.
//   - `false` if the [wrapper] is not available, the provided pagination is nil, or the pagination details do not match.
func (w *wrapper) EqualPages(p *pagination) bool {
	if !w.Available() || p == nil {
		return false
	}
	if w.pagination == nil {
		return false
	}
	return w.pagination.Equal(p)
}

// EqualMeta compares the metadata information of the [wrapper] instance with another [meta] instance.
//
// This function checks if the [wrapper] is available and if the provided [meta] instance is not nil.
// It then compares the metadata details of the [wrapper] with those of the provided [meta] instance.
//
// Parameters:
//   - `m`: A pointer to a [meta] instance to compare with the [wrapper]'s metadata.
//
// Returns:
//   - A boolean value indicating whether the metadata information is equal:
//   - `true` if both meta instances have the same metadata details.
//   - `false` if the [wrapper] is not available, the provided meta is nil, or the metadata details do not match.
func (w *wrapper) EqualMeta(m *meta) bool {
	if !w.Available() || m == nil {
		return false
	}
	if w.meta == nil {
		return false
	}
	return w.meta.Equal(m)
}

// EqualCursor compares the cursor information of the [wrapper] instance with another [cursor] instance.
//
// This function checks if the [wrapper] is available and if the provided [cursor] instance is not nil.
// It then compares the cursor details of the [wrapper] with those of the provided [cursor] instance.
//
// Parameters:
//   - `c`: A pointer to a [cursor] instance to compare with the [wrapper]'s cursor.
//
// Returns:
//   - A boolean value indicating whether the cursor information is equal:
//   - `true` if both cursor instances have the same cursor details.
//   - `false` if the [wrapper] is not available, the provided cursor is nil, or the cursor details do not match.
func (w *wrapper) EqualCursor(c *cursor) bool {
	if !w.Available() || c == nil {
		return false
	}
	if w.cursor == nil {
		return false
	}
	return w.cursor.Equal(c)
}

// EqualIssue compares the issue information of the [wrapper] instance with another [issue] instance.
//
// This function checks if the [wrapper] is available and if the provided [issue] instance is not nil.
// It then compares the issue details of the [wrapper] with those of the provided [issue] instance.
//
// Parameters:
//   - `i`: A pointer to a [issue] instance to compare with the [wrapper]'s issue.
//
// Returns:
//   - A boolean value indicating whether the issue information is equal:
//   - `true` if both issue instances have the same issue details.
//   - `false` if the [wrapper] is not available, the provided issue is nil, or the issue details do not match.
func (w *wrapper) EqualIssue(i *issue) bool {
	if !w.Available() || i == nil {
		return false
	}
	if w.issue == nil {
		return false
	}
	return w.issue.Equal(i)
}

// EqualLinks compares the links information of the [wrapper] instance with another [links] instance.
//
// This function checks if the [wrapper] is available and if the provided [links] instance is not nil.
// It then compares the links details of the [wrapper] with those of the provided [links] instance.
//
// Parameters:
//   - `l`: A pointer to a [links] instance to compare with the [wrapper]'s links.
//
// Returns:
//   - A boolean value indicating whether the links information is equal:
//   - `true` if both links instances have the same links details.
//   - `false` if the [wrapper] is not available, the provided links is nil, or the links details do not match.
func (w *wrapper) EqualLinks(l *links) bool {
	if !w.Available() || l == nil {
		return false
	}
	if w.links == nil {
		return false
	}
	return w.links.Equal(l)
}

// EqualSignature compares the signature information of the [wrapper] instance with another [signature] instance.
//
// This function checks if the [wrapper] is available and if the provided [signature] instance is not nil.
// It then compares the signature details of the [wrapper] with those of the provided [signature] instance.
//
// Parameters:
//   - `s`: A pointer to a [signature] instance to compare with the [wrapper]'s signature.
//
// Returns:
//   - A boolean value indicating whether the signature information is equal:
//   - `true` if both signature instances have the same signature details.
//   - `false` if the [wrapper] is not available, the provided signature is nil, or the signature details do not match.
func (w *wrapper) EqualSignature(s *signature) bool {
	if !w.Available() || s == nil {
		return false
	}
	if w.signature == nil {
		return false
	}
	return w.signature.Equal(s)
}

// EqualReason compares the reason information of the [wrapper] instance with another [reason] instance.
//
// This function checks if the [wrapper] is available and if the provided [reason] instance is not nil.
// It then compares the reason details of the [wrapper] with those of the provided [reason] instance.
//
// Parameters:
//   - `r`: A pointer to a [reason] instance to compare with the [wrapper]'s reason.
//
// Returns:
//   - A boolean value indicating whether the reason information is equal:
//   - `true` if both reason instances have the same reason details.
//   - `false` if the [wrapper] is not available, the provided reason is nil, or the reason details do not match.
func (w *wrapper) EqualReason(r *reason) bool {
	if !w.Available() || r == nil {
		return false
	}
	if w.reason == nil {
		return false
	}
	return w.reason.Equal(r)
}

// Clone creates a deep copy of the [wrapper] instance.
//
// This function creates a new [wrapper] instance with the same fields as the original instance.
// It creates a new [header], [meta], and [pagination] instances and copies the values from the original instance.
// It also creates a new `debug` map and copies the values from the original instance.
//
// Returns:
//   - A pointer to the cloned [wrapper] instance.
//   - `nil` if the [wrapper] instance is not available.
func (w *wrapper) Clone() *wrapper {
	if !w.Available() {
		return New()
	}

	clone := &wrapper{
		statusCode: w.statusCode,
		total:      w.total,
		message:    w.message,
		data:       w.data,
		path:       w.path,
		errors:     w.errors,
		skipBody:   w.skipBody,
		filepath:   w.filepath,
		filename:   w.filename,
		span:       w.span,
		bodyBase64: w.bodyBase64,
		request:    w.request,
		gzipMode:   w.gzipMode,
		scrubber:   w.scrubber, // immutable and shared, so the clone serializes like the original
		noScrub:    w.noScrub,
	}

	// Clone header
	if w.header != nil {
		clone.header = w.header.Clone()
	}

	// Clone meta
	if w.meta != nil {
		clone.meta = w.meta.Clone()
	}

	// Clone pagination
	if w.pagination != nil {
		clone.pagination = w.pagination.Clone()
	}

	// Clone debug
	if w.debug != nil {
		clone.debug = make(map[string]any)
		maps.Copy(clone.debug, w.debug)
	}

	// Clone issue
	if w.issue != nil {
		clone.issue = w.issue.Clone()
	}

	// Clone cursor
	if w.cursor != nil {
		clone.cursor = w.cursor.Clone()
	}

	// Clone links
	if w.links != nil {
		clone.links = w.links.Clone()
	}

	// Clone signature
	if w.signature != nil {
		clone.signature = w.signature.Clone()
	}

	// Clone reason
	if w.reason != nil {
		clone.reason = w.reason.Clone()
	}

	return clone
}

// Reset resets the [wrapper] instance to its initial state.
//
// This function zeroes every field of the [wrapper] in a single assignment
// (re-seeding [meta] with its defaults), rather than resetting fields one by
// one. This keeps Reset automatically correct whenever fields are added to,
// renamed in, or removed from [wrapper] — there is no field list to keep in
// sync by hand.
//
// Returns:
//   - A pointer to the reset [wrapper] instance.
//   - `nil` if the [wrapper] instance is not available.
func (w *wrapper) Reset() *wrapper {
	if !w.Available() {
		return New()
	}
	*w = wrapper{meta: defaultMetaValues()}
	return w
}

// DeltaValue retrieves the delta value from the [meta] instance.
//
// This function checks if the [meta] instance is present and returns the `deltaValue` field.
// If the [meta] instance is not present, it returns a default value of `0`.
//
// Returns:
//   - A float64 representing the delta value.
func (w *wrapper) DeltaValue() float64 {
	if !w.IsMetaPresent() {
		return 0
	}
	return w.meta.deltaValue
}

// DeltaCnt retrieves the delta count from the [meta] instance.
//
// This function checks if the [meta] instance is present and returns the `deltaCnt` field.
// If the [meta] instance is not present, it returns a default value of `0`.
//
// Returns:
//   - An integer representing the delta count.
func (w *wrapper) DeltaCnt() int {
	if !w.IsMetaPresent() {
		return 0
	}
	return w.meta.deltaCnt
}

// WithStatusCode sets the HTTP status code for the [wrapper] instance.
// Ensure that code is between 100 and 599, defaults to 500 if invalid value.
//
// This function updates the `statusCode` field of the [wrapper] and
// returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `code`: An integer representing the HTTP status code to set.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
//
// Deprecated: This method is deprecated. Use [WithHeader] instead to set the status code and text together.
func (w *wrapper) WithStatusCode(code int) *wrapper {
	if code < 100 || code > 599 {
		code = http.StatusInternalServerError
	}
	w.statusCode = code
	w.header = Header().WithCode(code).WithText(http.StatusText(code))
	return w
}

// WithTotal sets the total number of items for the [wrapper] instance.
//
// This function updates the `total` field of the [wrapper] and
// returns the modified [wrapper] instance to allow method chaining.
// An explicit total of 0 is serialized as `"total": 0`; a negative value
// marks the total as unset, so the field is omitted from the output.
//
// Parameters:
//   - `total`: An integer representing the total number of items to set.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithTotal(total int) *wrapper {
	w.total = total
	return w
}

// WithMessage sets a message for the [wrapper] instance.
//
// This function updates the `message` field of the [wrapper] with the provided string
// and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `message`: A string message to be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithMessage(message string) *wrapper {
	w.message = message
	return w
}

// WithMessagef sets a formatted message for the [wrapper] instance.
//
// This function constructs a formatted string using the provided format string and arguments,
// assigns it to the `message` field of the [wrapper], and returns the modified instance.
//
// Parameters:
//   - message: A format string for constructing the message.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithMessagef(message string, args ...any) *wrapper {
	w.message = fmt.Sprintf(message, args...)
	return w
}

// WithBody sets the body data for the [wrapper] instance.
//
// This function updates the `data` field of the [wrapper] with the provided value
// and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: The value to be set as the body data, which can be any type.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
//
// Example:
//
//	w, err := replify.New().WithBody(myStruct)
//
// Notes:
//   - This function does not validate or normalize the input value.
//   - It simply assigns the value to the `data` field of the [wrapper].
//   - The value will be marshalled to JSON when the [wrapper] is converted to a string.
//   - Consider using [WithBodySuppressed] instead if you need to normalize the input value.
func (w *wrapper) WithBody(v any) *wrapper {
	w.data = v
	return w
}

// WithBodySuppressed normalizes the input value and sets it as the body data for
// the [wrapper] instance.
//
// The method accepts any Go value and handles it according to its dynamic type:
//
//   - string        - the string is passed through encoding.NormalizeJSON, which
//     strips common JSON corruption artifacts (BOM, null bytes, escaped structural
//     quotes, trailing commas) before setting the result as the body.
//   - []byte        - treated as a raw string; the same NormalizeJSON pipeline is
//     applied after converting to string.
//   - json.RawMessage - validated directly; if invalid, an error is returned.
//   - any other type - marshaled to JSON via encoding.JSONToken and set as the body,
//     which is by definition already valid JSON.
//   - nil           - returns an error; nil cannot be normalized.
//
// If normalization succeeds, the cleaned value is stored as the body and the method
// returns the updated wrapper and nil.  If it fails, the body is left unchanged and
// a descriptive error is returned.
//
// Parameters:
//   - v: The value to normalize and set as the body.
//
// Returns:
//   - A pointer to the modified [wrapper] instance and nil on success.
//   - The unchanged [wrapper] instance and an error if normalization fails.
//
// Example:
//
//	// From a raw-string with escaped structural quotes:
//	w, err := replify.New().WithBodySuppressed(`{\"key\": "value"}`)
//
//	// From a struct:
//	w, err := replify.New().WithBodySuppressed(myStruct)
func (w *wrapper) WithBodySuppressed(v any) (*wrapper, error) {
	if v == nil {
		e2w := New().
			BadRequest().
			WithMessage("request body suppressed value must not be nil").
			WithError("WithBodySuppressed: value must not be nil; provide a non-nil value to normalize")
		e2w.Slogging()
		return w, e2w.Cause()
	}
	as, e2w := castValue(v)
	if e2w.IsError() {
		e2w.Slogging()
		return w, e2w.Cause()
	}
	w.data = as
	return w, nil
}

// WithBodyBuilder sets the body data for the [wrapper] instance using a fluent [mapbuilder.MapBuilder].
// It builds the map from the provided builder and assigns it to the wrapper's data field.
// If the builder contains an error, the wrapper captures it via [WithErrorAck] and skips the body assignment.
//
// Parameters:
//   - b: A pointer to the [mapbuilder.MapBuilder] instance.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithBodyBuilder(b *mapbuilder.MapBuilder) *wrapper {
	if !w.Available() || b == nil {
		return w
	}
	if b.IsError() {
		return w.
			WithErrorAck(b.Cause()).
			WithDebuggingKV("malformed_mapbuilder", true) // Indicates that the mapbuilder contains errors and could not be used to build the map.
	}
	m, err := b.Build()
	if err != nil {
		return w.
			WithErrorAck(err).
			WithDebuggingKV("invalid_mapbuilder", true) // Indicates that the mapbuilder could not be built into a valid map.
	}
	w.data = m
	return w
}

// WithPath sets the request path for the [wrapper] instance.
//
// This function updates the `path` field of the [wrapper] with the provided string
// and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A string representing the request path.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithPath(v string) *wrapper {
	w.path = v
	return w
}

// WithPathf sets a formatted request path for the [wrapper] instance.
//
// This function constructs a formatted string using the provided format string `v` and arguments `args`,
// assigns the resulting string to the `path` field of the [wrapper], and returns the modified instance.
//
// Parameters:
//   - v: A format string for constructing the request path.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithPathf(v string, args ...any) *wrapper {
	w.path = fmt.Sprintf(v, args...)
	return w
}

// WithPathFromRequest sets the [wrapper]'s path field based on the provided HTTP request.
//
// Parameters:
//   - request: The HTTP request from which to extract the path.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithPathFromRequest(request *http.Request) *wrapper {
	if !w.Available() {
		return w
	}
	if request != nil && request.URL != nil {
		w.path = request.URL.Path
	}
	return w
}

// WithHeader sets the header for the [wrapper] instance.
//
// This function updates the [header] field of the [wrapper] with the provided [header]
// instance and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A pointer to a [header] struct that will be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithHeader(v *header) *wrapper {
	if v == nil {
		return w
	}
	w.header = v
	w.statusCode = v.Code()
	return w
}

// WithMeta sets the metadata for the [wrapper] instance.
//
// This function updates the [meta] field of the [wrapper] with the provided [meta]
// instance and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A pointer to a [meta] struct that will be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithMeta(v *meta) *wrapper {
	w.meta = v
	return w
}

// WithMetaFromRequest extracts metadata from the given HTTP request and applies it to the [meta] field of the [wrapper] instance.
//
// This function ensures that the [meta] field is initialized. If it is not already present, a new [meta] instance is created.
// Then, it calls the `Apply` method on the [meta] instance, passing the provided HTTP request to extract relevant metadata.
//
// Parameters:
//   - request: [http.Request] The HTTP request from which to extract metadata.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithMetaFromRequest(request *http.Request) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.Apply(request)
	return w
}

// WithPagination sets the pagination information for the [wrapper] instance.
//
// This function updates the [pagination] field of the [wrapper] with the provided [pagination]
// instance and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A pointer to a [pagination] struct that will be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithPagination(v *pagination) *wrapper {
	w.pagination = v
	return w
}

// WithCursor sets the cursor information for the [wrapper] instance.
//
// This function updates the [cursor] field of the [wrapper] with the provided [cursor]
// instance and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A pointer to a [cursor] struct that will be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithCursor(v *cursor) *wrapper {
	w.cursor = v
	return w
}

// WithDebugging sets the debugging information for the [wrapper] instance.
//
// This function updates the `debug` field of the [wrapper] with the provided map of debugging data
// and returns the modified [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `v`: A map containing debugging information to be set in the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithDebugging(v map[string]any) *wrapper {
	w.debug = v
	return w
}

// WithError sets an error for the [wrapper] instance using a plain error message.
//
// This function creates an error object from the provided message, assigns it to
// the `errors` field of the [wrapper], and returns the modified instance.
//
// Parameters:
//   - message: A string containing the error message to be wrapped as an error object.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) WithError(message string) *wrapper {
	w.errors = NewError(message)
	return w
}

// WithErrorf sets a formatted error for the [wrapper] instance.
//
// This function uses a formatted string and arguments to construct an error object,
// assigns it to the `errors` field of the [wrapper], and returns the modified instance.
//
// Parameters:
//   - format: A format string for constructing the error message.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) WithErrorf(format string, args ...any) *wrapper {
	w.errors = NewErrorf(format, args...)
	return w
}

// WithErrorAck sets an error with a stack trace for the [wrapper] instance.
//
// This function wraps the provided error with stack trace information, assigns it
// to the `errors` field of the [wrapper], and returns the modified instance.
//
// Parameters:
//   - err: The error object to be wrapped with stack trace information.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) WithErrorAck(err error) *wrapper {
	w.errors = NewErrorAck(err)
	return w
}

// AppendErrorAck wraps an existing error with an additional message and sets it for the [wrapper] instance.
//
// This function adds context to the provided error by wrapping it with an additional message.
// The resulting error is assigned to the `errors` field of the [wrapper].
//
// Parameters:
//   - err: The original error to be wrapped.
//   - message: A string message to add context to the error.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) AppendErrorAck(err error, message string) *wrapper {
	w.errors = AppendErrorAck(err, message)
	return w
}

// WithErrorAckf wraps an existing error with a formatted message and sets it for the [wrapper] instance.
//
// This function adds context to the provided error by wrapping it with a formatted message.
// The resulting error is assigned to the `errors` field of the [wrapper].
//
// Parameters:
//   - err: The original error to be wrapped.
//   - format: A format string for constructing the contextual error message.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) WithErrorAckf(err error, format string, args ...any) *wrapper {
	w.errors = NewErrorAckf(err, format, args...)
	return w
}

// AppendError adds a plain contextual message to an existing error and sets it for the [wrapper] instance.
//
// This function wraps the provided error with an additional plain message and assigns it
// to the `errors` field of the [wrapper].
//
// Parameters:
//   - err: The original error to be wrapped.
//   - message: A plain string message to add context to the error.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) AppendError(err error, message string) *wrapper {
	w.errors = AppendError(err, message)
	return w
}

// AppendErrorf adds a formatted contextual message to an existing error and sets it for the [wrapper] instance.
//
// This function wraps the provided error with an additional formatted message and assigns it
// to the `errors` field of the [wrapper].
//
// Parameters:
//   - err: The original error to be wrapped.
//   - format: A format string for constructing the contextual error message.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) AppendErrorf(err error, format string, args ...any) *wrapper {
	w.errors = AppendErrorf(err, format, args...)
	return w
}

// AppendErrors appends multiple errors to the [wrapper] instance.
//
// This function iterates through the provided errors slice, skips nil entries,
// and folds each error into the wrapper's internal error chain.
//
// Rules:
//   - If `w.errors` is nil, it will be set to the first non-nil error.
//   - For subsequent errors, it wraps the existing chain using AppendErrorAck
//     with the error's message.
//
// Parameters:
//   - errs: A slice of errors to be appended.
//
// Returns:
//   - A pointer to the modified [wrapper] instance to support method chaining.
func (w *wrapper) AppendErrors(errs []error) *wrapper {
	if !w.Available() || len(errs) == 0 {
		return w
	}
	for _, err := range errs {
		if err == nil {
			continue
		}
		if w.errors == nil {
			w.errors = err
			continue
		}
		w.errors = AppendErrorAck(w.errors, err.Error())
	}
	return w
}

// BindCause sets the error for the [wrapper] instance using its current message.
//
// This function creates an error object from the `message` field of the [wrapper],
// assigns it to the `errors` field, and returns the modified instance.
// If an error is already present, the message is appended as an additional cause.
// It allows for method chaining.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) BindCause() *wrapper {
	if !w.Available() {
		return w
	}
	if strutil.IsNotEmpty(w.message) {
		if w.errors == nil {
			w.errors = NewError(w.message)
		} else {
			w.errors = AppendErrorAck(w.errors, w.message)
		}
	}
	return w
}

// StackTrace returns the [StackTrace] embedded in the error held by this [wrapper].
//
// The method is strictly error-focused: it only returns a non-nil [StackTrace]
// when an error is actually present ([IsError] returns true) and the stored
// error was created with a stack-capturing constructor ([NewError], [NewErrorf],
// [NewErrorAck], [NewErrorAckf], [AppendErrorAck], [AppendErrorAckf]).
//
// Returns nil in all other cases:
//   - The [wrapper] is nil or unavailable.
//   - No error is set (w.errors == nil / [IsError] returns false).
//   - The stored error carries no embedded stack (e.g. bare [AppendError] /
//     [AppendErrorf]).
//
// Returns:
//   - The [StackTrace] from the stored error, or nil when no stack-aware error
//     is present.
func (w *wrapper) StackTrace() StackTrace {
	if !w.Available() || !w.IsError() {
		return nil
	}
	w.autoAdjust() // ensure the error chain is fully initialized before checking for stack traces
	type stackTracer interface {
		StackTrace() StackTrace
	}
	if st, ok := w.errors.(stackTracer); ok {
		return st.StackTrace()
	}
	return nil
}

// StackTraceString returns a formatted, human-readable representation of the
// [StackTrace] associated with this [wrapper].
//
// Returns an empty string when [StackTrace] returns nil (i.e. no error is set
// or the error carries no embedded stack trace).
//
// Returns:
//   - A multi-line string with one formatted frame per line, or an empty string.
func (w *wrapper) StackTraceString() string {
	trace := w.StackTrace()
	if len(trace) == 0 {
		return ""
	}
	return fmt.Sprintf("%+v", trace)
}

// WithSkipBody controls whether the body payload is omitted from output.
//
// When skip is true the body is excluded from [String], [build], and
// [Slogging] — useful when the payload is too large or sensitive to
// include in logs. The body data itself is still stored on the wrapper
// and can be retrieved via [Body] or [BodyString] at any time.
//
// The default value is false (body is always rendered).
//
// Parameters:
//   - skip: Pass true to suppress the body; false to restore default behavior.
//
// Returns:
//   - A pointer to the [wrapper] instance, enabling method chaining.
func (w *wrapper) WithSkipBody(skip bool) *wrapper {
	if !w.Available() {
		return w
	}
	w.skipBody = skip
	return w
}

// EnableSkipBody is a convenience method that sets the skip body flag to true,
// effectively suppressing the body payload from output in [String], [build], and [Slogging].
//
// Returns:
//   - A pointer to the [wrapper] instance, enabling method chaining.
func (w *wrapper) EnableSkipBody() *wrapper {
	return w.WithSkipBody(true)
}

// DisableSkipBody is a convenience method that sets the skip body flag to false,
// effectively restoring the body payload in output for [String], [build], and [Slogging].
//
// Returns:
//   - A pointer to the [wrapper] instance, enabling method chaining.
func (w *wrapper) DisableSkipBody() *wrapper {
	return w.WithSkipBody(false)
}

// IsBodySkipped reports whether the body payload is currently suppressed
// from output by [String], [build], and [Slogging].
//
// Returns:
//   - true if [WithSkipBody](true) has been called on this instance.
//   - false otherwise (default).
func (w *wrapper) IsBodySkipped() bool {
	return w.Available() && w.skipBody
}

// WithStackTrace captures the call stack at the point this method is invoked
// and stores the formatted frames in the [wrapper]'s debug map under the
// key "stack_trace". Each frame is serialized using [Frame.MarshalText].
//
// This records the code location where a response was built—independently of
// where any error was created—making it complementary to [InjectStackTrace].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithStackTrace() *wrapper {
	if !w.Available() {
		return w
	}
	trace := Callers().StackTrace()
	frames := make([]string, 0, len(trace))
	for _, f := range trace {
		if text, err := f.MarshalText(); err == nil && len(text) > 0 {
			frames = append(frames, string(text))
		}
	}
	return w.WithDebuggingKV("stack_trace", frames)
}

// InjectStackTrace extracts the [StackTrace] from the [wrapper]'s stored error
// and writes the formatted frames into the debug map under the key
// "error_stack_trace". Each frame is serialized using [Frame.MarshalText].
//
// This is a no-op when no error is set ([IsError] returns false). It is
// particularly useful for surfacing the exact origin of an error in
// diagnostic or development responses without altering the error itself.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) InjectStackTrace() *wrapper {
	if !w.Available() || !w.IsError() {
		return w
	}
	trace := w.StackTrace()
	frames := make([]string, 0, len(trace))
	for _, f := range trace {
		if text, err := f.MarshalText(); err == nil && len(text) > 0 {
			frames = append(frames, string(text))
		}
	}
	return w.WithDebuggingKV("error_stack_trace", frames)
}

// ReleaseInjectStackTrace removes the "error_stack_trace" entry from the debug map of the [wrapper] instance.
//
// This function checks if debugging information is present in the [wrapper]. If it is,
// it deletes the "error_stack_trace" key from the `debug` map. The modified [wrapper]
// instance is then returned to allow method chaining.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseInjectStackTrace() *wrapper {
	if !w.Available() {
		return w
	}
	if w.IsDebuggingPresent() {
		delete(w.debug, "error_stack_trace")
	}
	return w
}

// WithDebuggingKV adds a key-value pair to the debugging information in the [wrapper] instance.
//
// This function checks if debugging information is already present. If it is not, it initializes
// an empty map. Then it adds the given key-value pair to the `debug` map and returns the modified
// [wrapper] instance to allow method chaining.
//
// Parameters:
//   - `key`: The key for the debugging information to be added.
//   - `value`: The value associated with the key to be added to the `debug` map.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithDebuggingKV(key string, value any) *wrapper {
	if !w.IsDebuggingPresent() {
		w.debug = make(map[string]any)
	}
	w.debug[key] = value
	return w
}

// WithDebuggingKVf adds a formatted key-value pair to the debugging information in the [wrapper] instance.
//
// This function creates a formatted string value using the provided `format` string and `args`,
// then delegates to `WithDebuggingKV` to add the resulting key-value pair to the `debug` map.
// It returns the modified [wrapper] instance for method chaining.
//
// Parameters:
//   - key: A string representing the key for the debugging information.
//   - format: A format string for constructing the value.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithDebuggingKVf(key string, format string, args ...any) *wrapper {
	return w.WithDebuggingKV(key, fmt.Sprintf(format, args...))
}

// WithApiVersion sets the API version in the [meta] field of the [wrapper] instance.
//
// This function checks if the [meta] information is present in the [wrapper]. If it is not,
// a new [meta] instance is created. Then, it calls the `WithApiVersion` method on the [meta]
// instance to set the API version.
//
// Parameters:
//   - `v`: A string representing the API version to set.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithApiVersion(v string) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithApiVersion(v)
	return w
}

// WithApiVersionf sets the API version in the [meta] field of the [wrapper] instance using a formatted string.
//
// This function ensures that the [meta] field in the [wrapper] is initialized. If the [meta]
// field is not present, a new [meta] instance is created using the `NewMeta` function.
// Once the [meta] instance is ready, it updates the API version using the `WithApiVersionf` method
// on the [meta] instance. The API version is constructed by interpolating the provided `format`
// string with the variadic arguments (`args`).
//
// Parameters:
//   - format: A format string used to construct the API version.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithApiVersionf(format string, args ...any) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithApiVersionf(format, args...)
	return w
}

// WithRequestID sets the request ID in the [meta] field of the [wrapper] instance.
//
// This function ensures that if [meta] information is not already set in the [wrapper], a new
// [meta] instance is created. Then, it calls the `WithRequestID` method on the [meta] instance
// to set the request ID.
//
// Parameters:
//   - `v`: A string representing the request ID to set.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithRequestID(v string) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithRequestID(v)
	return w
}

// WithRequestIDf sets the request ID in the [meta] field of the [wrapper] instance using a formatted string.
//
// This function ensures that the [meta] field in the [wrapper] is initialized. If the [meta] field
// is not already present, a new [meta] instance is created using the `NewMeta` function.
// Once the [meta] instance is ready, it updates the request ID by calling the `WithRequestIDf`
// method on the [meta] instance. The request ID is constructed using the provided `format` string
// and the variadic `args`.
//
// Parameters:
//   - format: A format string used to construct the request ID.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, allowing for method chaining.
func (w *wrapper) WithRequestIDf(format string, args ...any) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithRequestIDf(format, args...)
	return w
}

// RandRequestID generates and sets a random request ID in the [meta] field of the [wrapper] instance.
//
// This function checks if the [meta] field is present in the [wrapper]. If it is not,
// a new [meta] instance is created. Then, it calls the `RandRequestID` method on the [meta]
// instance to generate and set a random request ID.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) RandRequestID() *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.RandRequestID()
	return w
}

// RandDeltaValue generates and sets a random delta value in the [meta] field of the [wrapper] instance.
//
// This function checks if the [meta] field is present in the [wrapper]. If it is not,
// a new [meta] instance is created. Then, it calls the `RandDeltaValue` method on the [meta]
// instance to generate and set a random delta value.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) RandDeltaValue() *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.RandDeltaValue()
	w.meta.IncreaseDeltaCnt()
	return w
}

// IncreaseDeltaCnt increments the delta count in the [meta] field of the [wrapper] instance.
//
// This function ensures the [meta] field is present, creating a new instance if needed, and
// increments the delta count in the [meta] using the `IncreaseDeltaCnt` method.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) IncreaseDeltaCnt() *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.IncreaseDeltaCnt()
	return w
}

// DecreaseDeltaCnt decrements the delta count in the [meta] field of the [wrapper] instance.
//
// This function ensures the [meta] field is present, creating a new instance if needed, and
// decrements the delta count in the [meta] using the `DecreaseDeltaCnt` method.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) DecreaseDeltaCnt() *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.DecreaseDeltaCnt()
	return w
}

// WithLocale sets the locale in the [meta] field of the [wrapper] instance.
//
// This function ensures the [meta] field is present, creating a new instance if needed, and
// sets the locale in the [meta] using the `WithLocale` method.
//
// Parameters:
//   - `v`: A string representing the locale to set.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithLocale(v string) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithLocale(v)
	return w
}

// WithRequestedTime sets the requested time in the [meta] field of the [wrapper] instance.
//
// This function ensures that the [meta] field exists, and if not, creates a new one. It then
// sets the requested time in the [meta] using the `WithRequestedTime` method.
//
// The value is normalized to UTC; `meta.requested_time` is always serialized in UTC as
// RFC 3339 with a `Z` suffix (for example "2026-11-22T08:20:00Z").
//
// Parameters:
//   - `v`: A `time.Time` value representing the requested time (any location).
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithRequestedTime(v time.Time) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithRequestedTime(v)
	return w
}

// WithCustomFields sets the custom fields in the [meta] field of the [wrapper] instance.
//
// This function checks if the [meta] field is present. If not, it creates a new [meta] instance
// and sets the provided custom fields using the `WithCustomFields` method.
//
// Parameters:
//   - `values`: A map representing the custom fields to set in the [meta].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithCustomFields(values map[string]any) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithCustomFields(values)
	return w
}

// WithCustomFieldKV sets a specific custom field key-value pair in the [meta] field of the [wrapper] instance.
//
// This function ensures that if the [meta] field is not already set, a new [meta] instance is created.
// It then adds the provided key-value pair to the custom fields of [meta] using the `WithCustomFieldKV` method.
//
// Parameters:
//   - `key`: A string representing the custom field key to set.
//   - `value`: The value associated with the custom field key.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithCustomFieldKV(key string, value any) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithCustomFieldKV(key, value)
	return w
}

// WithCustomFieldKVf sets a specific custom field key-value pair in the [meta] field of the [wrapper] instance
// using a formatted value.
//
// This function constructs a formatted string value using the provided `format` string and arguments (`args`).
// It then calls the `WithCustomFieldKV` method to add or update the custom field with the specified key and
// the formatted value. If the [meta] field of the [wrapper] instance is not initialized, it is created
// before setting the custom field.
//
// Parameters:
//   - key: A string representing the key for the custom field.
//   - format: A format string to construct the value.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the modified [wrapper] instance, enabling method chaining.
func (w *wrapper) WithCustomFieldKVf(key string, format string, args ...any) *wrapper {
	if !w.IsMetaPresent() {
		w.meta = Meta()
	}
	w.meta.WithCustomFieldKVf(key, format, args...)
	return w
}

// WithPage sets the current page number in the wrapper's pagination.
//
// If the pagination object is not already initialized, it creates a new one
// using the `NewPagination` function. The specified page number is then
// applied to the pagination instance.
//
// Parameters:
//   - v: The page number to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithPage(v int) *wrapper {
	if !w.IsPagingPresent() {
		w.pagination = Pages()
	}
	w.pagination.WithPage(v)
	return w
}

// WithPerPage sets the number of items per page in the wrapper's pagination.
//
// If the pagination object is not already initialized, it creates a new one
// using the `NewPagination` function. The specified items-per-page value
// is then applied to the pagination instance.
//
// Parameters:
//   - v: The number of items per page to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithPerPage(v int) *wrapper {
	if !w.IsPagingPresent() {
		w.pagination = Pages()
	}
	w.pagination.WithPerPage(v)
	return w
}

// WithTotalPages sets the total number of pages in the wrapper's pagination.
//
// If the pagination object is not already initialized, it creates a new one
// using the `NewPagination` function. The specified total pages value
// is then applied to the pagination instance.
//
// Parameters:
//   - v: The total number of pages to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithTotalPages(v int) *wrapper {
	if !w.IsPagingPresent() {
		w.pagination = Pages()
	}
	w.pagination.WithTotalPages(v)
	return w
}

// WithTotalItems sets the total number of items in the wrapper's pagination.
//
// If the pagination object is not already initialized, it creates a new one
// using the `NewPagination` function. The specified total items value
// is then applied to the pagination instance.
//
// Parameters:
//   - v: The total number of items to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithTotalItems(v int) *wrapper {
	if !w.IsPagingPresent() {
		w.pagination = Pages()
	}
	w.pagination.WithTotalItems(v)
	return w
}

// WithIsLast sets whether the current page is the last one in the wrapper's pagination.
//
// If the pagination object is not already initialized, it creates a new one
// using the `NewPagination` function. The specified boolean value is then
// applied to indicate whether the current page is the last.
//
// Parameters:
//   - v: A boolean indicating whether the current page is the last.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithIsLast(v bool) *wrapper {
	if !w.IsPagingPresent() {
		w.pagination = Pages()
	}
	w.pagination.WithIsLast(v)
	return w
}

// WithCursorNext sets the next cursor value in the [wrapper]'s [cursor].
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified next cursor value is then
// applied to the cursor instance.
//
// Parameters:
//   - v: The next cursor value to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorNext(v string) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithNext(v)
	return w
}

// WithCursorPrev sets the previous cursor value in the [wrapper]'s [cursor].
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified previous cursor value is then
// applied to the cursor instance.
//
// Parameters:
//   - v: The previous cursor value to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorPrev(v string) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithPrevious(v)
	return w
}

// WithCursorNextF sets the next cursor value in the [wrapper]'s [cursor] using a formatted string.
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified next cursor value is then
// applied to the cursor instance using a formatted string.
//
// Parameters:
//   - format: A format string for constructing the next cursor value.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorNextF(format string, args ...any) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithNextF(format, args...)
	return w
}

// WithCursorPrevF sets the previous cursor value in the [wrapper]'s [cursor] using a formatted string.
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified previous cursor value is then
// applied to the cursor instance using a formatted string.
//
// Parameters:
//   - format: A format string for constructing the previous cursor value.
//   - args: A variadic list of arguments to be interpolated into the format string.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorPrevF(format string, args ...any) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithPreviousF(format, args...)
	return w
}

// WithCursorHasNext sets whether there is a next cursor available in the [wrapper]'s [cursor].
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified boolean value is then
// applied to indicate whether there is a next cursor available.
//
// Parameters:
//   - v: A boolean indicating whether there is a next cursor.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorHasNext(v bool) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithHasNext(v)
	return w
}

// WithCursorHasPrev sets whether there is a previous cursor available in the [wrapper]'s [cursor].
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified boolean value is then
// applied to indicate whether there is a previous cursor available.
//
// Parameters:
//   - v: A boolean indicating whether there is a previous cursor.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorHasPrev(v bool) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithHasPrevious(v)
	return w
}

// WithCursorLimit sets the limit for the number of items in the [wrapper]'s [cursor].
//
// If the cursor object is not already initialized, it creates a new one
// using the `[Cursors]` function. The specified limit value is then
// applied to the cursor instance.
//
// Parameters:
//   - v: An integer representing the limit for the number of items.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithCursorLimit(v int) *wrapper {
	if !w.IsCursorPresent() {
		w.cursor = Cursors()
	}
	w.cursor.WithLimit(v)
	return w
}

// WithReasonCode sets the reason code for the [wrapper]'s [reason] instance.
//
// If the reason object is not already initialized, it creates a new one
// using the `newReason` function. The specified reason code is then
// applied to the reason instance.
//
// Parameters:
//   - v: A [ReasonCode] representing the reason code to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithReasonCode(v ReasonCode) *wrapper {
	if !w.IsReasonPresent() {
		w.reason = NewReason()
	}
	w.reason.WithCode(v)
	return w
}

// WithReasonCategory sets the reason category for the [wrapper]'s [reason] instance.
//
// If the reason object is not already initialized, it creates a new one
// using the `newReason` function. The specified reason category is then
// applied to the reason instance.
//
// Parameters:
//   - v: A [ReasonCategory] representing the reason category to set.
//
// Returns:
//   - A pointer to the updated [wrapper] instance.
func (w *wrapper) WithReasonCategory(v ReasonCategory) *wrapper {
	if !w.IsReasonPresent() {
		w.reason = NewReason()
	}
	w.reason.WithCategory(v)
	return w
}

// WithSpan sets the span flag in the [wrapper] instance.
//
// This function checks if the [wrapper] instance is available. If it is, it sets the `span` field
// to the provided boolean value `v`. The `span` field can be used to indicate whether the response
// should include span information or not.
//
// Parameters:
//   - v: A boolean value indicating whether to include span information.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithSpan(v bool) *wrapper {
	if !w.Available() {
		return w
	}
	w.span = v
	return w
}

// EnableSpan is a convenience method that sets the span flag to true,
// indicating that the response should include span information.
//
// Returns:
//   - A pointer to the [wrapper] instance, enabling method chaining.
func (w *wrapper) EnableSpan() *wrapper {
	return w.WithSpan(true)
}

// DisableSpan is a convenience method that sets the span flag to false,
// indicating that the response should not include span information.
//
// Returns:
//   - A pointer to the [wrapper] instance, enabling method chaining.
func (w *wrapper) DisableSpan() *wrapper {
	return w.WithSpan(false)
}

// MustHash generates a hash value for the [wrapper] instance.
//
// This method generates a hash value for the [wrapper] instance using the `MustHash` method.
// If the [wrapper] instance is not available or the hash generation fails, it returns an error.
//
// Returns:
//   - A uint64 representing the hash value.
//   - An error if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) MustHash() (uint64, *wrapper) {
	if !w.Available() {
		return 0, w
	}
	h, err := hashy.Hash(w.StatusCode(), w.message, w.data, w.meta.Respond())
	if err != nil {
		return 0, New().
			WithHeader(InternalServerError).
			WithErrorAck(err).
			WithMessage("Failed to generate hash")
	}
	return h, New().
		WithHeader(OK).
		WithMessage("Successfully generated hash")
}

// MustHashBody generates a hash value for the body of the [wrapper] instance.
//
// This method generates a hash value for the body of the [wrapper] instance using the `Hash` method.
// If the [wrapper] instance is not available or the hash generation fails, it returns an error.
//
// Returns:
//   - A uint64 representing the hash value of the body.
//   - An error if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) MustHashBody() (uint64, *wrapper) {
	if !w.Available() {
		return 0, w
	}
	h, err := hashy.Hash(w.Body())
	if err != nil {
		return 0, New().
			InternalServerError().
			WithErrorAck(err).
			WithMessage("Failed to generate body hash")
	}
	return h, New().
		OK().
		WithMessage("Successfully generated body hash")
}

// MustHash256 generates a hash string for the [wrapper] instance.
//
// This method concatenates the values of the `statusCode`, `message`, `data`, and [meta] fields
// into a single string and then computes a hash of that string using the `strutil.MustHash256` function.
// The resulting hash string can be used for various purposes, such as caching or integrity checks.
func (w *wrapper) MustHash256() (string, *wrapper) {
	if !w.Available() {
		return "", w
	}
	h, err := hashy.Hash256(w.StatusCode(), w.message, w.data, w.meta.Respond())
	if err != nil {
		return "", New().
			InternalServerError().
			WithErrorAck(err).
			WithMessage("Failed to generate hash")
	}
	return h, New().
		OK().
		WithMessage("Successfully generated hash")
}

// MustHash256Body generates a SHA-256 hash string for the body of the [wrapper] instance.
//
// This method computes a SHA-256 hash of the body content of the [wrapper] instance.
// If the [wrapper] instance is not available or the hash generation fails, it returns an empty string and an error wrapper.
//
// Returns:
//   - A string representing the SHA-256 hash of the body.
//   - A pointer to the [wrapper] instance indicating success or failure.
func (w *wrapper) MustHash256Body() (string, *wrapper) {
	if !w.Available() {
		return "", w
	}
	h, err := hashy.Hash256(w.Body())
	if err != nil {
		return "", New().
			InternalServerError().
			WithErrorAck(err).
			WithMessage("Failed to generate body hash 256")
	}
	return h, New().
		OK().
		WithMessage("Successfully generated body hash 256")
}

// This method generates a hash value for the [wrapper] instance using the `Hash` method.
// If the [wrapper] instance is not available or the hash generation fails, it returns an empty string.
//
// Returns:
//   - A string representing the hash value.
//   - An empty string if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) Hash() uint64 {
	hash, _w := w.MustHash()
	if _w.IsError() {
		return 0
	}
	return hash
}

// HashBody generates a hash value for the body of the [wrapper] instance.
//
// This method generates a hash value for the body of the [wrapper] instance using the `MustHashBody` method.
// If the [wrapper] instance is not available or the hash generation fails, it returns 0.
//
// Returns:
//   - A uint64 representing the hash value of the body.
//   - 0 if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) HashBody() uint64 {
	h, _w := w.MustHashBody()
	if _w.IsError() {
		return 0
	}
	return h
}

// Hash256 generates a hash string for the [wrapper] instance.
//
// This method generates a hash string for the [wrapper] instance using the `Hash256` method.
// If the [wrapper] instance is not available or the hash generation fails, it returns an empty string.
//
// Returns:
//   - A string representing the hash value.
//   - An empty string if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) Hash256() string {
	hash, _w := w.MustHash256()
	if _w.IsError() {
		return ""
	}
	return hash
}

// Hash256Body generates a SHA-256 hash string for the body of the [wrapper] instance.
//
// This method computes a SHA-256 hash of the body content of the [wrapper] instance.
// If the [wrapper] instance is not available or the hash generation fails, it returns an empty string.
//
// Returns:
//   - A string representing the SHA-256 hash of the body.
//   - An empty string if the [wrapper] instance is not available or the hash generation fails.
func (w *wrapper) Hash256Body() string {
	h, _w := w.MustHash256Body()
	if _w.IsError() {
		return ""
	}
	return h
}

// WithStreaming enables streaming mode for the wrapper and returns a streaming wrapper for enhanced data transfer capabilities.
//
// This function is the primary entry point for activating streaming functionality on an existing wrapper instance.
// It creates a new StreamingWrapper that preserves the metadata and context of the original wrapper while adding
// streaming-specific features such as chunk-based transfer, compression, progress tracking, and bandwidth throttling.
// The returned StreamingWrapper allows for method chaining to configure streaming parameters before initiating transfer.
//
// Parameters:
//   - reader: An io.Reader implementation providing the source data stream (e.g., *os.File, *http.Response.Body, *bytes.Buffer).
//     Cannot be nil; streaming will fail if no valid reader is provided.
//   - config: A *StreamConfig containing streaming configuration options (chunk size, compression, strategy, concurrency).
//     If nil, a default configuration is automatically created with sensible defaults:
//   - ChunkSize: 65536 bytes (64KB)
//   - Strategy: STRATEGY_BUFFERED (balanced throughput and memory)
//   - Compression: COMP_NONE
//   - MaxConcurrentChunks: 4
//
// Returns:
//   - A pointer to a new StreamingWrapper instance that wraps the original wrapper.
//   - The StreamingWrapper preserves all metadata from the original wrapper.
//   - If the receiver wrapper is nil, creates a new default wrapper before enabling streaming.
//   - The returned StreamingWrapper can be chained with configuration methods before calling Start().
//
// Example:
//
//	file, _ := os.Open("large_file.bin")
//	defer file.Close()
//
//	// Simple streaming with defaults
//	result := replify.New().
//	    WithStatusCode(200).
//	    WithPath("/api/download/file").
//	    WithStreaming(file, nil).
//	    WithChunkSize(1024 * 1024).
//	    WithCompressionType(COMP_GZIP).
//	    WithCallback(func(p *StreamProgress, err error) {
//	        if err == nil {
//	            fmt.Printf("Transferred: %.2f MB / %.2f MB\n",
//	                float64(p.TransferredBytes) / 1024 / 1024,
//	                float64(p.TotalBytes) / 1024 / 1024)
//	        }
//	    }).
//	    Start(context.Background()).
//	    WithMessage("File transfer completed")
//
// See Also:
//   - AsStreaming: Simplified version with default configuration
//   - Start: Initiates the streaming operation
//   - WithChunkSize: Configures chunk size
//   - WithCompressionType: Enables data compression
func (w *wrapper) WithStreaming(reader io.Reader, config *StreamConfig) *StreamingWrapper {
	if w == nil {
		return NewStreaming(reader, config)
	}
	if config == nil {
		config = NewStreamConfig()
	}

	sw := NewStreaming(reader, config)
	// Copy existing wrapper metadata
	sw.wrapper = w
	sw.wrapper.WithMessage("Streaming mode enabled")

	return sw
}

// AsStreaming converts a regular wrapper instance into a streaming-enabled response with default configuration.
//
// This function provides a simplified, one-line alternative to WithStreaming for common streaming scenarios.
// It automatically creates a new wrapper if the receiver is nil and applies default streaming configuration,
// eliminating the need for manual configuration object creation. This is ideal for quick implementations where
// standard settings (64KB chunks, buffered strategy, no compression) are acceptable.
//
// Parameters:
//   - reader: An io.Reader implementation providing the source data stream (e.g., *os.File, *http.Response.Body, *bytes.Buffer).
//     Cannot be nil; streaming will fail if no valid reader is provided.
//
// Returns:
//   - A pointer to a new StreamingWrapper instance configured with default settings:
//   - ChunkSize: 65536 bytes (64KB)
//   - Strategy: STRATEGY_BUFFERED
//   - Compression: COMP_NONE
//   - MaxConcurrentChunks: 4
//   - UseBufferPool: true
//   - ReadTimeout: 30 seconds
//   - WriteTimeout: 30 seconds
//   - If the receiver wrapper is nil, automatically creates a new wrapper before enabling streaming.
//   - Returns a StreamingWrapper ready for optional configuration before calling Start().
//
// Example:
//
//	// Minimal streaming setup with defaults - best for simple file downloads
//	file, _ := os.Open("document.pdf")
//	defer file.Close()
//
//	result := replify.New().
//	    WithStatusCode(200).
//	    WithPath("/api/download/document").
//	    AsStreaming(file).
//	    WithTotalBytes(fileSize).
//	    Start(context.Background())
//
//	// Or without creating a new wrapper first
//	result := (*wrapper)(nil).
//	    AsStreaming(file).
//	    Start(context.Background())
//
// Comparison:
//
//	// Using AsStreaming (simple, defaults only)
//	streaming := response.AsStreaming(reader)
//
//	// Using WithStreaming (more control)
//	streaming := response.WithStreaming(reader, &StreamConfig{
//	    ChunkSize:           512 * 1024,
//	    Compression:         COMP_GZIP,
//	    MaxConcurrentChunks: 8,
//	})
//
// See Also:
//   - WithStreaming: For custom streaming configuration
//   - NewStreamConfig: To create custom configuration objects
//   - Start: Initiates the streaming operation
//   - WithCallback: Adds progress tracking after AsStreaming
func (w *wrapper) AsStreaming(reader io.Reader) *StreamingWrapper {
	if w == nil {
		w = New()
	}
	return w.WithStreaming(reader, NewStreamConfig())
}

// Respond generates a map representation of the [wrapper] instance.
//
// This method collects various fields of the [wrapper] (e.g., `data`, [header], [meta], etc.)
// and organizes them into a key-value map. Only non-nil or meaningful fields are added
// to the resulting map to ensure a clean and concise response structure.
//
// Fields included in the response:
//   - `data`: The primary data payload, if present.
//   - `headers`: The structured header details, if present.
//   - [meta]: Metadata about the response, if present.
//   - [pagination]: Pagination details, if applicable.
//   - `debug`: Debugging information, if provided.
//   - `total`: Total number of items, only if it has been set (see [wrapper.IsTotalPresent]).
//   - `status_code`: The HTTP status code, if greater than 0.
//   - `message`: A descriptive message, if not empty.
//   - `path`: The request path, if not empty.
//
// # Caching
//
// The result is cached and reused as long as the wrapper's state does not
// change. Cache validity is checked with a hash that covers all nine output
// fields. The hash is computed before any mutex is acquired, so concurrent
// readers only contend on the brief cache-read/write critical sections—not on
// the (potentially expensive) hash or build steps.
//
// # Thread-safety
//
// Safe for concurrent use. Multiple goroutines may call Respond on the same
// wrapper simultaneously; at most one will execute build() for any given state.
//
// Returns:
//   - A `map[string]interface{}` containing the structured response data.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned (cached) map; the map itself is never cleared or reused.
func (w *wrapper) Respond() map[string]any {
	if !w.Available() {
		return nil
	}

	// Compute the hash BEFORE taking any lock.
	// Fields are immutable after construction, so this concurrent read is safe.
	// Keeping the potentially-expensive hash computation outside the lock
	// prevents readers from blocking each other.
	w.autoAdjust()
	hash := w.hash256Complex()

	// Fast path: check cache under read lock.
	w.mu.RLock()
	if w.cacheHash == hash && w.cachedWrap != nil {
		cached := w.cachedWrap
		w.mu.RUnlock()
		return cached
	}
	w.mu.RUnlock()

	// Slow path: acquire write lock, double-check, then rebuild.
	// The hash was computed from immutable fields, so it is stable across the
	// gap between the two lock acquisitions; no recomputation is needed.
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.cacheHash == hash && w.cachedWrap != nil {
		return w.cachedWrap
	}

	response := w.build()
	w.cachedWrap = response
	w.cacheHash = hash
	return response
}

// RespondIgnoring returns the structured response data while ignoring the specified top-level fields.
//
// Parameters:
//   - level1fields: A variadic list of pointers to strings representing the top-level fields to ignore in the response.
//
// Returns:
//   - A [map[string]interface{}] containing the structured response data with the specified fields removed.
//
// Pooling: it is built from [wrapper.Respond]; see the note there.
func (w *wrapper) RespondIgnoring(level1fields ...string) map[string]any {
	if len(level1fields) == 0 {
		return w.Respond()
	}
	// Respond() returns the shared cached map; clone it so deleting fields
	// below doesn't mutate the cache backing future Respond()/JSON() calls.
	src := w.Respond()
	m := make(map[string]any, len(src))
	maps.Copy(m, src)
	for _, field := range level1fields {
		if strutil.IsEmpty(field) {
			continue
		}
		delete(m, field)
	}
	return m
}

// R represents a wrapper around the main [wrapper] struct. It is used as a high-level
// abstraction to provide a simplified interface for handling API responses.
// The `R` type allows for easier manipulation of the wrapped data, metadata, and other
// response components, while maintaining the flexibility of the underlying [wrapper] structure.
//
// Example usage:
//
//	var response replify.R = replify.New().Reply()
//	fmt.Println(response.JSON())  // Prints the wrapped response details, including data, headers, and metadata.
//
// Pooling: the returned [R] points at this wrapper, so it must not be used after [wrapper.Release].
func (w *wrapper) Reply() R {
	w.autoAdjust()
	return R{wrapper: w}
}

// ReplyPtr returns a pointer to a new R instance that wraps the current [wrapper].
//
// This method creates a new `R` struct, initializing it with the current [wrapper] instance,
// and returns a pointer to this new `R` instance. This allows for easier manipulation
// of the wrapped data and metadata through the `R` abstraction.
//
// Returns:
//   - A pointer to an `R` struct that wraps the current [wrapper] instance.
//
// Example usage:
//
//	var responsePtr *replify.R = replify.New().ReplyPtr()
//	fmt.Println(responsePtr.JSON())  // Prints the wrapped response details, including data, headers, and metadata.
//
// Pooling: the returned [R] points at this wrapper, so it must not be used after [wrapper.Release].
func (w *wrapper) ReplyPtr() *R {
	w.autoAdjust()
	return &R{wrapper: w}
}

// JSON serializes the [wrapper] instance into a compact JSON string.
//
// This function uses the `encoding.JSON` utility to generate a JSON representation
// of the [wrapper] instance. The output is a compact JSON string with no additional
// whitespace or formatting.
//
// Note: this is the full response envelope (data, header, message, meta, signature, etc.),
// not the value signed/verified by the Apply/Verify signature family — see [SignaturePayload]
// for that.
//
// Returns:
//   - A compact JSON string representation of the [wrapper] instance.
func (w *wrapper) JSON() string {
	return jsonpass(w.Respond())
}

// JSONIgnoring serializes the [wrapper] instance into a JSON string while ignoring the specified fields at the given top-level.
//
// Parameters:
//   - level1fields: A variadic list of pointers to strings representing the fields to be ignored at specific top-levels in the JSON structure.
//
// Returns:
//   - A JSON string representation of the [wrapper] instance with the specified fields ignored.
func (w *wrapper) JSONIgnoring(level1fields ...string) string {
	return jsonpass(w.RespondIgnoring(level1fields...))
}

// JSONPretty serializes the [wrapper] instance into a prettified JSON string.
//
// This function uses the `encoding.JSONPretty` utility to generate a JSON representation
// of the [wrapper] instance. The output is a human-readable JSON string with
// proper indentation and formatting for better readability.
//
// Returns:
//   - A prettified JSON string representation of the [wrapper] instance.
func (w *wrapper) JSONPretty() string {
	return jsonpretty(w.Respond())
}

// JSONPrettyIgnoring serializes the [wrapper] instance into a prettified JSON string while ignoring the specified fields at the given top-level.
//
// Parameters:
//   - level1fields: A variadic list of strings representing the fields to be ignored at specific top-levels in the JSON structure.
//
// Returns:
//   - A prettified JSON string representation of the [wrapper] instance with the specified fields ignored.
func (w *wrapper) JSONPrettyIgnoring(level1fields ...string) string {
	return jsonpretty(w.RespondIgnoring(level1fields...))
}

// JSONBytes serializes the [wrapper] instance into a JSON byte slice.
//
// This function first checks if the [wrapper] is available and if the body data is a valid JSON string using `IsJSONBody()`.
// If both conditions are met, it returns the JSON byte slice. Otherwise, it returns an empty byte slice.
//
// Note: this is the full response envelope, not the value signed/verified by the Apply/Verify
// signature family — see [SignaturePayload] for that.
//
// Returns:
//   - A byte slice containing the JSON representation of the [wrapper] instance.
//   - An empty byte slice if the [wrapper] is not available or the body data is not a valid JSON string.
func (w *wrapper) JSONBytes() []byte {
	return []byte(w.JSON())
}

// JSONBytesIgnoring serializes the [wrapper] instance into a JSON byte slice while ignoring the specified fields at the given top-level.
//
// Note: this ignores top-level envelope fields (e.g. "signature", "header") for the full response
// output; it is unrelated to the ignoringJSONfields accepted by the Apply/Verify signature family,
// which instead ignore fields inside the body payload itself — see [SignaturePayload].
//
// Parameters:
//   - level1fields: A variadic list of strings representing the fields to be ignored at specific top-levels in the JSON structure.
//
// Returns:
//   - A byte slice containing the JSON representation of the [wrapper] instance with the specified fields ignored.
func (w *wrapper) JSONBytesIgnoring(level1fields ...string) []byte {
	return []byte(w.JSONIgnoring(level1fields...))
}

// String returns a string representation of the [wrapper] instance.
//
// This method constructs a human-readable string representation of the [wrapper] instance by concatenating
// the values of various fields (e.g., `status_code`, `message`, `data`, `headers`, etc.) into a single string.
// Each field is included in the output only if it is present and meaningful (e.g., non-empty strings, non-nil values).
// The resulting string provides a concise summary of the [wrapper]'s state, which can be useful for logging or debugging purposes.
//
// Returns:
//   - A string representation of the [wrapper] instance, including relevant fields such as status code, message, data, headers, metadata, pagination, debugging information, total count, and path.
func (w *wrapper) String() string {
	w.autoAdjust()
	sw := strchain.New()
	if w.IsStatusCodePresent() {
		sw.AppendF("status_code=%q", w.StatusText()).Space()
	}
	if strutil.IsNotEmpty(w.path) {
		sw.AppendF("path=%q", w.path).Space()
	}
	if strutil.IsNotEmpty(w.message) {
		sw.AppendF("message=%q", w.scrubbedMessage()).Space()
	}
	if w.IsError() {
		sw.AppendF("error=%q", w.Error()).Space()
	}
	if w.IsBodyPresent() && !w.skipBody {
		sw.AppendF("data=%v", w.BodyString()).Space()
	}
	if w.IsTotalPresent() {
		sw.AppendF("total=%d", w.Total()).Space()
	}
	if w.IsPagingPresent() {
		sw.AppendF("pagination=%q", w.pagination.String()).Space()
	}
	if w.IsMetaPresent() {
		sw.AppendF("meta=%q", w.scrubbedMetaString()).Space()
	}
	if w.IsHeaderPresent() {
		sw.AppendF("header=%q", w.header.String()).Space()
	}
	if w.IsDebuggingPresent() {
		sw.AppendF("debug=%q", conv.StringOrEmpty(w.scrubbedDebug())).Space()
	}
	if w.IsCursorPresent() {
		sw.AppendF("cursor=%q", w.cursor.String()).Space()
	}
	if w.IsIssuePresent() {
		sw.AppendF("issue=%q", w.scrubbedIssueString()).Space()
	}
	if w.IsLinksPresent() {
		sw.AppendF("links=%q", w.links.String()).Space()
	}
	if w.IsSignaturePresent() {
		sw.AppendF("signature=%q", w.signature.String()).Space()
	}
	if w.IsReasonPresent() {
		sw.AppendF("reason=%q", w.reason.String()).Space()
	}
	return sw.String()
}

// UnidecodeBody returns a transliterated version of the [wrapper]'s body content.
//
// This method uses the [translit.Unidecode] function to convert the body content into a
// plain ASCII representation, which can be useful for logging, debugging, or displaying
// content in environments that do not support Unicode.
//
// If the body is not present, it returns an empty string. If the body is JSON, it
// first serializes the JSON content before applying transliteration.
//
// Returns:
//   - A string containing the transliterated body content, or an empty string if the body is not present.
func (w *wrapper) UnidecodeBody() string {
	if !w.IsBodyPresent() {
		return ""
	}
	if w.IsJSONBody() {
		return translit.Unidecode(w.JSON())
	}
	return translit.Unidecode(w.BodyString())
}

// File sets the file path in the [wrapper] instance.
//
// This method allows the user to specify a file path associated with the response.
// It updates the `filepath` field of the [wrapper] instance with the provided path.
//
// Parameters:
//   - `filepath`: A string representing the file path to set, which will be used to locate the file to be sent in the response.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (r *wrapper) File(filepath string) *wrapper {
	if !r.Available() {
		return r
	}
	r.filepath = filepath
	return r
}

// Filename sets the filename for the response in the [wrapper] instance.
//
// This method allows the user to specify a filename associated with the response.
// It updates the `filename` field of the [wrapper] instance with the provided value.
//
// Parameters:
//   - `filename`: A string representing the filename to set, which will be used in the [Content-Disposition] header of the response.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (r *wrapper) Filename(filename string) *wrapper {
	if !r.Available() {
		return r
	}
	r.filename = filename
	return r
}

// FileAttachment sets the file path and filename in the [wrapper] instance.
//
// This method allows the user to specify a file path and a filename associated with the response.
// It updates the `filepath` and `filename` fields of the [wrapper] instance with the provided values.
//
// Parameters:
//   - `filepath`: A string representing the file path to set, which will be used to locate the file to be sent in the response.
//   - `filename`: A string representing the filename to set, which will be used in the [Content-Disposition] header of the response.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (r *wrapper) FileAttachment(filepath string, filename string) *wrapper {
	if !r.Available() {
		return r
	}
	r.filepath = filepath
	r.filename = filename
	return r
}

// Binary sets the binary data in the [wrapper] instance.
//
// This method allows the user to specify binary data associated with the response.
// It updates the `data` field of the [wrapper] instance with the provided byte slice.
//
// Parameters:
//   - `data`: An `any` type representing the binary data to set.
//     It must be a byte slice (`[]byte`) or a type that can be converted to a byte slice.
//     If the provided data is not binary, an error acknowledgment will be generated.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (r *wrapper) Binary(data any) *wrapper {
	if !r.Available() {
		return r
	}
	// nil is treated as an empty byte slice
	if data == nil {
		r.data = []byte(nil)
		return r
	}
	if _, ok := data.([]byte); !ok {
		typename := reflect.TypeOf(data).String()

		r.WithHeader(UnprocessableEntity).
			WithMessage("response body must be a binary byte slice").
			WithErrorAck(NewErrorf("data is not binary, got %s", typename)).
			WithDebuggingKV("data_type", typename)
		return r
	}
	r.data = data
	return r
}

// Issue returns the API-facing [issue] for this [wrapper]'s current error, or
// nil when no error is present. Use this — never the internal `errors`
// field — when surfacing failure details to API consumers.
//
// Pooling: [wrapper.Release] only drops the wrapper's reference to the returned value; the value itself is never modified or reused.
func (w *wrapper) Issue() *issue {
	if !w.Available() || !w.IsError() {
		return nil
	}
	w.autoAdjust()
	if w.errors == nil {
		return nil
	}
	return NewIssue(w.errors)
}

// WithIssue attaches the provided [issue] instance to the [wrapper], replacing any existing issue.
//
// Parameters:
//   - i: A pointer to the [issue] instance to attach.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithIssue(i *issue) *wrapper {
	if i == nil {
		return w
	}
	w.issue = i
	return w
}

// AutoIssue computes the [issue] for this [wrapper]'s current error (if any)
// and attaches it to the [wrapper]. It is a no-op when no error is present.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) AutoIssue() *wrapper {
	if !w.Available() || !w.IsError() {
		return w
	}
	if w.IsIssuePresent() {
		return w
	}
	issue := w.Issue()
	return w.WithIssue(issue)
}

// WithLinks attaches the provided [links] collection to the [wrapper], replacing any existing links.
// It also resets the cached response data to ensure consistency.
//
// Parameters:
//   - ls: A pointer to the [links] instance to attach.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithLinks(ls *links) *wrapper {
	if !w.Available() || ls == nil {
		return w
	}
	w.links = ls
	w.resetCache()
	return w
}

// WithLink attaches a single link to the [wrapper]'s [links] collection, resolving the URL against the stored HTTP request if available.
// It also resets the cached response data to ensure consistency.
//
// Parameters:
//   - rel: The relation type of the link (e.g., "self", "next").
//   - href: The URL of the link, which will be resolved to an absolute URL if a stored HTTP request is present.
//   - method: Optional HTTP method(s) associated with the link.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithLink(rel string, href string, method ...string) *wrapper {
	if !w.Available() {
		return w
	}
	if !w.IsLinksPresent() {
		w.links = Links()
	}

	// If we have a stored request, resolve to absolute URL
	resolvedHref := href
	if w.request != nil {
		resolvedHref = resolveURL(w.request, href)
	}
	w.links.WithLink(rel, resolvedHref, method...)
	w.resetCache()
	return w
}

// WithLinkObject attaches a single [link] object to the [wrapper]'s [links] collection under the specified relation type.
// It also resets the cached response data to ensure consistency.
//
// Parameters:
//   - rel: The relation type of the link (e.g., "self", "next").
//   - lnk: A pointer to the [link] instance to attach.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithLinkObject(rel string, lnk *link) *wrapper {
	if !w.Available() || lnk == nil {
		return w
	}
	if !w.IsLinksPresent() {
		w.links = Links()
	}
	w.links.WithLinkObject(rel, lnk)
	w.resetCache()
	return w
}

// WithRequest stores the [http.Request] for automatic URL resolution in links.
// This is useful for generating absolute URLs in HATEOAS links.
//
// Parameters:
//   - r: The [http.Request] to store for URL resolution
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
//
// Example:
//
//	func GetOrder(w http.ResponseWriter, r *http.Request) {
//	    replify.New().
//	        WithRequest(r).
//	        WithLink("self", r.URL.Path).
//	        Write(w)
//	}
func (w *wrapper) WithRequest(r *http.Request) *wrapper {
	if !w.Available() || r == nil {
		return w
	}
	w.request = r
	w.WithMetaFromRequest(r) // Extract and apply metadata from the request to the wrapper's meta field.
	w.WithPathFromRequest(r) // Set the wrapper's path field based on the request's URL path.

	// If we already have a "self" link with relative path, resolve it
	// Attempt to resolve the "self" link to an absolute URL if it is currently relative.
	// This ensures that the "self" link always points to an absolute URL based on the stored request.
	if w.IsLinksPresent() {
		if selfLink := w.links.Link("self"); selfLink != nil {
			// If the "self" link is relative, resolve it to an absolute URL using the stored request.
			if !strings.HasPrefix(selfLink.Href(), "http://") && !strings.HasPrefix(selfLink.Href(), "https://") {
				selfLink.
					WithHref(resolveURL(r, selfLink.Href())). // Resolve the "self" link to an absolute URL based on the stored request
					WithMethod(r.Method)                      // Set the method to the request's method
			}
		}
	}
	return w
}

// WithSelf attaches a "self" link to the [wrapper]'s [links] collection.
// It attempts to resolve the URL using the provided [http.Request] or the stored request.
// If no request is available, it falls back to the [wrapper]'s path field.
//
// Parameters:
//   - r: Optional [http.Request] to use for URL resolution.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithSelf(r ...*http.Request) *wrapper {
	if !w.Available() {
		return w
	}

	var request *http.Request
	if len(r) > 0 && r[0] != nil {
		request = r[0]
	} else {
		request = w.request
	}

	if request != nil {
		return w.WithLink("self", request.URL.Path)
	}

	// Fallback to path field if set
	if strutil.IsNotEmpty(w.path) {
		return w.WithLink("self", w.path)
	}
	return w
}

// WithSignature attaches a [signature] to the [wrapper].
// If the provided [signature] is nil or the [wrapper] is not available, it returns the [wrapper] unchanged.
//
// Parameters:
//   - signature: The [signature] instance to attach to the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithSignature(signature *signature) *wrapper {
	if !w.Available() || signature == nil {
		return w
	}
	w.signature = signature
	return w
}

// WithReason attaches a [reason] to the [wrapper].
// If the provided [reason] is nil or the [wrapper] is not available, it returns the [wrapper] unchanged.
//
// Parameters:
//   - r: The [reason] instance to attach to the [wrapper].
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) WithReason(r *reason) *wrapper {
	if !w.Available() || r == nil {
		return w
	}
	w.reason = r
	w.resetCache()
	return w
}

// ReleaseIssue detaches the current [issue] from the [wrapper], effectively clearing any associated issue.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseIssue() *wrapper {
	if !w.Available() {
		return w
	}
	w.issue = nil
	w.resetCache()
	return w
}

// ReleaseCursor detaches the current cursor from the [wrapper], effectively clearing any associated cursor.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseCursor() *wrapper {
	if !w.Available() {
		return w
	}
	w.cursor = nil
	w.resetCache()
	return w
}

// ReleaseDebug detaches the current debugging information from the [wrapper], effectively clearing any associated debug data.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseDebug() *wrapper {
	if !w.Available() {
		return w
	}
	w.debug = nil
	w.resetCache()
	return w
}

// ReleaseLinks detaches all links from the [wrapper], effectively clearing the [links] collection.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseLinks() *wrapper {
	if !w.Available() {
		return w
	}
	w.links = nil
	w.resetCache()
	return w
}

// ReleaseSignature detaches the current signature from the [wrapper], effectively clearing any associated signature.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseSignature() *wrapper {
	if !w.Available() {
		return w
	}
	w.signature = nil
	w.resetCache()
	return w
}

// ReleaseReason detaches the current reason from the [wrapper], effectively clearing any associated reason.
//
// Returns:
//   - A pointer to the modified [wrapper] instance (enabling method chaining).
func (w *wrapper) ReleaseReason() *wrapper {
	if !w.Available() {
		return w
	}
	w.reason = nil
	w.resetCache()
	return w
}

/////////////////////////////////////////////////////////////////////////////////
//
// Section: Signature Application
// This section contains methods related to applying and managing signatures within the [wrapper] type.
//
/////////////////////////////////////////////////////////////////////////////////

// signatureEnvelopeFields returns ignoringJSONfields with "signature" guaranteed to be present.
//
// The "signature" envelope field does not exist yet at signing time and is self-referential (it
// cannot cover itself), so it must always be excluded from the signed bytes regardless of what the
// caller passes — otherwise a signature attached between Apply and a later Verify call would make
// the recomputed body diverge from what was actually signed.
func signatureEnvelopeFields(ignoringJSONfields []string) []string {
	return append(append([]string{}, ignoringJSONfields...), "signature")
}

// ApplySignature generates a signature for the current wrapper's body using the provided [SignatureConfig]
// and applies it to the wrapper. If any errors occur during signature generation, the wrapper remains unchanged.
//
// Parameters:
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when generating the signature.
//
// Returns:
//   - The current [wrapper] instance with the applied signature, if successful.
//
// Example:
//
//	w1 := replify.New()
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	w1.ApplySignature(signatureConfig, "signature")
//	w1.Logging()
func (w *wrapper) ApplySignature(config *SignatureConfig, ignoringJSONfields ...string) *wrapper {
	if !w.Available() {
		return w
	}
	if w.IsError() {
		slogger.Warnf("ApplySignature can not be executed, caused by an error in the chaining process before this point, so the signature will not be applied")
		return w
	}

	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	signature, wv := GenerateSignature(config, body)

	// On failure only: reflect the outcome on the wrapper's header/message. On success, leave
	// header/message untouched — mutating them here would change the envelope after it was
	// signed, making the next Verify call recompute different bytes than what was actually signed.
	if wv.IsError() {
		w.WithHeader(wv.Header()).WithMessage(wv.Message())
		if wv.IsErrorPresent() {
			w.WithErrorAck(wv.Cause())
		}
		return w
	}
	w.signature = signature
	w.resetCache() // Reset the cached JSON representation to reflect the updated signature.
	return w
}

// ApplySignatureFromRequest applies a signature to the current [wrapper] instance based on the provided HTTP request and [SignatureConfig].
//
// Parameters:
//   - r: The HTTP request containing the headers to be signed.
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when generating the signature.
//
// Returns:
//   - The current [wrapper] instance with the applied signature, if successful.
//
// Example:
//
//	w1 := replify.New()
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	w1.ApplySignatureFromRequest(r, signatureConfig, "fieldToIgnore")
//	w1.Logging()
func (w *wrapper) ApplySignatureFromRequest(r *http.Request, config *SignatureConfig, ignoringJSONfields ...string) *wrapper {
	if !w.Available() {
		return w
	}
	if w.IsError() {
		slogger.Warnf("ApplySignatureFromRequest can not be executed, caused by an error in the chaining process before this point, so the signature will not be applied")
		return w
	}

	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	signature, wv := GenerateSignatureFromRequest(r, config, body)

	// On failure only: reflect the outcome on the wrapper's header/message. On success, leave
	// header/message untouched — mutating them here would change the envelope after it was
	// signed, making the next Verify call recompute different bytes than what was actually signed.
	if wv.IsError() {
		w.WithHeader(wv.Header()).WithMessage(wv.Message())
		if wv.IsErrorPresent() {
			w.WithErrorAck(wv.Cause())
		}
		return w
	}
	w.signature = signature
	w.resetCache() // Reset the cached JSON representation to reflect the updated signature.
	return w
}

// ApplySignatureHeader applies the generated signature to the HTTP response headers.
// It generates the signature based on the current wrapper's JSON body, ignoring the specified JSON fields.
//
// Parameters:
//   - rw: The HTTP response writer to which the signature headers will be added.
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when generating the signature.
//
// Returns:
//   - The current [wrapper] instance with the applied signature, if successful.
//
// Example:
//
//	w1 := replify.New()
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	w1.ApplySignatureHeader(rw, signatureConfig, "fieldToIgnore")
//	w1.Logging()
func (w *wrapper) ApplySignatureHeader(rw http.ResponseWriter, config *SignatureConfig, ignoringJSONfields ...string) *wrapper {
	if !w.Available() {
		return w
	}
	if w.IsError() {
		slogger.Warnf("ApplySignatureHeader can not be executed, caused by an error in the chaining process before this point, so the signature will not be applied")
		return w
	}

	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	signature, wv := GenerateSignatureFromRequest(&http.Request{Header: rw.Header()}, config, body)

	// On failure only: reflect the outcome on the wrapper's header/message. On success, leave
	// header/message untouched — mutating them here would change the envelope after it was
	// signed, making the next Verify call recompute different bytes than what was actually signed.
	if wv.IsError() {
		w.WithHeader(wv.Header()).WithMessage(wv.Message())
		if wv.IsErrorPresent() {
			w.WithErrorAck(wv.Cause())
		}
		return w
	}
	w.signature = signature
	w.resetCache() // Reset the cached JSON representation to reflect the updated signature.

	// Apply the signature to the response headers.
	rw.Header().Add(HeaderXSignature.String(), signature.Value())
	rw.Header().Add(HeaderXSignatureAlgorithm.String(), signature.Algorithm().String())
	if signature.IsTimestampPresent() {
		rw.Header().Add(HeaderXSignatureTimestamp.String(), conv.StringOrEmpty(signature.Timestamp()))
	}
	if signature.IsNoncePresent() {
		rw.Header().Add(HeaderXSignatureNonce.String(), signature.Nonce())
	}
	return w
}

/////////////////////////////////////////////////////////////////////////////////
//
// Section: Signature Verification
// This section contains methods related to verifying signatures previously applied to the
// [wrapper] type, calling into the core [VerifySignature] / [VerifySignatureFromRequest]
// functions in signature.go to perform the actual cryptographic checks.
//
/////////////////////////////////////////////////////////////////////////////////

// VerifySignature verifies the [signature] already attached to the current wrapper (via
// [ApplySignature], [WithSignature], or a prior verification) against the wrapper's own body,
// using the given [SignatureConfig]. The wrapper's header/message are updated to reflect the
// verification outcome, but the primary result is the returned boolean.
//
// Parameters:
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when recomputing the signature.
//
// Returns:
//   - true if a signature is attached to the wrapper and it is valid for the wrapper's current
//     body and the given config; false otherwise (including when no signature is attached).
//
// Example:
//
//	w1 := replify.New().WithBody(payload).WithSignature(provided)
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	if w1.VerifySignature(signatureConfig, "signature") {
//	    // signature is valid
//	}
func (w *wrapper) VerifySignature(config *SignatureConfig, ignoringJSONfields ...string) bool {
	if !w.Available() {
		return false
	}

	// Abort verification if the wrapper already carries an error from a prior step in the chain.
	if w.IsErrorPresent() {
		slogger.Warnf("VerifySignature: aborted, wrapper already carries an error from a prior step in the chain")
		return false
	}
	if !w.IsSignaturePresent() {
		slogger.Warnf("VerifySignature: aborted, wrapper has no signature attached to verify")
		return false
	}

	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	valid, wv := VerifySignature(config, body, w.signature)

	if !valid {
		slogger.Errorf("VerifySignature: signature rejected for algorithm %s: %s", config.Algorithm().String(), wv.Message())
		return false
	}

	return true
}

// VerifySignatureFromRequest verifies the [signature] already attached to the current wrapper
// against the wrapper's own body and the given HTTP request, using the specified [SignatureConfig].
// In addition to the checks performed by [VerifySignature], it cross-checks the headers configured
// via [SignatureConfig.WithHeaders] against the values recorded on the attached signature.
//
// Parameters:
//   - r: The HTTP request containing the current header values to cross-check.
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when recomputing the signature.
//
// Returns:
//   - true if a signature is attached to the wrapper and it (and its signed headers) are valid
//     for the given request and config; false otherwise (including when no signature is attached).
//
// Example:
//
//	w1 := replify.New().WithBody(payload).WithSignature(provided)
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	if w1.VerifySignatureFromRequest(r, signatureConfig, "fieldToIgnore") {
//	    // signature is valid
//	}
func (w *wrapper) VerifySignatureFromRequest(r *http.Request, config *SignatureConfig, ignoringJSONfields ...string) bool {
	if !w.Available() {
		return false
	}

	// Check if the wrapper already carries an error from a prior step in the chain. If so, abort verification.
	// This prevents further signature verification attempts on a wrapper that is already in an error state.
	if w.IsErrorPresent() {
		slogger.Warnf("VerifySignatureFromRequest: aborted, wrapper already carries an error from a prior step in the chain")
		return false
	}
	if !w.IsSignaturePresent() {
		slogger.Warnf("VerifySignatureFromRequest: aborted, wrapper has no signature attached to verify")
		return false
	}

	// Extract the body payload from the wrapper, ignoring the specified JSON fields, to use for signature verification.
	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	valid, wv := VerifySignatureFromRequest(r, config, body, w.signature)

	if !valid {
		slogger.Errorf("VerifySignatureFromRequest: signature rejected for algorithm %s: %s", config.Algorithm().String(), wv.Message())
		return false
	}

	return true
}

// VerifySignatureHeader verifies a signature against the current wrapper's body using the
// specified [SignatureConfig]. If a signature is already attached to the wrapper (via
// [ApplySignature], [WithSignature], or a prior verification), that signature is used; otherwise
// the signature is recovered from the X-Signature, X-Signature-Algorithm, and X-Signature-Timestamp
// headers of the given HTTP request (as written by [ApplySignatureHeader]) via [SignatureFromHeader].
//
// Parameters:
//   - r: The HTTP request carrying the signature headers to verify, used when no signature is
//     already attached to the wrapper.
//   - config: The [SignatureConfig] instance containing the signature configuration.
//   - ignoringJSONfields: Optional list of JSON fields to ignore when recomputing the signature.
//
// Returns:
//   - true if a signature (attached or recovered from `r`) is valid for the wrapper's current
//     body and the given config; false otherwise.
//
// Example:
//
//	w1 := replify.New()
//	signatureConfig := replify.NewSignatureConfig("abc@123")
//	if w1.VerifySignatureHeader(r, signatureConfig, "fieldToIgnore") {
//	    // signature is valid
//	}
func (w *wrapper) VerifySignatureHeader(r *http.Request, config *SignatureConfig, ignoringJSONfields ...string) bool {
	if !w.Available() {
		return false
	}

	// Check if the wrapper already carries an error from a prior step in the chain. If so, abort verification.
	// Abort verification if the wrapper already carries an error from a prior step in the chain.
	if w.IsErrorPresent() {
		slogger.Warnf("VerifySignatureHeader: aborted, wrapper already carries an error from a prior step in the chain")
		return false
	}
	if r == nil {
		slogger.Warnf("VerifySignatureHeader: aborted, http request is missing so signature headers cannot be read")
		return false
	}

	// Determine the signature to verify. If the wrapper already has a signature attached, use it;
	// otherwise, recover the signature from the HTTP request headers.
	provided := w.signature
	if !w.IsSignaturePresent() {
		provided = SignatureFromHeader(r.Header)
	}

	// Extract the body payload from the wrapper, ignoring the specified JSON fields, to use for signature verification.
	body := w.JSONBytesIgnoring(signatureEnvelopeFields(ignoringJSONfields)...)
	valid, wv := VerifySignatureFromRequest(r, config, body, provided)

	if !valid {
		slogger.Errorf("VerifySignatureHeader: signature rejected for algorithm %s: %s", config.Algorithm().String(), wv.Message())
		return false
	}

	w.signature = provided // Attach the verified signature to the wrapper for future reference.
	w.resetCache()         // Clear the cached response data after updating the signature.
	return true
}

/////////////////////////////////////////////////////////////////////////////////
//
// Unexported helper methods for internal use within the [wrapper] type.
// These methods are intended for internal use and are not part of the public API of the [wrapper] type.
//
/////////////////////////////////////////////////////////////////////////////////

// resetCache clears the cached response data and resets the cache hash for the [wrapper] instance.
//
// This method is useful when the underlying data of the [wrapper] has changed, and the cached
// representation is no longer valid. It ensures that subsequent calls to retrieve the cached
// response will generate a fresh representation.
//
// Returns:
//   - None. The cache is invalidated in-place.
func (w *wrapper) resetCache() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.cachedWrap = nil
	w.cacheHash = ""
}

// isSpan checks whether the [wrapper] instance is available and whether the `span` field is set to true.
//
// This method is used to determine if the response should include span information for tracing purposes.
// It first checks if the [wrapper] instance is available (i.e., not nil and properly initialized).
// If the instance is available, it returns the value of the `span` field, which indicates whether
// span information should be included in the response.
//
// Returns:
//   - A boolean value indicating whether the [wrapper] instance is available and whether the `span` field is set to true.
func (w *wrapper) isSpan() bool {
	if !w.Available() {
		return false
	}
	return w.span // Indicates whether to include a span in the response for tracing purposes.
}

// hash256Complex computes a fast, allocation-free cache key over every field that
// build() serializes. It must be called without any mutex held; wrapper fields
// are expected to be stable (immutable after Wrap-time construction via With*
// options), so concurrent reads are safe.
//
// Unlike Hash256(), this helper avoids the *wrapper allocation that
// MustHash256() introduces on every call, and it covers ALL nine fields that
// build() writes to the response map—the public Hash256() only covers four.
func (w *wrapper) hash256Complex() string {
	h, err := hashy.Hash256(
		w.StatusCode(),
		w.message,
		w.data,
		w.header.Respond(),
		w.meta.Respond(),
		w.pagination.Respond(),
		w.debug,
		w.total,
		w.path,
	)
	if err != nil {
		return ""
	}
	// A different scrubber must never be served another one's cached output. The id is appended
	// only when a scrubber applies, so a wrapper without one hashes, and allocates, as before.
	if id := w.scrubberID(); id != 0 {
		h += "#s" + strconv.FormatUint(id, 10)
	}
	return h
}

// autoAdjust automatically synchronizes the [wrapper]'s error field with its message
// when the HTTP status code indicates a client (4xx) or server (5xx) error and no
// explicit error has been set yet.
//
// This method is called internally by [Reply] and [ReplyPtr] to ensure that error
// responses always carry a cause derived from the message, mirroring the behavior
// of [BindCause] but triggered automatically rather than explicitly by the caller.
// It is a no-op when:
//   - the [wrapper] is nil.
//   - the status code is not an error code (i.e. not 4xx or 5xx).
//   - an error is already present (w.errors != nil).
//   - the message field is empty.
func (w *wrapper) autoAdjust() {
	if !w.Available() {
		return
	}

	// If the status code indicates a client or server error and no explicit error is set,
	// create an error from the message or a default message if the message is empty.
	if (w.IsClientError() || w.IsServerError()) && !w.IsErrorPresent() {
		if strutil.IsNotEmpty(w.message) {
			w.errors = NewError(w.message)
		} else {
			w.errors = NewErrorf("HTTP %d error with no message", w.StatusCode())
		}
	}

	// If an error is present but the status code indicates success, override the status code to 500 Internal Server Error
	// to maintain consistency between the presence of an error and the status code.
	if w.IsErrorPresent() && w.IsSuccess() {
		base := InternalServerError
		w.
			WithDebuggingKVf("status_code_override", "status code indicates %s but error is present; auto-corrected to %s",
				w.StatusText(), base.StatusText()).
			WithHeader(base)
	}

	// If an error is present, create an issue and attach it to the wrapper.
	if w.IsError() {
		if !w.IsIssuePresent() {
			issue := NewIssue(w.errors)
			w.WithIssue(issue)
		}
	}
}

// build generates a map representation of the [wrapper] instance.
// This method collects various fields of the [wrapper] (e.g., `data`, [header], [meta], etc.)
// and organizes them into a key-value map. It ensures that only non-empty or meaningful fields
// are included in the resulting map, providing a clean and structured response.
// The following fields are included in the response:
//   - `data`: The primary data payload, if present.
//   - `headers`: The structured header details, if present.
//   - [meta]: Metadata about the response, if present.
//   - [pagination]: Pagination details, if applicable.
//   - `debug`: Debugging information, if provided.
//   - `total`: Total number of items, only if it has been set (see [wrapper.IsTotalPresent]).
//   - `status_code`: The HTTP status code, if greater than 0.
//   - `message`: A descriptive message, if not empty.
//   - `path`: The request path, if not empty.
//
// Returns:
//   - A `map[string]interface{}` containing the structured response data.
func (w *wrapper) build() map[string]any {
	m := make(map[string]any)
	sc := w.activeScrubber() // nil when scrubbing is off; every use below is guarded by sc.has
	if w.IsStatusCodePresent() {
		m["status_code"] = w.statusCode
	}
	if strutil.IsNotEmpty(w.path) {
		m["path"] = w.path
	}
	if strutil.IsNotEmpty(w.message) {
		if sc.has(ScrubMessage) {
			m["message"] = sc.scrubText(w.message)
		} else {
			m["message"] = w.message
		}
	}
	if w.IsBodyPresent() && !w.skipBody {
		m["data"] = safeCastValueSupervised(w.data)
	}
	if w.IsTotalPresent() {
		m["total"] = w.total
	}
	if w.IsPagingPresent() {
		m["pagination"] = w.pagination.Respond()
	}
	if w.IsMetaPresent() {
		if sc.has(ScrubMeta) {
			m["meta"] = sc.scrubValue(w.meta.Respond())
		} else {
			m["meta"] = w.meta.Respond()
		}
	}
	if w.IsHeaderPresent() {
		m["header"] = w.header.Respond()
	}
	if w.IsDebuggingPresent() {
		if sc.has(ScrubDebug) {
			m["debug"] = sc.scrubValue(w.debug) // a scrubbed copy; w.debug itself is never modified
		} else {
			m["debug"] = w.debug
		}
	}
	if w.IsCursorPresent() {
		m["cursor"] = w.cursor.Respond()
	}
	if w.IsIssuePresent() {
		im := w.issue.Respond()
		if sc.has(ScrubIssue) {
			if msg, ok := im["message"].(string); ok {
				im["message"] = sc.scrubText(msg)
			}
		}
		m["issue"] = im
	}
	if w.IsLinksPresent() {
		m["_links"] = w.links.Respond()
	}
	if w.IsSignaturePresent() {
		m["signature"] = w.signature.Respond()
	}
	if w.IsReasonPresent() {
		m["reason"] = w.reason.Respond()
	}
	return m
}

/////////////////////////////////////////////////////////////////////////////////
// StatusCode represents the HTTP status code associated with the response.
//
// It is typically used to indicate the outcome of an HTTP request, such as success (200 OK),
// client errors (4xx), or server errors (5xx). The StatusCode type provides methods to retrieve
// the numeric value and the standard HTTP status text for the code.
//
/////////////////////////////////////////////////////////////////////////////////

// Value returns the integer value of the StatusCode.
//
// This method allows for easy retrieval of the underlying integer value of a StatusCode instance,
// which can be useful for comparisons, logging, or when interfacing with APIs that require numeric status codes.
//
// Returns:
//   - An integer representing the value of the StatusCode.
func (s StatusCode) Value() int {
	return int(s)
}

// StatusText returns a string representation of the StatusCode, combining its integer value with the standard HTTP status text.
//
// This method formats the StatusCode as a string in the format "code (text)", where "code" is the integer value of the status code
// and "text" is the standard HTTP status text corresponding to that code (e.g., "200 (OK)", "404 (Not Found)").
//
// Returns:
//   - A string representing the StatusCode in a human-readable format.
func (s StatusCode) StatusText() string {
	code := s.Value()
	return fmt.Sprintf("%d (%s)", code, http.StatusText(code))
}

// Equals checks whether the current [StatusCode] is equal to any of the provided [StatusCode] values.
//
// This method allows for convenient comparison of a StatusCode against multiple other StatusCode instances.
//
// Parameters:
//   - other: A variadic list of [StatusCode] values to compare against.
//
// Returns:
//   - `true` if the current [StatusCode] matches any of the provided [StatusCode] values.
//   - `false` if there are no matches or if no [StatusCode] values are provided.
func (s StatusCode) Equals(other ...StatusCode) bool {
	if len(other) == 0 {
		return false
	}
	return slices.Contains(other, s)
}
