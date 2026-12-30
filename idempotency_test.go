package replify_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/integrations/idempotency/memorystore"
)

func idemDo(h http.Handler, method, key, body string, edit ...func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/payments", strings.NewReader(body))
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	for _, f := range edit {
		f(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// idemHandler counts executions and answers with the given status.
func idemHandler(calls *atomic.Int32, status int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "secret"})
		w.Header().Set("X-Order", "42")
		replify.New().WithRequest(r).WithStatusCode(status).WithMessage("done").WithGzip().
			WithBody(map[string]any{"id": int64(9007199254740993), "call": n, "echo": string(body), "html": "<a&b>"}).
			WriteJSON(w)
	})
}

func TestIdempotencyReplay(t *testing.T) {
	var calls atomic.Int32
	h := replify.IdempotencyMiddleware(memorystore.New(time.Hour))(idemHandler(&calls, http.StatusCreated))

	first := idemDo(h, http.MethodPost, "k1", `{"amount":1}`, func(r *http.Request) { r.Header.Set("Accept-Encoding", "gzip") })
	second := idemDo(h, http.MethodPost, "k1", `{"amount":1}`)

	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
	if first.Code != http.StatusCreated || second.Code != http.StatusCreated {
		t.Fatalf("status = %d, %d", first.Code, second.Code)
	}
	if first.Header().Get("X-Idempotent-Replayed") != "" || second.Header().Get("X-Idempotent-Replayed") != "true" {
		t.Fatal("replay header is wrong")
	}
	if first.Header().Get("Set-Cookie") == "" || second.Header().Get("Set-Cookie") != "" {
		t.Fatal("Set-Cookie must be sent once and never replayed")
	}
	if second.Header().Get("X-Order") != "42" || second.Header().Get("Content-Type") != first.Header().Get("Content-Type") {
		t.Fatalf("headers not replayed: %v", second.Header())
	}
	for _, want := range []string{"9007199254740993", `"echo":"{\"amount\":1}"`} {
		if !strings.Contains(second.Body.String(), want) {
			t.Fatalf("replayed body lost %s: %s", want, second.Body)
		}
	}
	if strings.Contains(first.Body.String(), "idempotent_replay") {
		t.Fatal("first response marked as replay")
	}
	parsed, err := replify.UnwrapJSON(second.Body.String())
	if err != nil || !parsed.Meta().IsIdempotentReplay() {
		t.Fatalf("meta.idempotent_replay not set: %v %s", err, second.Body)
	}
	if !parsed.Clone().Meta().IsIdempotentReplay() {
		t.Fatal("Clone lost the replay flag")
	}
}

func TestIdempotencyReplayOfPlainBody(t *testing.T) {
	h := replify.IdempotencyMiddleware(memorystore.New(0))(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "plain")
	}))
	idemDo(h, http.MethodPut, "k", "")
	got := idemDo(h, http.MethodPut, "k", "")
	if got.Body.String() != "plain" || got.Header().Get("X-Idempotent-Replayed") != "true" {
		t.Fatalf("got %q %v", got.Body, got.Header())
	}
}

func TestIdempotencyPassThrough(t *testing.T) {
	var calls atomic.Int32
	h := replify.IdempotencyMiddleware(memorystore.New(0))(idemHandler(&calls, http.StatusOK))
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		idemDo(h, method, "k", "")
		idemDo(h, method, "k", "")
	}
	idemDo(h, http.MethodPost, "", "")
	idemDo(h, http.MethodPost, "", "")
	if calls.Load() != 6 {
		t.Fatalf("calls = %d, want 6", calls.Load())
	}
}

func TestIdempotencyRejections(t *testing.T) {
	var calls atomic.Int32
	h := replify.IdempotencyMiddleware(memorystore.New(0),
		replify.WithIdempotencyRequired(), replify.WithIdempotencyMaxRequestBody(8))(idemHandler(&calls, http.StatusOK))
	idemDo(h, http.MethodPost, "used", "a")

	cases := []struct {
		name, key, body string
		status          int
		code            replify.ReasonCode
	}{
		{"missing", "", "", 400, replify.ReasonCodeIdempotencyKeyRequired},
		{"too long", strings.Repeat("k", 256), "", 400, replify.ReasonCodeIdempotencyKeyInvalid},
		{"not printable", "a\tb", "", 400, replify.ReasonCodeIdempotencyKeyInvalid},
		{"too large", "big", "123456789", 413, ""},
		{"reused", "used", "b", 422, replify.ReasonCodeIdempotencyKeyReused},
	}
	for _, c := range cases {
		got := idemDo(h, http.MethodPost, c.key, c.body)
		if got.Code != c.status || !strings.Contains(got.Body.String(), string(c.code)) {
			t.Errorf("%s: %d %s", c.name, got.Code, got.Body)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestIdempotencyScopes(t *testing.T) {
	var calls atomic.Int32
	h := replify.IdempotencyMiddleware(memorystore.New(0))(idemHandler(&calls, http.StatusOK))
	as := func(user string) func(*http.Request) {
		return func(r *http.Request) { r.Header.Set("Authorization", user) }
	}
	idemDo(h, http.MethodPost, "k", "", as("alice"))
	idemDo(h, http.MethodPost, "k", "", as("bob"))
	idemDo(h, http.MethodPatch, "k", "", as("alice"))
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestIdempotencyStatusCaching(t *testing.T) {
	for status, want := range map[int]int32{400: 1, 404: 1, 408: 2, 425: 2, 429: 2, 500: 2, 503: 2} {
		var calls atomic.Int32
		h := replify.IdempotencyMiddleware(memorystore.New(0))(idemHandler(&calls, status))
		idemDo(h, http.MethodPost, "k", "")
		got := idemDo(h, http.MethodPost, "k", "")
		if calls.Load() != want || got.Code != status {
			t.Errorf("status %d: calls = %d, want %d (got %d)", status, calls.Load(), want, got.Code)
		}
	}
}

func TestIdempotencyPanicIsRetryable(t *testing.T) {
	var calls atomic.Int32
	h := replify.Recovery()(replify.IdempotencyMiddleware(memorystore.New(0))(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				io.WriteString(w, "partial")
				panic("boom")
			}
			w.WriteHeader(http.StatusOK)
		})))
	first := idemDo(h, http.MethodPost, "k", "")
	second := idemDo(h, http.MethodPost, "k", "")
	if first.Code != 500 || strings.Contains(first.Body.String(), "partial") || second.Code != 200 || calls.Load() != 2 {
		t.Fatalf("%d %s / %d, calls %d", first.Code, first.Body, second.Code, calls.Load())
	}
}

func TestIdempotencyConcurrent(t *testing.T) {
	var calls atomic.Int32
	entered, finish := make(chan struct{}), make(chan struct{})
	h := replify.IdempotencyMiddleware(memorystore.New(0))(http.HandlerFunc(
		func(w http.ResponseWriter, _ *http.Request) {
			if calls.Add(1) == 1 {
				close(entered)
			}
			<-finish
			w.WriteHeader(http.StatusCreated)
		}))

	var wg sync.WaitGroup
	var winner *httptest.ResponseRecorder
	wg.Add(1)
	go func() {
		defer wg.Done()
		winner = idemDo(h, http.MethodPost, "k", "")
	}()
	<-entered

	for range 50 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got := idemDo(h, http.MethodPost, "k", "")
			// The winner may finish first, which turns a conflict into a replay.
			replayed := got.Code == http.StatusCreated && got.Header().Get("X-Idempotent-Replayed") == "true"
			conflict := got.Code == http.StatusConflict && got.Header().Get("Retry-After") != ""
			if !replayed && !conflict {
				t.Errorf("duplicate got %d %s", got.Code, got.Body)
			}
		}()
	}
	got := idemDo(h, http.MethodPost, "k", "")
	if got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), string(replify.ReasonCodeIdempotencyConflict)) {
		t.Errorf("in-flight duplicate got %d %s", got.Code, got.Body)
	}
	close(finish)
	wg.Wait()

	if calls.Load() != 1 || winner.Code != http.StatusCreated {
		t.Fatalf("calls = %d, winner = %d", calls.Load(), winner.Code)
	}
}

// failingStore fails the chosen operations of an in-memory store.
type failingStore struct {
	*memorystore.Store
	get, save bool
}

func (s failingStore) Get(ctx context.Context, key string) (*replify.IdempotencyRecord, error) {
	if s.get {
		return nil, errors.New("down")
	}
	return s.Store.Get(ctx, key)
}

func (s failingStore) Save(ctx context.Context, key, token string, r *replify.IdempotencyRecord) error {
	if s.save {
		return errors.New("down")
	}
	return s.Store.Save(ctx, key, token, r)
}

func TestIdempotencyStoreFailures(t *testing.T) {
	var calls atomic.Int32
	down := replify.IdempotencyMiddleware(failingStore{Store: memorystore.New(0), get: true})(idemHandler(&calls, 200))
	if got := idemDo(down, http.MethodPost, "k", ""); got.Code != 503 || calls.Load() != 0 {
		t.Fatalf("get failure: %d, calls %d", got.Code, calls.Load())
	}

	unsaved := replify.IdempotencyMiddleware(failingStore{Store: memorystore.New(0), save: true})(idemHandler(&calls, 200))
	first := idemDo(unsaved, http.MethodPost, "k", "")
	second := idemDo(unsaved, http.MethodPost, "k", "")
	if first.Code != 200 || second.Code != 409 || calls.Load() != 1 {
		t.Fatalf("save failure: %d, %d, calls %d", first.Code, second.Code, calls.Load())
	}
}

func TestIdempotencyClientDisconnectStillSaves(t *testing.T) {
	var calls atomic.Int32
	store := memorystore.New(0)
	ctx, cancel := context.WithCancel(context.Background())
	h := replify.IdempotencyMiddleware(store)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		cancel()
	}))
	idemDo(h, http.MethodPost, "k", "", func(r *http.Request) { *r = *r.WithContext(ctx) })
	idemDo(h, http.MethodPost, "k", "")
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}
