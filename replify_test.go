package replify_test

import (
	"errors"
	"fmt"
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
