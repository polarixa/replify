// Package memorystore is an in-memory idempotency store for
// [replify.IdempotencyMiddleware], meant for local development and tests.
//
//	store := memorystore.New(24 * time.Hour)
//	mux.Handle("/api/v1/payments", replify.IdempotencyMiddleware(store)(paymentHandler))
package memorystore

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/integrations/idempotency/internal/locktoken"
)

// defaultTTL is how long a response is kept when a store is created with a TTL of
// zero or less.
const defaultTTL = 24 * time.Hour

// Store is an in-memory [replify.IdempotencyStore] for local development and
// tests. Its records and locks are private to one process, so it does not protect
// an API served by several instances.
//
// A Store is safe for concurrent use. Create it with [New]; the zero value is not
// usable. It has no size limit: each record is held until its TTL passes.
type Store struct {
	mu        sync.Mutex
	ttl       time.Duration
	records   map[string]recordEntry
	locks     map[string]lockEntry
	nextSweep time.Time
	now       func() time.Time
}

// recordEntry is a stored response and the time it expires.
type recordEntry struct {
	record  *replify.IdempotencyRecord
	expires time.Time
}

// lockEntry is the owner of a locked key and the time the lock expires.
type lockEntry struct {
	token   string
	expires time.Time
}

var _ replify.IdempotencyStore = (*Store)(nil)

// New returns an empty store that keeps each response for ttl. A ttl of zero or
// less means 24 hours. The store starts no goroutine and needs no closing; expired
// entries are removed by later calls to [Store.Lock].
func New(ttl time.Duration) *Store {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Store{
		ttl:     ttl,
		records: make(map[string]recordEntry),
		locks:   make(map[string]lockEntry),
		now:     time.Now,
	}
}

// Get implements [replify.IdempotencyStore]. It returns a copy of the record stored
// for key, or nil when there is none or it has expired. The error is always nil and
// the context is not used.
func (s *Store) Get(_ context.Context, key string) (*replify.IdempotencyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.records[key]
	if !ok || !s.now().Before(e.expires) {
		return nil, nil
	}
	return e.record.Clone(), nil
}

// Lock implements [replify.IdempotencyStore]. It acquires the lock for key for ttl,
// which must be positive, and returns false with a nil error while another lock on
// key has not expired. It returns an error only when no token can be generated. The
// context is not used.
func (s *Store) Lock(_ context.Context, key string, ttl time.Duration) (string, bool, error) {
	token, err := locktoken.New()
	if err != nil {
		return "", false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.sweep(now)
	if l, ok := s.locks[key]; ok && now.Before(l.expires) {
		return "", false, nil
	}
	s.locks[key] = lockEntry{token: token, expires: now.Add(ttl)}
	return token, true, nil
}

// Save implements [replify.IdempotencyStore]. It stores a copy of record and
// releases the lock. It returns [replify.ErrIdempotencyLockLost] when token does not
// own an unexpired lock on key, and another error when record is nil. The context is
// not used.
func (s *Store) Save(_ context.Context, key, token string, record *replify.IdempotencyRecord) error {
	if record == nil {
		return errors.New("memorystore: idempotency record is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if l, ok := s.locks[key]; !ok || l.token != token || !now.Before(l.expires) {
		return replify.ErrIdempotencyLockLost
	}
	s.records[key] = recordEntry{record: record.Clone(), expires: now.Add(s.ttl)}
	delete(s.locks, key)
	return nil
}

// Unlock implements [replify.IdempotencyStore]. It releases the lock on key if
// token owns it. The error is always nil and the context is not used.
func (s *Store) Unlock(_ context.Context, key, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l, ok := s.locks[key]; ok && l.token == token {
		delete(s.locks, key)
	}
	return nil
}

// sweep removes the records and locks that have expired at now, at most once a
// minute. The caller must hold s.mu.
func (s *Store) sweep(now time.Time) {
	if now.Before(s.nextSweep) {
		return
	}
	s.nextSweep = now.Add(time.Minute)
	for k, e := range s.records {
		if !now.Before(e.expires) {
			delete(s.records, k)
		}
	}
	for k, l := range s.locks {
		if !now.Before(l.expires) {
			delete(s.locks, k)
		}
	}
}
