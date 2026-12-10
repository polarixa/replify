package replify

import (
	"net/http"
	"sync"
	"testing"
)

// The benchmarks compare New with Acquire on three levels, each run sequentially ("seq") and in
// parallel ("par"):
//
//	(a) construct only:          BenchmarkWrapperNew / BenchmarkWrapperAcquire
//	(b) a typical build chain:   BenchmarkWrapperNewChain / BenchmarkWrapperAcquireChain
//	(c) the full path with Write: BenchmarkWrapperNewWrite / BenchmarkWrapperAcquireWrite (and ...AutoRelease)
//
// Run: go test -run '^$' -bench 'BenchmarkWrapper' -benchmem -count=10 .

// sinkWrapper receives the last wrapper of every loop. Because every iteration's wrapper flows into
// this package-level variable, the compiler cannot keep it on the stack, so the heap allocations that
// New makes in production are really measured. It is written under sinkMu, once per loop.
var (
	sinkWrapper *wrapper
	sinkMu      sync.Mutex
)

func publish(w *wrapper) {
	sinkMu.Lock()
	sinkWrapper = w
	sinkMu.Unlock()
}

// user is the realistic body of the typical handler.
type user struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Email string   `json:"email"`
	Roles []string `json:"roles"`
}

var benchBody = &user{ID: 42, Name: "Alice Nguyen", Email: "alice@example.com", Roles: []string{"admin", "dev"}}

// discardRW is a ResponseWriter that throws the response away, so Write measures the wrapper and
// not a recorder.
type discardRW struct{ h http.Header }

func newDiscardRW() *discardRW                   { return &discardRW{h: http.Header{}} }
func (d *discardRW) Header() http.Header         { return d.h }
func (d *discardRW) Write(b []byte) (int, error) { return len(b), nil }
func (d *discardRW) WriteHeader(int)             {}

// run executes fn once per iteration, sequentially or in parallel, and publishes the last wrapper.
func run(b *testing.B, fn func(rw *discardRW) *wrapper) {
	b.Helper()
	b.Run("seq", func(b *testing.B) {
		b.ReportAllocs()
		rw := newDiscardRW()
		var last *wrapper
		for i := 0; i < b.N; i++ {
			last = fn(rw)
		}
		publish(last)
	})
	b.Run("par", func(b *testing.B) {
		b.ReportAllocs()
		b.RunParallel(func(pb *testing.PB) {
			rw := newDiscardRW()
			var last *wrapper
			for pb.Next() {
				last = fn(rw)
			}
			publish(last)
		})
	})
}

// chain builds the typical response; rich adds debug, custom meta and pagination.
func chain(w *wrapper, rich bool) *wrapper {
	w.OK().WithBody(benchBody).WithMessage("Success")
	if rich {
		w.WithDebuggingKV("trace_id", "abc123").WithPagination(FromPages(95, 10))
		w.Meta().WithCustomFieldKV("tenant", "acme")
	}
	return w
}

// (a) construct only

func BenchmarkWrapperNew(b *testing.B) {
	run(b, func(*discardRW) *wrapper { return New() })
}

func BenchmarkWrapperAcquire(b *testing.B) {
	run(b, func(*discardRW) *wrapper {
		w := Acquire()
		w.Release()
		return w
	})
}

// (b) a typical build chain

func BenchmarkWrapperNewChain(b *testing.B) {
	for _, rich := range []bool{false, true} {
		b.Run(richName(rich), func(b *testing.B) {
			run(b, func(*discardRW) *wrapper { return chain(New(), rich) })
		})
	}
}

func BenchmarkWrapperAcquireChain(b *testing.B) {
	for _, rich := range []bool{false, true} {
		b.Run(richName(rich), func(b *testing.B) {
			run(b, func(*discardRW) *wrapper {
				w := chain(Acquire(), rich)
				w.Release()
				return w
			})
		})
	}
}

// (c) the full path, including Write to a discarding ResponseWriter

func BenchmarkWrapperNewWrite(b *testing.B) {
	for _, rich := range []bool{false, true} {
		b.Run(richName(rich), func(b *testing.B) {
			run(b, func(rw *discardRW) *wrapper { return chain(New(), rich).Write(rw) })
		})
	}
}

func BenchmarkWrapperAcquireWrite(b *testing.B) {
	for _, rich := range []bool{false, true} {
		b.Run(richName(rich), func(b *testing.B) {
			run(b, func(rw *discardRW) *wrapper {
				w := chain(Acquire(), rich)
				w.Write(rw)
				w.Release()
				return w
			})
		})
	}
}

func BenchmarkWrapperAcquireWriteAutoRelease(b *testing.B) {
	for _, rich := range []bool{false, true} {
		b.Run(richName(rich), func(b *testing.B) {
			run(b, func(rw *discardRW) *wrapper { return chain(Acquire(), rich).AutoRelease().Write(rw) })
		})
	}
}

func richName(rich bool) string {
	if rich {
		return "rich"
	}
	return "plain"
}
