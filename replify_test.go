package replify_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/polarixa/replify"
)

// TestRespond_ConcurrentSafety verifies that calling Respond from multiple
// goroutines does not trigger the race detector or produce inconsistent
// results. This exercises the double-checked locking pattern in Respond().
func TestRespond_ConcurrentSafety(t *testing.T) {
	t.Parallel()

	w := replify.New().
		WithHeader(replify.OK).
		WithMessage("concurrent test").
		WithBody(map[string]string{"key": "value"})

	const goroutines = 50
	var wg sync.WaitGroup
	wg.Add(goroutines)

	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			resp := w.Respond()
			if resp == nil {
				t.Error("Respond() returned nil")
			}
		}()
	}
	wg.Wait()
}

// TestWrapper_Cause_NilWhenNoError is a regression test ensuring Cause returns
// an untyped nil (not a non-nil empty error) when no error is attached.
func TestWrapper_Cause_NilWhenNoError(t *testing.T) {
	t.Parallel()

	w := replify.New().
		WithHeader(replify.OK).
		WithMessage("success")

	if err := w.Cause(); err != nil {
		t.Fatalf("Cause() = %#v, want nil", err)
	}
}

// TestWrapper_Cause_UnwrapsStandardErrors ensures Cause traverses errors
// wrapped with fmt.Errorf("%w") so errors.Is works on the result.
func TestWrapper_Cause_UnwrapsStandardErrors(t *testing.T) {
	t.Parallel()

	target := errors.New("target")
	w := replify.New().
		WithStatusCode(500).
		WithErrorAck(fmt.Errorf("context: %w", target))

	if !errors.Is(w.Cause(), target) {
		t.Fatalf("errors.Is(Cause(), target) = false; Cause() = %v", w.Cause())
	}
}

// TestDumpBodyTo_ConcurrentNewFile_NoDataLoss verifies that many goroutines
// appending to a not-yet-existing file all land in it.
func TestDumpBodyTo_ConcurrentNewFile_NoDataLoss(t *testing.T) {
	t.Parallel()

	const n = 50
	dst := filepath.Join(t.TempDir(), "sub", "bodies.jsonl")

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			w := replify.New().WithStatusCode(200).WithBody(map[string]int{"id": i})
			d, res := w.DumpBodyTo(dst)
			if res.IsError() {
				t.Errorf("DumpBodyTo(%d) failed: %v", i, res.Message())
				return
			}
			d.Close()
		}(i)
	}
	close(start)
	wg.Wait()

	raw, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	if len(lines) != n {
		t.Fatalf("got %d entries, want %d:\n%s", len(lines), n, raw)
	}
	seen := map[string]bool{}
	for _, l := range lines {
		seen[l] = true
	}
	if len(seen) != n {
		t.Fatalf("got %d unique entries, want %d", len(seen), n)
	}
}
