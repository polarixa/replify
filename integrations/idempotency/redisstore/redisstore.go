// Package redisstore is a Redis idempotency store for
// [replify.IdempotencyMiddleware]. It has no Redis dependency: adapt your client
// to [Client].
//
//	store := redisstore.New(redisAdapter{client}, 24*time.Hour)
//	mux.Handle("/api/v1/payments", replify.IdempotencyMiddleware(store)(paymentHandler))
package redisstore

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/integrations/idempotency/internal/locktoken"
)

// defaultTTL is how long a response is kept when a store is created with a TTL of
// zero or less.
const defaultTTL = 24 * time.Hour

// Client is the part of a Redis client that [Store] needs.
// replify has no Redis dependency; adapt your client to it. With go-redis:
//
//	type redisAdapter struct{ c *redis.Client }
//
//	func (a redisAdapter) Get(ctx context.Context, key string) ([]byte, bool, error) {
//		v, err := a.c.Get(ctx, key).Bytes()
//		if errors.Is(err, redis.Nil) {
//			return nil, false, nil
//		}
//		return v, err == nil, err
//	}
//
//	func (a redisAdapter) SetNX(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
//		return a.c.SetNX(ctx, key, value, ttl).Result()
//	}
//
//	func (a redisAdapter) Eval(ctx context.Context, script string, keys []string, args ...any) (any, error) {
//		return a.c.Eval(ctx, script, keys, args...).Result()
//	}
type Client interface {
	// Get returns the value of key; found is false, with no error, when the key does not exist.
	Get(ctx context.Context, key string) (value []byte, found bool, err error)

	// SetNX sets key with an expiry only if it does not exist, and reports whether it did.
	SetNX(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error)

	// Eval runs a Lua script and returns its result.
	Eval(ctx context.Context, script string, keys []string, args ...any) (any, error)
}

// saveScript stores the record (KEYS[2]) and deletes the lock (KEYS[1])
// when the lock still holds the token ARGV[1].
const saveScript = `if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
redis.call("SET", KEYS[2], ARGV[2], "PX", ARGV[3])
redis.call("DEL", KEYS[1])
return 1`

// unlockScript deletes the lock (KEYS[1]) when it still holds the token ARGV[1].
const unlockScript = `if redis.call("GET", KEYS[1]) ~= ARGV[1] then return 0 end
return redis.call("DEL", KEYS[1])`

// Store is a [replify.IdempotencyStore] backed by Redis, so records and locks are
// shared by every instance of an API. It is safe for concurrent use when its
// [Client] is. Create it with [New]; every method of a Store without a client
// returns an error.
type Store struct {
	client Client
	ttl    time.Duration
}

var _ replify.IdempotencyStore = (*Store)(nil)

// New returns a store that keeps each response in Redis for ttl. A ttl of zero or
// less means 24 hours. New does not contact Redis, and the caller remains
// responsible for closing the client.
func New(client Client, ttl time.Duration) *Store {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Store{client: client, ttl: ttl}
}

// keys returns the Redis keys of the lock and the record of key. The braces are a
// Redis Cluster hash tag that keeps both in one slot, as the scripts require.
func keys(key string) (lock, record string) {
	base := "replify:idempotency:{" + key + "}"
	return base + ":lock", base + ":record"
}

// ready returns an error when s is nil or has no client.
func (s *Store) ready() error {
	if s == nil || s.client == nil {
		return errors.New("redisstore: store has no client")
	}
	return nil
}

// Get implements [replify.IdempotencyStore]. It returns nil with a nil error when
// there is no record for key, and an error when the client fails or the stored
// value is not valid JSON.
func (s *Store) Get(ctx context.Context, key string) (*replify.IdempotencyRecord, error) {
	if err := s.ready(); err != nil {
		return nil, err
	}
	_, recordKey := keys(key)
	value, found, err := s.client.Get(ctx, recordKey)
	if err != nil || !found {
		return nil, err
	}
	record := new(replify.IdempotencyRecord)
	if err := json.Unmarshal(value, record); err != nil {
		return nil, err
	}
	return record, nil
}

// Lock implements [replify.IdempotencyStore]. It acquires the lock for key with
// SETNX and returns false with a nil error when the lock is already held. ttl must
// be positive: it is passed to SetNX of the client unchecked, and some clients create a
// key that never expires for a ttl of zero.
func (s *Store) Lock(ctx context.Context, key string, ttl time.Duration) (string, bool, error) {
	if err := s.ready(); err != nil {
		return "", false, err
	}
	token, err := locktoken.New()
	if err != nil {
		return "", false, err
	}
	lockKey, _ := keys(key)
	ok, err := s.client.SetNX(ctx, lockKey, []byte(token), ttl)
	if err != nil || !ok {
		return "", false, err
	}
	return token, true, nil
}

// Save implements [replify.IdempotencyStore]. It stores record as JSON and deletes
// the lock in one Lua script. It returns [replify.ErrIdempotencyLockLost] when token
// no longer owns the lock, and another error when record is nil or the client
// fails.
//
// The script must return an int64 or int 1 through the Eval method of [Client]; any other result
// is reported as a lost lock.
func (s *Store) Save(ctx context.Context, key, token string, record *replify.IdempotencyRecord) error {
	if err := s.ready(); err != nil {
		return err
	}
	if record == nil {
		return errors.New("redisstore: idempotency record is nil")
	}
	value, err := json.Marshal(record)
	if err != nil {
		return err
	}
	lockKey, recordKey := keys(key)
	result, err := s.client.Eval(ctx, saveScript, []string{lockKey, recordKey},
		token, value, max(s.ttl.Milliseconds(), 1))
	if err != nil {
		return err
	}
	// Redis integer replies arrive as int64 or int, depending on the client.
	if result != int64(1) && result != 1 {
		return replify.ErrIdempotencyLockLost
	}
	return nil
}

// Unlock implements [replify.IdempotencyStore]. It deletes the lock on key, in one
// Lua script, if token still owns it. It returns only client errors.
func (s *Store) Unlock(ctx context.Context, key, token string) error {
	if err := s.ready(); err != nil {
		return err
	}
	lockKey, _ := keys(key)
	_, err := s.client.Eval(ctx, unlockScript, []string{lockKey}, token)
	return err
}
