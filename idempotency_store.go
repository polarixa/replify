package replify

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"
)

// ErrIdempotencyLockLost is returned by [IdempotencyStore.Save] when the token no
// longer owns the lock, usually because the handler ran longer than the lock TTL.
// Nothing is stored in that case.
var ErrIdempotencyLockLost = errors.New("replify: idempotency lock is no longer owned")

// IdempotencyRecord is the stored response of a completed request.
type IdempotencyRecord struct {
	// StatusCode is the HTTP status of the response.
	StatusCode int `json:"status_code"`
	// Header holds the response headers set by the handler.
	Header http.Header `json:"header,omitempty"`
	// Body is the response body.
	Body []byte `json:"body,omitempty"`
	// Fingerprint identifies the request payload that produced the response.
	Fingerprint string `json:"fingerprint"`
}

// Clone returns a copy of the record that shares no header or body data with it, or
// nil for a nil record. Stores that keep records in memory use it so that callers
// never change their data.
func (r *IdempotencyRecord) Clone() *IdempotencyRecord {
	if r == nil {
		return nil
	}
	c := *r
	c.Header = r.Header.Clone()
	c.Body = slices.Clone(r.Body)
	return &c
}

// IdempotencyStore keeps the responses and locks used by
// [IdempotencyMiddleware]. Ready-made stores are in the packages under
// integrations/idempotency. Implementations must be safe for concurrent use, and
// the locks must be shared by every server instance that serves the same API.
type IdempotencyStore interface {
	// Get returns the record stored for key, or nil and no error when there is none.
	Get(ctx context.Context, key string) (*IdempotencyRecord, error)

	// Lock atomically acquires the lock for key, expiring after ttl. It returns
	// false and no error when someone else holds it.
	Lock(ctx context.Context, key string, ttl time.Duration) (token string, ok bool, err error)

	// Save stores record for key and releases the lock, only if token still owns
	// it. Otherwise it returns [ErrIdempotencyLockLost].
	Save(ctx context.Context, key, token string, record *IdempotencyRecord) error

	// Unlock releases the lock for key if token still owns it, and does nothing otherwise.
	Unlock(ctx context.Context, key, token string) error
}
