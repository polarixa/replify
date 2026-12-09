package replify

import (
	"net/http"
	"runtime"
	"testing"
	"weak"
)

// TestReleaseDoesNotRetainLargeData checks that a released wrapper keeps nothing of a large
// response alive, so one huge request cannot pin memory through the pool.
func TestReleaseDoesNotRetainLargeData(t *testing.T) {
	body := new([1 << 20]byte)
	debug := map[string]any{"blob": new([1 << 20]byte)}
	req := &http.Request{Method: http.MethodPost}
	wb, wd, wr := weak.Make(body), weak.Make(&debug), weak.Make(req)

	w := Acquire().OK().WithBody(body).WithDebugging(debug).WithRequest(req)
	w.Release()
	body, debug, req = nil, nil, nil
	_ = body
	_ = debug
	_ = req

	// One collection only: the pool keeps an idle wrapper in its victim cache through one GC, so
	// the data is reachable here if, and only if, reset failed to drop it. A second collection would
	// empty the pool and hide that.
	runtime.GC()
	if wb.Value() != nil {
		t.Error("the body is still reachable after Release")
	}
	if wd.Value() != nil {
		t.Error("the debug map is still reachable after Release")
	}
	if wr.Value() != nil {
		t.Error("the request is still reachable after Release")
	}
}
