package replify

import (
	"fmt"
	"net/http"
	"time"

	"github.com/polarixa/replify/pkg/mapbuilder"
)

// Wrap creates a new [wrapper] instance and applies each provided [ROption]
// in order. It is the functional-options entry-point alternative to the
// fluent builder chain started by [New].
//
// Zero options are valid; Wrap() returns a freshly initialized wrapper
// identical to what [New] returns.
//
// Example:
//
//	w := replify.Wrap(
//	    replify.WithStatusCode(replify.OK),
//	    replify.WithMessage("users retrieved"),
//	    replify.WithBody(users),
//	    replify.WithPagination(replify.FromPages(120, 10).WithPage(1)),
//	    replify.WithMeta(
//	        replify.Meta().
//	            WithApiVersion("v1.0.0").
//	            WithLocale("en_US"),
//	    ),
//	)
func Wrap(opts ...ROption) *wrapper {
	w := New()
	for _, opt := range opts {
		if opt != nil {
			opt(w)
		}
	}
	return w
}

// WithStatusCode returns an [ROption] that sets the HTTP status code of the response.
// Use the redeclared Status* constants (e.g. [OK], [BadRequest]) rather than
func WithStatusCode(h *header) ROption {
	return func(w *wrapper) {
		w.WithHeader(h)
	}
}

// WithTotal returns an [ROption] that sets the total item count.
func WithTotal(total int) ROption {
	return func(w *wrapper) {
		w.WithTotal(total)
	}
}

// WithMessage returns an [ROption] that sets the response message.
func WithMessage(message string) ROption {
	return func(w *wrapper) {
		w.WithMessage(message)
	}
}

// WithMessagef returns an [ROption] that sets the response message using
// [fmt.Sprintf] formatting.
func WithMessagef(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithMessage(fmt.Sprintf(format, args...))
	}
}

// WithBody returns an [ROption] that sets the response body payload.
func WithBody(v any) ROption {
	return func(w *wrapper) {
		w.WithBody(v)
	}
}

// WithBodySuppressed returns an [ROption] that sets the response body payload
// and marks it as suppressed for logging purposes. This is useful when the
// payload is too large or sensitive to include in logs.
func WithBodySuppressed(v any) ROption {
	return func(w *wrapper) {
		w.WithBodySuppressed(v)
	}
}

// WithBodyBuilder returns an [ROption] that sets the response body using a [mapbuilder.MapBuilder].
// This allows for building complex response bodies in a structured manner.
func WithBodyBuilder(b *mapbuilder.MapBuilder) ROption {
	return func(w *wrapper) {
		w.WithBodyBuilder(b)
	}
}

// WithSkipBody returns an [ROption] that controls whether the body payload
// is omitted from [String], [build], and [Slogging] output.
// Pass true to suppress the body (useful when the payload is too large or
// sensitive to include in logs); false restores default behavior.
func WithSkipBody(skip bool) ROption {
	return func(w *wrapper) {
		w.WithSkipBody(skip)
	}
}

// WithPath returns an [ROption] that sets the request path.
func WithPath(v string) ROption {
	return func(w *wrapper) {
		w.WithPath(v)
	}
}

// WithPathf returns an [ROption] that sets the request path using
// [fmt.Sprintf] formatting.
func WithPathf(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithPath(fmt.Sprintf(format, args...))
	}
}

// WithMeta returns an [ROption] that sets the response metadata.
func WithMeta(v *meta) ROption {
	return func(w *wrapper) {
		w.WithMeta(v)
	}
}

// WithPagination returns an [ROption] that attaches pagination details.
func WithPagination(v *pagination) ROption {
	return func(w *wrapper) {
		w.WithPagination(v)
	}
}

// WithCursor returns an [ROption] that attaches a pagination cursor.
func WithCursor(v *cursor) ROption {
	return func(w *wrapper) {
		w.WithCursor(v)
	}
}

// WithDebugging returns an [ROption] that replaces the debug map wholesale.
func WithDebugging(v map[string]any) ROption {
	return func(w *wrapper) {
		w.WithDebugging(v)
	}
}

// WithDebuggingKV returns an [ROption] that adds a single key/value pair to
// the debug map.
func WithDebuggingKV(key string, value any) ROption {
	return func(w *wrapper) {
		w.WithDebuggingKV(key, value)
	}
}

// WithDebuggingKVf returns an [ROption] that adds a formatted string value
// under key to the debug map.
func WithDebuggingKVf(key string, format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithDebuggingKVf(key, format, args...)
	}
}

// WithError returns an [ROption] that attaches an error by message string.
func WithError(message string) ROption {
	return func(w *wrapper) {
		w.WithError(message)
	}
}

// WithErrorf returns an [ROption] that attaches a formatted error message.
func WithErrorf(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithErrorf(format, args...)
	}
}

// WithErrorAck returns an [ROption] that wraps an existing error.
func WithErrorAck(err error) ROption {
	return func(w *wrapper) {
		w.WithErrorAck(err)
	}
}

// WithErrorAckf returns an [ROption] that wraps an existing error with
// additional formatted context.
func WithErrorAckf(err error, format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithErrorAckf(err, format, args...)
	}
}

// WithApiVersion returns an [ROption] that sets the API version on the
// embedded meta. A meta is created automatically if not yet present.
func WithApiVersion(v string) ROption {
	return func(w *wrapper) {
		w.WithApiVersion(v)
	}
}

// WithApiVersionf returns an [ROption] that sets the API version using
// [fmt.Sprintf] formatting.
func WithApiVersionf(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithApiVersionf(format, args...)
	}
}

// WithRequestID returns an [ROption] that sets the request ID on the meta.
func WithRequestID(v string) ROption {
	return func(w *wrapper) {
		w.WithRequestID(v)
	}
}

// WithRequestIDf returns an [ROption] that sets the request ID using
// [fmt.Sprintf] formatting.
func WithRequestIDf(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithRequestIDf(format, args...)
	}
}

// WithLocale returns an [ROption] that sets the locale on the meta.
func WithLocale(v string) ROption {
	return func(w *wrapper) {
		w.WithLocale(v)
	}
}

// WithLocaleValue returns an [ROption] that sets the locale on the embedded
// meta using a [Locale] typed value.
func WithLocaleValue(locale Locale) ROption {
	return func(w *wrapper) {
		if !w.IsMetaPresent() {
			w.meta = Meta()
		}
		w.meta.WithLocaleValue(locale)
	}
}

// WithRequestedTime returns an [ROption] that sets the requested time on the meta.
func WithRequestedTime(v time.Time) ROption {
	return func(w *wrapper) {
		w.WithRequestedTime(v)
	}
}

// WithCustomFields returns an [ROption] that replaces the custom fields map
// on the meta.
func WithCustomFields(values map[string]any) ROption {
	return func(w *wrapper) {
		w.WithCustomFields(values)
	}
}

// WithCustomFieldKV returns an [ROption] that adds a single custom field
// key/value pair to the meta.
func WithCustomFieldKV(key string, value any) ROption {
	return func(w *wrapper) {
		w.WithCustomFieldKV(key, value)
	}
}

// WithCustomFieldKVf returns an [ROption] that adds a formatted custom field
// value under key to the meta.
func WithCustomFieldKVf(key string, format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithCustomFieldKVf(key, format, args...)
	}
}

// WithPage returns an [ROption] that sets the current page number on the
// embedded pagination. A pagination object is created automatically if not
// yet present.
func WithPage(v int) ROption {
	return func(w *wrapper) {
		w.WithPage(v)
	}
}

// WithPerPage returns an [ROption] that sets the items-per-page count on
// the embedded pagination.
func WithPerPage(v int) ROption {
	return func(w *wrapper) {
		w.WithPerPage(v)
	}
}

// WithTotalPages returns an [ROption] that sets the total number of pages on
// the embedded pagination.
func WithTotalPages(v int) ROption {
	return func(w *wrapper) {
		w.WithTotalPages(v)
	}
}

// WithTotalItems returns an [ROption] that sets the total item count on the
// embedded pagination.
func WithTotalItems(v int) ROption {
	return func(w *wrapper) {
		w.WithTotalItems(v)
	}
}

// WithIsLast returns an [ROption] that marks whether the current page is the
// last page on the embedded pagination.
func WithIsLast(v bool) ROption {
	return func(w *wrapper) {
		w.WithIsLast(v)
	}
}

// WithAppendErrorAck returns an [ROption] that wraps err with an additional
// message and appends it to the wrapper's error chain.
func WithAppendErrorAck(err error, message string) ROption {
	return func(w *wrapper) {
		w.AppendErrorAck(err, message)
	}
}

// WithAppendError returns an [ROption] that wraps err with a plain contextual
// message and appends it to the wrapper's error chain.
func WithAppendError(err error, message string) ROption {
	return func(w *wrapper) {
		w.AppendError(err, message)
	}
}

// WithAppendErrorf returns an [ROption] that wraps err with a formatted
// contextual message and appends it to the wrapper's error chain.
func WithAppendErrorf(err error, format string, args ...any) ROption {
	return func(w *wrapper) {
		w.AppendErrorf(err, format, args...)
	}
}

// WithAppendErrors returns an [ROption] that folds a slice of errors into the
// wrapper's error chain, skipping nil entries.
func WithAppendErrors(errs ...error) ROption {
	return func(w *wrapper) {
		w.AppendErrors(errs)
	}
}

// WithStackTrace returns an [ROption] that captures the call stack at the
// point [Wrap] is called and stores the frames in the debug map under the
// key "stack_trace". Each frame is serialized using [Frame.MarshalText].
//
// This is the functional-option equivalent of [wrapper.WithStackTrace].
func WithStackTrace() ROption {
	return func(w *wrapper) {
		w.WithStackTrace()
	}
}

// WithInjectStackTrace returns an [ROption] that extracts the [StackTrace]
// from the wrapper's stored error and writes the formatted frames into the
// debug map under the key "error_stack_trace". It is a no-op when no error
// is set.
//
// This is the functional-option equivalent of [wrapper.InjectStackTrace].
func WithInjectStackTrace() ROption {
	return func(w *wrapper) {
		w.InjectStackTrace()
	}
}

// WithCursorNext returns an [ROption] that sets the next cursor value for pagination.
func WithCursorNext(next string) ROption {
	return func(w *wrapper) {
		w.WithCursorNext(next)
	}
}

// WithCursorPrevious returns an [ROption] that sets the previous cursor value for pagination.
func WithCursorPrevious(previous string) ROption {
	return func(w *wrapper) {
		w.WithCursorPrev(previous)
	}
}

// WithCursorHasNext returns an [ROption] that sets whether there is a next cursor available for pagination.
func WithCursorHasNext(hasNext bool) ROption {
	return func(w *wrapper) {
		w.WithCursorHasNext(hasNext)
	}
}

// WithCursorHasPrevious returns an [ROption] that sets whether there is a previous cursor available for pagination.
func WithCursorHasPrevious(hasPrevious bool) ROption {
	return func(w *wrapper) {
		w.WithCursorHasPrev(hasPrevious)
	}
}

// WithCursorNextF returns an [ROption] that sets the next cursor value for pagination using a formatted string.
func WithCursorNextF(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithCursorNextF(format, args...)
	}
}

// WithCursorPreviousF returns an [ROption] that sets the previous cursor value for pagination using a formatted string.
func WithCursorPreviousF(format string, args ...any) ROption {
	return func(w *wrapper) {
		w.WithCursorPrevF(format, args...)
	}
}

// WithCursorLimit returns an [ROption] that sets the limit for the number of items in the cursor.
func WithCursorLimit(limit int) ROption {
	return func(w *wrapper) {
		w.WithCursorLimit(limit)
	}
}

// WithSpan returns an [ROption] that sets whether to include a span in the response for tracing purposes.
func WithSpan(span bool) ROption {
	return func(w *wrapper) {
		w.WithSpan(span)
	}
}

// WithIssue returns an [ROption] that attaches an issue to the wrapper.
func WithIssue(issue *issue) ROption {
	return func(w *wrapper) {
		w.WithIssue(issue)
	}
}

// WithLinks returns an [ROption] that sets the HATEOAS links collection.
func WithLinks(ls *links) ROption {
	return func(w *wrapper) {
		w.WithLinks(ls)
	}
}

// WithLink returns an [ROption] that adds a single HATEOAS link to the wrapper.
//
// Parameters:
//   - `rel`: A string representing the relationship type of the link (e.g., "self", "next", "prev").
//   - `href`: A string representing the URL of the link.
//   - `method`: An optional variadic parameter specifying the HTTP method(s) for the link (e.g., "GET", "POST").
//
// Returns:
//   - An [ROption] that adds the specified HATEOAS link to the wrapper.
func WithLink(rel string, href string, method ...string) ROption {
	return func(w *wrapper) {
		w.WithLink(rel, href, method...)
	}
}

// WithRequest returns an [ROption] that sets the HTTP request associated with the wrapper.
//
// Parameters:
//   - `r`: A pointer to the [http.Request] to associate with the wrapper.
//
// Returns:
//   - An [ROption] that sets the specified HTTP request in the wrapper.
func WithRequest(r *http.Request) ROption {
	return func(w *wrapper) {
		w.WithRequest(r)
	}
}

// WithSignature returns an [ROption] that sets the signature for the wrapper.
//
// Parameters:
//   - `signature`: A pointer to the [signature] instance to associate with the wrapper.
//
// Returns:
//   - An [ROption] that sets the specified signature in the wrapper.
func WithSignature(signature *signature) ROption {
	return func(w *wrapper) {
		w.WithSignature(signature)
	}
}

// WithReason returns an [ROption] that sets the reason for the wrapper.
//
// Parameters:
//   - `reason`: A pointer to the [reason] instance to associate with the wrapper.
//
// Returns:
//   - An [ROption] that sets the specified reason in the wrapper.
func WithReason(reason *reason) ROption {
	return func(w *wrapper) {
		w.WithReason(reason)
	}
}

// WithReasonCode returns an [ROption] that sets the reason code for the wrapper's [reason] instance.
//
// Parameters:
//   - `code`: A [ReasonCode] representing the reason code to set.
//
// Returns:
//   - An [ROption] that sets the specified reason code in the wrapper.
func WithReasonCode(code ReasonCode) ROption {
	return func(w *wrapper) {
		w.WithReasonCode(code)
	}
}

// WithReasonCategory returns an [ROption] that sets the reason category for the wrapper's [reason] instance.
//
// Parameters:
//   - `category`: A [ReasonCategory] representing the reason category to set.
//
// Returns:
//   - An [ROption] that sets the specified reason category in the wrapper.
func WithReasonCategory(category ReasonCategory) ROption {
	return func(w *wrapper) {
		w.WithReasonCategory(category)
	}
}

// WithPathFromRequest returns an [ROption] that sets the path for the wrapper based on the provided HTTP request.
//
// Parameters:
//   - `request`: A pointer to the [http.Request] from which to extract the path.
//
// Returns:
//   - An [ROption] that sets the path in the wrapper based on the request's URL path.
func WithPathFromRequest(request *http.Request) ROption {
	return func(w *wrapper) {
		w.WithPathFromRequest(request)
	}
}

// WithMetaFromRequest returns an [ROption] that sets the metadata for the wrapper based on the provided HTTP request.
//
// Parameters:
//   - `request`: A pointer to the [http.Request] from which to extract metadata.
//
// Returns:
//   - An [ROption] that sets the metadata in the wrapper based on the request.
func WithMetaFromRequest(request *http.Request) ROption {
	return func(w *wrapper) {
		w.WithMetaFromRequest(request)
	}
}

// WithBodyBase64 returns an [ROption] that sets the response body payload directly to a Base64-encoded string.
// It marks the body as Base64-encoded so that subsequent decoding operations are aware of its state.
//
// Parameters:
//   - body: The Base64-encoded string to use as the response body payload.
//
// Returns:
//   - An [ROption] that applies the Base64-encoded body to the wrapper.
func WithBodyBase64(body string) ROption {
	return func(w *wrapper) {
		w.WithBody(body)
		w.bodyBase64 = true
	}
}

// WithBodyBase64Bytes returns an [ROption] that sets the response body payload directly to a Base64-encoded byte slice.
// It marks the body as Base64-encoded so that subsequent decoding operations are aware of its state.
//
// Parameters:
//   - body: The Base64-encoded byte slice to use as the response body payload.
//
// Returns:
//   - An [ROption] that applies the Base64-encoded body to the wrapper.
func WithBodyBase64Bytes(body []byte) ROption {
	return func(w *wrapper) {
		w.WithBody(string(body))
		w.bodyBase64 = true
	}
}

// WithGzip returns an [ROption] that opts in to gzip compression, see [wrapper.WithGzip].
func WithGzip() ROption {
	return func(w *wrapper) {
		w.WithGzip()
	}
}

// WithGzipLevel returns an [ROption] that opts in to gzip compression with the given level, see
// [wrapper.WithGzipLevel].
func WithGzipLevel(level int) ROption {
	return func(w *wrapper) {
		w.WithGzipLevel(level)
	}
}
