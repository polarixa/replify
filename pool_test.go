package replify

import (
	"encoding/json"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"
)

// equalIgnoringFresh compares two wrappers field by field, ignoring the values that are fresh by
// design on every wrapper: the request ID and the requested time.
func equalIgnoringFresh(t *testing.T, got, want *wrapper) {
	t.Helper()
	g, w := reflect.ValueOf(got).Elem(), reflect.ValueOf(want).Elem()
	for i := 0; i < g.NumField(); i++ {
		name := g.Type().Field(i).Name
		switch name {
		case "pool", "mu":
			continue // bookkeeping and a lock; compared separately
		case "meta":
			gm, wm := *got.meta, *want.meta
			gm.requestID, wm.requestID = "", ""
			gm.requestedTime, wm.requestedTime = time.Time{}, time.Time{}
			if !reflect.DeepEqual(gm, wm) {
				t.Errorf("meta differs:\n got %+v\nwant %+v", gm, wm)
			}
			if got.meta.requestID == "" || got.meta.requestedTime.IsZero() {
				t.Error("an acquired wrapper must have a fresh request ID and time")
			}
			continue
		}
		if !reflect.DeepEqual(settable(g.Field(i)).Interface(), settable(w.Field(i)).Interface()) {
			t.Errorf("field %q differs: got %v, want %v", name, g.Field(i), w.Field(i))
		}
	}
}

func TestAcquireEqualsNew(t *testing.T) {
	equalIgnoringFresh(t, Acquire(), New())
}

func TestAcquireAfterReleaseEqualsNew(t *testing.T) {
	for i := 0; i < 50; i++ {
		w := Acquire()
		w.OK().WithBody(map[string]int{"a": i}).WithMessage("dirty").WithPath("/x").WithTotal(9).
			WithDebuggingKV("k", i).WithPagination(FromPages(10, 2)).WithError("boom")
		w.Meta().WithCustomFieldKV("c", i)
		w.Release()
		equalIgnoringFresh(t, Acquire(), New())
	}
}

func TestAcquireGivesFreshRequestIDs(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		w := Acquire()
		id := w.Meta().RequestID()
		if id == "" || seen[id] {
			t.Fatalf("request ID %q is empty or repeated", id)
		}
		seen[id] = true
		w.Release()
	}
}

func TestReleaseSafeCases(t *testing.T) {
	var nilW *wrapper
	nilW.Release() // must not panic

	w := New().OK().WithMessage("kept")
	w.Release() // created by New: never recycled, so it stays intact
	if w.Message() != "kept" || w.StatusCode() != 200 {
		t.Error("Release must not touch a wrapper created by New")
	}

	c := Acquire().OK().WithMessage("c").Clone()
	c.Release() // a clone is unmanaged too
	if c.Message() != "c" {
		t.Error("Release must not touch a clone")
	}
}

func TestReleaseDoesNotTouchSharedHeader(t *testing.T) {
	w := Acquire().OK()
	if w.Header() != OK {
		t.Fatal("OK() is expected to share the package-level header")
	}
	w.Release()
	if OK.Code() != 200 || OK.Text() == "" {
		t.Errorf("the shared OK header was modified: %+v", OK)
	}
}

func TestReleaseDropsCallerData(t *testing.T) {
	body := map[string]string{"user": "alice"}
	dbg := map[string]any{"q": "select"}
	meta := Meta().WithCustomFieldKV("k", "v")
	w := Acquire().OK().WithBody(body).WithDebugging(dbg).WithMeta(meta).WithError("x")
	w.Release()

	if len(body) != 1 || len(dbg) != 1 || meta.CustomFields()["k"] != "v" {
		t.Error("Release must not modify maps or objects that the caller supplied")
	}
	n := Acquire()
	if n.Body() != nil || n.Debugging() != nil || n.Cause() != nil || n.Meta().IsCustomPresent() {
		t.Error("a new wrapper shows data of a previous request")
	}
}

// TestDoubleReleaseDoesNotShareWrapper holds two wrappers acquired after a double release and
// checks that they are different objects.
func TestDoubleReleaseDoesNotShareWrapper(t *testing.T) {
	for i := 0; i < 200; i++ {
		w := Acquire()
		w.Release()
		w.Release() // second call must be a no-op
		a, b := Acquire(), Acquire()
		if a == b {
			t.Fatal("one wrapper was handed out twice after a double release")
		}
		a.Release()
		b.Release()
	}
}

// TestAcquireConcurrent runs many goroutines that write a unique sentinel into every kind of
// field, check that nobody else's sentinel shows up, and release. Run it with -race.
func TestAcquireConcurrent(t *testing.T) {
	const workers, rounds = 32, 300
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for g := 0; g < workers; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for r := 0; r < rounds; r++ {
				id := string(rune('A'+g%26)) + string(rune('a'+r%26))
				w := Acquire()
				if w.Message() != "" || w.Body() != nil || w.path != "" || w.Debugging() != nil || w.Cause() != nil {
					errs <- errors.New("a wrapper came back dirty")
					return
				}
				w.OK().WithMessage(id).WithPath("/"+id).WithBody(id).WithDebuggingKV("id", id)
				w.Meta().WithCustomFieldKV("id", id)
				if w.Message() != id || w.path != "/"+id || w.Body() != id || w.Debugging()["id"] != id ||
					w.Meta().CustomFields()["id"] != id {
					errs <- errors.New("a field changed under us: another goroutine shares this wrapper")
					return
				}
				w.Release()
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

// TestJSONParity checks that a wrapper from Acquire serializes to the same bytes as one from New
// for the same calls (with the fresh values pinned, since they differ by design).
func TestJSONParity(t *testing.T) {
	pinned := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	build := func(w *wrapper) []byte {
		w.OK().WithBody(map[string]any{"id": 1, "name": "alice"}).WithMessage("Success").
			WithPagination(FromPages(25, 10)).WithDebuggingKV("trace", "t1")
		w.Meta().WithRequestID("req-1").WithRequestedTime(pinned).WithCustomFieldKV("tenant", "acme")
		return w.JSONBytes()
	}
	dirty := Acquire().OK().WithBody("old").WithDebuggingKV("old", 1)
	dirty.Release()

	got, want := build(Acquire()), build(New())
	if string(got) != string(want) {
		t.Errorf("JSON differs:\n got %s\nwant %s", got, want)
	}
	var v map[string]any
	if err := json.Unmarshal(got, &v); err != nil {
		t.Errorf("invalid JSON: %v", err)
	}
}
