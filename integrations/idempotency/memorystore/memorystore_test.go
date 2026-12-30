package memorystore

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/polarixa/replify"
)

// TestStoreContract checks the [replify.IdempotencyStore] contract: a miss, lock
// exclusivity, token ownership on Save and Unlock, and the stored record.
func TestStoreContract(t *testing.T) {
	s := New(time.Hour)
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

// TestStoreExpiry checks, on a controlled clock, that expired locks cannot save,
// that records expire and that sweep removes expired entries.
func TestStoreExpiry(t *testing.T) {
	ctx := context.Background()
	s := New(time.Hour)
	now := time.Unix(0, 0)
	s.now = func() time.Time { return now }

	stale, _, _ := s.Lock(ctx, "lock", time.Minute)
	token, _, _ := s.Lock(ctx, "rec", time.Minute)
	if err := s.Save(ctx, "rec", token, &replify.IdempotencyRecord{StatusCode: 200}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if err := s.Save(ctx, "lock", stale, &replify.IdempotencyRecord{}); !errors.Is(err, replify.ErrIdempotencyLockLost) {
		t.Fatal("saved with an expired lock:", err)
	}
	now = now.Add(2 * time.Hour)
	if r, _ := s.Get(ctx, "rec"); r != nil {
		t.Fatal("record did not expire")
	}
	s.Lock(ctx, "other", time.Minute)
	if len(s.records) != 0 || len(s.locks) != 1 {
		t.Fatalf("sweep left %d records, %d locks", len(s.records), len(s.locks))
	}
}
