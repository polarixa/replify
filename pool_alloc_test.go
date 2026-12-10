//go:build !race

package replify

import "testing"

// These tests pin the allocation counts of the pool, so that a regression fails the build. They
// are excluded under the race detector, which makes sync.Pool drop items on purpose and so changes
// the numbers.
//
// What can and cannot be saved, measured with Go 1.24: New makes 4 allocations (the wrapper, its
// meta, the empty custom-fields map and the request-ID string). Acquire makes 2: the map, which is
// kept non-nil so that CustomFields behaves as with New, and the request-ID string, which must be
// fresh. The JSON encoding in Write allocates far more (about 190) and is not touched by the pool.

func allocsOf(t *testing.T, fn func()) int {
	t.Helper()
	fn() // warm up the pool and any lazy initialisation
	return int(testing.AllocsPerRun(200, fn))
}

func TestAcquireAllocations(t *testing.T) {
	newAllocs := allocsOf(t, func() { sinkWrapper = New() })
	acqAllocs := allocsOf(t, func() {
		w := Acquire()
		w.Release()
	})
	t.Logf("New: %d allocs, Acquire+Release: %d allocs", newAllocs, acqAllocs)
	if acqAllocs > 2 {
		t.Errorf("Acquire+Release makes %d allocations, want at most 2", acqAllocs)
	}
	if acqAllocs >= newAllocs {
		t.Errorf("Acquire+Release (%d) must allocate less than New (%d)", acqAllocs, newAllocs)
	}
}

func TestAcquireChainAllocations(t *testing.T) {
	newAllocs := allocsOf(t, func() { sinkWrapper = chain(New(), false) })
	acqAllocs := allocsOf(t, func() {
		w := chain(Acquire(), false)
		w.Release()
	})
	t.Logf("New chain: %d allocs, Acquire chain: %d allocs", newAllocs, acqAllocs)
	if acqAllocs > 2 {
		t.Errorf("the Acquire chain makes %d allocations, want at most 2", acqAllocs)
	}
	if acqAllocs >= newAllocs {
		t.Errorf("the Acquire chain (%d) must allocate less than the New chain (%d)", acqAllocs, newAllocs)
	}
}

// TestAcquireWriteAllocations checks that pooling never makes the full path worse. Most of its
// allocations belong to the JSON encoding, so the saving is small; it is not zero-allocation.
func TestAcquireWriteAllocations(t *testing.T) {
	rw := newDiscardRW()
	newAllocs := allocsOf(t, func() { sinkWrapper = chain(New(), false).Write(rw) })
	acqAllocs := allocsOf(t, func() {
		w := chain(Acquire(), false)
		w.Write(rw)
		w.Release()
	})
	t.Logf("New + Write: %d allocs, Acquire + Write + Release: %d allocs", newAllocs, acqAllocs)
	if acqAllocs >= newAllocs {
		t.Errorf("Acquire + Write (%d) must allocate less than New + Write (%d)", acqAllocs, newAllocs)
	}
}
