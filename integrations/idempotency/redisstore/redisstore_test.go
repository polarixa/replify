package redisstore

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/polarixa/replify"
)

// fakeRedis implements [Client] in memory. It ignores expiry and emulates the two
// store scripts in Go instead of running Lua.
type fakeRedis struct {
	mu     sync.Mutex
	values map[string][]byte
}

// Get implements [Client].
func (f *fakeRedis) Get(_ context.Context, key string) ([]byte, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[key]
	return v, ok, nil
}

// SetNX implements [Client]. The ttl is ignored.
func (f *fakeRedis) SetNX(_ context.Context, key string, value []byte, _ time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.values[key]; ok {
		return false, nil
	}
	f.values[key] = value
	return true, nil
}

// Eval implements [Client] for saveScript and unlockScript: when keys[0] holds the
// token args[0], it stores args[1] under keys[1] for saveScript and deletes
// keys[0].
func (f *fakeRedis) Eval(_ context.Context, script string, keys []string, args ...any) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if string(f.values[keys[0]]) != args[0].(string) {
		return int64(0), nil
	}
	if script == saveScript {
		f.values[keys[1]] = args[1].([]byte)
	}
	delete(f.values, keys[0])
	return int64(1), nil
}

// TestStoreContract checks the [replify.IdempotencyStore] contract against
// [fakeRedis]: a miss, lock exclusivity, token ownership on Save and Unlock, and
// the stored record.
func TestStoreContract(t *testing.T) {
	s := New(&fakeRedis{values: map[string][]byte{}}, time.Hour)
	ctx := context.Background()
	if r, err := s.Get(ctx, "k"); r != nil || err != nil {
		t.Fatal(r, err)
	}
	token, ok, err := s.Lock(ctx, "k", time.Minute)
	if !ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, ok, _ := s.Lock(ctx, "k", time.Minute); ok {
		t.Fatal("locked twice")
	}
	rec := &replify.IdempotencyRecord{StatusCode: 201, Header: http.Header{"X-A": {"1"}}, Body: []byte("b"), Fingerprint: "f"}
	if err := s.Save(ctx, "k", "other", rec); !errors.Is(err, replify.ErrIdempotencyLockLost) {
		t.Fatal("foreign token saved:", err)
	}
	if err := s.Unlock(ctx, "k", "other"); err != nil {
		t.Fatal(err)
	}
	if err := s.Save(ctx, "k", token, rec); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "k")
	if err != nil || got.StatusCode != 201 || got.Header.Get("X-A") != "1" || string(got.Body) != "b" || got.Fingerprint != "f" {
		t.Fatal(got, err)
	}
	token, ok, _ = s.Lock(ctx, "k", time.Minute)
	if !ok {
		t.Fatal("Save did not release the lock")
	}
	if err := s.Unlock(ctx, "k", token); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Lock(ctx, "k", time.Minute); !ok {
		t.Fatal("Unlock did not release the lock")
	}
}
