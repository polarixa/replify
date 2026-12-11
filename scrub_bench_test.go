package replify

import (
	"fmt"
	"net/http"
	"testing"
)

// benchDebugPayload builds the debug values of a request: a few header-like maps, nested objects
// and a list of rows. rows controls the size (small: 2, large: 200).
func benchDebugPayload(rows int) map[string]any {
	list := make([]any, rows)
	for i := range list {
		list[i] = map[string]any{
			"id": i, "name": fmt.Sprintf("user-%d", i), "email": fmt.Sprintf("user%d@example.com", i),
			"password": "hunter2", "tags": []string{"a", "b", "c"}, "active": i%2 == 0,
		}
	}
	return map[string]any{
		"raw_request": http.Header{"Authorization": {"Bearer abc"}, "Accept": {"application/json"}, "Cookie": {"s=1"}},
		"query":       map[string]string{"page": "2", "token": "t-1"},
		"rows":        list,
		"trace":       "main.go:10 handler\nmain.go:42 service user@example.com\nmain.go:77 store",
		"elapsed_ms":  12.5,
	}
}

func benchScrubbers() map[string]*Scrubber {
	keys := DefaultSensitiveKeys()
	return map[string]*Scrubber{
		"none":  nil,
		"keys":  NewScrubberConfig().RedactKeys(keys...).MustBuild(),
		"regex": NewScrubberConfig().RedactRegex(testEmailPattern).MustBuild(),
		"both":  NewScrubberConfig().RedactKeys(keys...).RedactRegex(testEmailPattern).MustBuild(),
	}
}

// BenchmarkScrubResponse measures one response end to end: a wrapper, its debug data, and JSON.
// "none" is the cost without a scrubber.
func BenchmarkScrubResponse(b *testing.B) {
	for _, size := range []struct {
		name string
		rows int
	}{{"small", 2}, {"large", 200}} {
		payload := benchDebugPayload(size.rows)
		for _, name := range []string{"none", "keys", "regex", "both"} {
			sc := benchScrubbers()[name]
			b.Run(size.name+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					w := New().OK().WithMessage("ok").WithDebugging(payload)
					if sc != nil {
						w.WithScrubber(sc)
					}
					if len(w.JSON()) == 0 {
						b.Fatal("empty JSON")
					}
				}
			})
		}
	}
}

// BenchmarkScrubValueOnly measures the walk alone, without building a response.
func BenchmarkScrubValueOnly(b *testing.B) {
	for _, size := range []struct {
		name string
		rows int
	}{{"small", 2}, {"large", 200}} {
		payload := benchDebugPayload(size.rows)
		for _, name := range []string{"keys", "regex", "both"} {
			sc := benchScrubbers()[name]
			b.Run(size.name+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					_ = sc.scrubValue(payload)
				}
			})
		}
	}
}
