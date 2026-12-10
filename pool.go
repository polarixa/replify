package replify

import "sync"

// Retained memory. A [sync.Pool] has no size limit and the GC empties it (an idle wrapper survives
// at most two collections), so the pool cannot grow without bound while the program is busy and
// shrinks when it is not. What each idle wrapper retains is small and fixed, because reset drops
// the body, the error, the request, every map and every nested object instead of keeping their
// capacity. One huge response therefore never pins memory after its wrapper is released, and no
// size threshold or limit setting is needed.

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

// Acquire returns a wrapper from an internal pool, ready to use and equal to what [New] returns:
// the "Processing" header, an unset total, and default meta with a fresh request ID and time.
// Use it on a hot path (for example an HTTP handler) to allocate less than [New] does.
//
// Return it with [wrapper.Release] when the response has been written, or let the Write method do
// it with [wrapper.AutoRelease]. A wrapper that is never released is simply collected by the GC,
// like any other, so forgetting to release is safe, only slower.
//
// A wrapper is not safe for concurrent use, and Acquire may be called from many goroutines.
//
// Example:
//
//	w := replify.Acquire()
//	defer w.Release()
//	w.OK().WithBody(user).WithMessage("Success").Write(rw)
func Acquire() *wrapper {
	w := wrapperPool.Get().(*wrapper)
	m := &w.pool.meta
	m.customFields = map[string]any{} // New gives meta an empty, non-nil map; keep that behavior
	w.meta = applyDefaultMeta(m)
	w.header = Processing
	w.total = totalUnset
	w.pool.state.Store(poolStateInUse)
	return w
}

// Release resets the wrapper and returns it to the pool, so a later [Acquire] can reuse it.
//
// It is safe to call on a nil wrapper, on a wrapper created by [New] or [Clone] (nothing happens,
// those are never recycled), and a second time on the same wrapper (nothing happens). It never
// panics.
//
// After Release the wrapper must not be used: not by the caller and not by any goroutine, and that
// includes everything that points into it, such as the values of Meta, Debugging and Respond, an
// [SSEWriter] made by SSE, and an [R] made by Reply. Do not release a wrapper while another
// goroutine still uses it. Using a wrapper after it was released is a bug that is not detected,
// and the wrapper may by then belong to another request.
func (w *wrapper) Release() {
	if w == nil || w.pool == nil {
		return
	}
	// Only the caller that flips in-use to released recycles the wrapper; a second call finds it
	// released and does nothing, so one wrapper can never be in the pool twice.
	if !w.pool.state.CompareAndSwap(poolStateInUse, poolStateReleased) {
		return
	}
	w.reset()
	wrapperPool.Put(w)
}

// AutoRelease marks the wrapper to be released by the next Write method that finishes the
// response: Write, WriteJSON, WriteFile, ServeFile, WriteBinary and the WriteJSONSignature
// methods. The release runs when that method returns, also when it fails and also when the
// [http.ResponseWriter] panics.
//
// Because the wrapper is released, the Write method then returns a different, small *wrapper
// that carries the outcome only: the status code, header, message and error. Check
// IsError or Cause on that result, and do not use the wrapper you called Write on any more. A
// stream started with SSE is not covered; release that wrapper yourself when the stream ends.
//
// On a wrapper created by [New] it does nothing and Write returns the wrapper as usual.
//
// Example:
//
//	replify.Acquire().OK().WithBody(user).AutoRelease().Write(rw)
func (w *wrapper) AutoRelease() *wrapper {
	if w != nil && w.pool != nil {
		w.autoRelease = true
	}
	return w
}

// takeAutoRelease reports whether the caller must release the wrapper when it is done, and clears
// the mark, so that a Write method that calls another one (Write calls WriteJSON) releases once,
// at the outermost call.
func (w *wrapper) takeAutoRelease() bool {
	if w == nil || !w.autoRelease {
		return false
	}
	w.autoRelease = false
	return true
}

// releaseAfterWrite builds the detached outcome of a Write method and releases the wrapper. It
// copies the values out first, because after Release the wrapper belongs to the pool.
func (w *wrapper) releaseAfterWrite() *wrapper {
	out := &wrapper{
		statusCode: w.statusCode,
		total:      totalUnset,
		message:    w.message,
		header:     w.header,
		errors:     w.errors,
	}
	w.Release()
	return out
}
