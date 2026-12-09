package replify

import "sync"

// wrapperPool holds idle wrappers. Every item in it has been through reset, so it carries no data
// of a previous request. The GC may empty it at any time; that only costs a new allocation.
var wrapperPool = sync.Pool{
	New: func() any { return &wrapper{pool: &poolInfo{}} },
}

// reset returns w to the clean state of a wrapper that sits in the pool: every field is zero and
// nothing references caller data, shared headers, or a map that a caller may still hold.
//
// It overwrites the whole struct instead of clearing maps and slices in place, because a map in a
// wrapper may be the caller's own (WithDebugging, WithMeta, ...) and the same applies to the
// nested objects, so reusing their storage could corrupt the caller's data or leak it to the
// next request. Only the wrapper-owned meta storage (poolInfo.meta) is reused, after it is zeroed.
//
// The caller must have exclusive access to w. Every field of wrapper is covered by the overwrite;
// TestWrapperResetCoversEveryField checks it with reflection and fails when a field is added to
// wrapper without being considered here.
func (w *wrapper) reset() {
	p := w.pool
	if p != nil {
		p.meta = meta{}
	}
	*w = wrapper{pool: p}
}
