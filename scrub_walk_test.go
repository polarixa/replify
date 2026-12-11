package replify

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const testEmailPattern = `\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`

func testScrubber() *Scrubber {
	return NewScrubberConfig().
		RedactKeys("password", "token", "authorization", "api_key", "cookie").
		RedactRegex(testEmailPattern).
		MustBuild()
}

// scrubJSON scrubs v and returns the JSON that the response would carry, failing on invalid JSON.
func scrubJSON(t *testing.T, s *Scrubber, v any) string {
	t.Helper()
	b, err := json.Marshal(s.scrubValue(v))
	if err != nil {
		t.Fatalf("scrubbed value does not marshal: %v", err)
	}
	if !json.Valid(b) {
		t.Fatalf("invalid JSON: %s", b)
	}
	return string(b)
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestScrubKeysTopLevelAndNested(t *testing.T) {
	in := map[string]any{
		"user":     "alice",
		"Password": "hunter2",
		"nested":   map[string]any{"api-key": "k-1", "ok": 1, "deep": map[string]any{"TOKEN": "t-1"}},
		"list":     []any{map[string]any{"token": "t-2", "id": 7}, "plain"},
		"strs":     map[string]string{"cookie": "c-1", "lang": "en"},
	}
	got := scrubJSON(t, testScrubber(), in)
	want := `{"Password":"[REDACTED]","list":[{"id":7,"token":"[REDACTED]"},"plain"],"nested":{"api-key":"[REDACTED]","deep":{"TOKEN":"[REDACTED]"},"ok":1},"strs":{"cookie":"[REDACTED]","lang":"en"},"user":"alice"}`
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
}

func TestScrubSensitiveKeyReplacesWholeSubtree(t *testing.T) {
	in := map[string]any{
		"authorization": map[string]any{"scheme": "Bearer", "value": "abc"},
		"token":         []any{"a", "b"},
		"keep":          map[string]any{"a": 1},
	}
	got := scrubJSON(t, testScrubber(), in)
	if got != `{"authorization":"[REDACTED]","keep":{"a":1},"token":"[REDACTED]"}` {
		t.Errorf("got %s", got)
	}
}

func TestScrubHTTPHeaderAndURLValues(t *testing.T) {
	h := http.Header{"Authorization": {"Bearer abc"}, "Accept": {"application/json"}, "Cookie": {"s=1"}}
	got := scrubJSON(t, testScrubber(), map[string]any{"raw_request": h})
	if strings.Contains(got, "Bearer") || strings.Contains(got, "s=1") || !strings.Contains(got, `"Accept":["application/json"]`) {
		t.Errorf("http.Header: %s", got)
	}
	q := url.Values{"token": {"abc"}, "page": {"2"}}
	got = scrubJSON(t, testScrubber(), q)
	if got != `{"page":["2"],"token":"[REDACTED]"}` {
		t.Errorf("url.Values: %s", got)
	}
}

type scrubUser struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Secret   string `json:"-"`
	Email    string `json:"email,omitempty"`
	Age      int    `json:"age"`
}

type scrubPlain struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func TestScrubStructsByJSONTag(t *testing.T) {
	u := scrubUser{Name: "bob", Password: "pw", Secret: "never-output", Email: "bob@example.com", Age: 30}
	for _, v := range []any{u, &u, map[string]any{"user": &u}, []any{u}} {
		got := scrubJSON(t, testScrubber(), v)
		for _, leak := range []string{"pw", "bob@example.com", "never-output"} {
			if strings.Contains(got, leak) {
				t.Errorf("%T leaked %q: %s", v, leak, got)
			}
		}
		if !strings.Contains(got, `"name":"bob"`) || !strings.Contains(got, `"age":30`) {
			t.Errorf("%T lost untouched fields: %s", v, got)
		}
	}
}

func TestScrubPointersArraysNilAndNamedTypes(t *testing.T) {
	type label string
	pw := "pw-1"
	var nilMap map[string]any
	var nilPtr *scrubUser
	in := map[string]any{
		"ptr":   &map[string]any{"password": pw, "n": 1},
		"arr":   [2]map[string]any{{"token": "x"}, {"v": 2}},
		"nilm":  nilMap,
		"nilp":  nilPtr,
		"nil":   nil,
		"label": label("a@b.io"),
		"ints":  map[int]any{42: "x", 7: "y"},
	}
	got := scrubJSON(t, testScrubber(), in)
	want := `{"arr":[{"token":"[REDACTED]"},{"v":2}],"ints":{"42":"x","7":"y"},"label":"[REDACTED]","nil":null,"nilm":null,"nilp":null,"ptr":{"n":1,"password":"[REDACTED]"}}`
	if got != want {
		t.Errorf("\n got %s\nwant %s", got, want)
	}
	// A non-string key can be sensitive too, by the text json writes for it.
	s := NewScrubberConfig().RedactKeys("42").MustBuild()
	if got := scrubJSON(t, s, map[int]string{42: "secret", 7: "ok"}); got != `{"42":"[REDACTED]","7":"ok"}` {
		t.Errorf("non-string key: %s", got)
	}
}

func TestScrubRegexInStringsSlicesAndBytes(t *testing.T) {
	in := map[string]any{
		"msg":   "contact john@example.com or ann.lee+x@mail.co.uk now",
		"list":  []string{"a@b.io", "clean"},
		"bytes": []byte("mail me: z@y.org"),
		"bin":   []byte{0xff, 0xfe, 0x00},
		"trace": "goroutine 1\n\tmain.go:10 user=a@b.io\n\tmain.go:11 ok",
	}
	got := scrubJSON(t, testScrubber(), in)
	for _, leak := range []string{"john@", "ann.lee", "a@b.io", "z@y.org"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q: %s", leak, got)
		}
	}
	for _, keep := range []string{"contact [REDACTED] or [REDACTED] now", "clean", "main.go:11 ok", "mail me: [REDACTED]", `"bin":"//4A"`} {
		if !strings.Contains(got, keep) {
			t.Errorf("missing %q in %s", keep, got)
		}
	}
}

func TestScrubEmailPatternDoesNotMatchPipe(t *testing.T) {
	s := testScrubber()
	// The pattern from the feature request used [A-Z|a-z], which also matches a literal "|".
	if got := s.scrubString("a@b.c|d"); got != "a@b.c|d" {
		t.Errorf("a one-letter TLD must not match: %q", got)
	}
	if got := s.scrubString("a@b.com|d"); got != "[REDACTED]|d" {
		t.Errorf("got %q", got)
	}
}

func TestScrubSeveralPatternsRunInOrder(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(`id-\d+`, `\[REDACTED\]-x`).MustBuild()
	// The second pattern sees the output of the first.
	if got := s.scrubString("id-1-x"); got != "[REDACTED]" {
		t.Errorf("got %q", got)
	}
}

func TestScrubCustomPlaceholder(t *testing.T) {
	s := NewScrubberConfig().RedactKeys("password").RedactRegex(`\d{4}`).WithRedactPlaceholder("***").MustBuild()
	got := scrubJSON(t, s, map[string]any{"password": "x", "pin": "1234", "n": 5})
	if got != `{"n":5,"password":"***","pin":"***"}` {
		t.Errorf("got %s", got)
	}
}

// customMarshaler hides data behind MarshalJSON, so only the JSON round trip can see it.
type customMarshaler struct{ Inner string }

func (c customMarshaler) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{"wrapped": c.Inner, "password": "pw-" + c.Inner})
}

type textKey struct{ v string }

func (k textKey) MarshalText() ([]byte, error) { return []byte(k.v), nil }

func TestScrubCustomMarshalers(t *testing.T) {
	in := map[string]any{
		"m":   customMarshaler{Inner: "x@y.io"},
		"raw": json.RawMessage(`{"token":"t","email":"q@w.io","n":1.50}`),
		"tm":  textKey{"user@host.org"},
	}
	got := scrubJSON(t, testScrubber(), in)
	for _, leak := range []string{"pw-", "x@y.io", `"t"`, "q@w.io", "user@host.org"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q: %s", leak, got)
		}
	}
	if !strings.Contains(got, `"n":1.50`) {
		t.Errorf("number formatting must survive the round trip: %s", got)
	}
}

func TestScrubErrorsFollowJSONShape(t *testing.T) {
	// encoding/json writes an error without exported fields as {}, so there is nothing to leak,
	// and the output of an untouched value must stay identical.
	in := map[string]any{"err": errors.New("token=abc user@example.com")}
	if got, want := scrubJSON(t, testScrubber(), in), mustJSON(t, in); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestScrubUntouchedDataIsByteIdentical(t *testing.T) {
	in := map[string]any{
		"z": 1, "a": []any{1.5, true, nil, "text", map[string]any{"k": int64(9)}},
		"big": float64(1 << 60), "s": []string{"x", "y"}, "m": map[string]string{"a": "b"},
		"u": scrubPlain{Name: "n", Age: 1}, "h": http.Header{"Accept": {"x"}},
		"raw": json.RawMessage(`{"a": 1,  "b":2}`),
	}
	if got, want := scrubJSON(t, testScrubber(), in), mustJSON(t, in); got != want {
		t.Errorf("untouched data changed:\n got %s\nwant %s", got, want)
	}
	// The same value comes back, not a copy, when nothing changes.
	m := map[string]any{"a": 1}
	if out := testScrubber().scrubValue(m); !reflect.DeepEqual(out, m) {
		t.Error("untouched map must be returned as it was")
	}
}

func newSensitivePayload() map[string]any {
	return map[string]any{
		"password": "pw", "email": "a@b.io",
		"nested": map[string]any{"token": "t", "list": []any{map[string]any{"cookie": "c"}, "x@y.io"}},
		"hdr":    http.Header{"Authorization": {"b"}},
		"strs":   map[string]string{"api_key": "k"},
		"user":   &scrubUser{Name: "n", Password: "p", Email: "e@f.io"},
		"slice":  []string{"m@n.io"},
	}
}

func TestScrubNeverMutatesTheOriginal(t *testing.T) {
	orig, pristine := newSensitivePayload(), newSensitivePayload()
	s := testScrubber()
	for i := 0; i < 2; i++ {
		_ = s.scrubValue(orig)
		if !reflect.DeepEqual(orig, pristine) {
			t.Fatalf("scrubbing mutated the caller's data (pass %d)", i+1)
		}
	}
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				if out := scrubJSON(t, s, orig); strings.Contains(out, "pw") {
					t.Error("leak under concurrency")
					return
				}
			}
		}()
	}
	wg.Wait()
	if !reflect.DeepEqual(orig, pristine) {
		t.Fatal("concurrent scrubbing mutated the caller's data")
	}
}

// --- fail closed ---

type panicMarshaler struct{}

func (panicMarshaler) MarshalJSON() ([]byte, error) { panic("boom secret-sentinel") }

type cyclicNode struct {
	Name string
	Next *cyclicNode
}

type errMarshaler struct{}

func (errMarshaler) MarshalJSON() ([]byte, error) { return nil, errors.New("secret-sentinel") }

func TestScrubFailClosed(t *testing.T) {
	selfMap := map[string]any{"secret": "secret-sentinel"}
	selfMap["self"] = selfMap
	node := &cyclicNode{Name: "secret-sentinel"}
	node.Next = node
	ptrA := &map[string]any{}
	(*ptrA)["again"] = ptrA

	depth := any("secret-sentinel")
	for i := 0; i < 200; i++ {
		depth = map[string]any{"d": depth}
	}
	deepSlice := any("secret-sentinel")
	for i := 0; i < 200; i++ {
		deepSlice = []any{deepSlice}
	}

	cases := map[string]any{
		"map cycle":        selfMap,
		"struct cycle":     node,
		"pointer cycle":    ptrA,
		"depth bomb":       depth,
		"deep slice":       deepSlice,
		"chan":             make(chan int),
		"func":             func() {},
		"complex":          complex(1, 2),
		"panic marshaler":  panicMarshaler{},
		"error marshaler":  errMarshaler{},
		"nested panicking": map[string]any{"a": []any{panicMarshaler{}}},
	}
	s := NewScrubberConfig().RedactKeys("secret").RedactRegex(`secret-sentinel`).MustBuild()
	for name, v := range cases {
		got := scrubJSON(t, s, v)
		if strings.Contains(got, "secret-sentinel") {
			t.Errorf("%s: leaked the sentinel: %s", name, got)
		}
		if !strings.Contains(got, "[REDACTED]") {
			t.Errorf("%s: expected a placeholder in %s", name, got)
		}
	}
}

func TestScrubNodeLimitIsDeterministicAndFailsClosed(t *testing.T) {
	big := make(map[string]any, 100)
	for i := 0; i < 100; i++ {
		big[string(rune('a'+i%26))+string(rune('a'+i/26))] = "sentinel-x"
	}
	s := NewScrubberConfig().RedactRegex(`sentinel-x`).WithLimits(0, 40, 0).MustBuild()
	first := scrubJSON(t, s, big)
	if strings.Contains(first, "sentinel-x") && strings.Count(first, "sentinel-x") > 0 {
		// Values past the budget are replaced by the placeholder, and values within it are scrubbed.
		t.Errorf("unscrubbed value survived the node limit: %s", first)
	}
	for i := 0; i < 20; i++ {
		if scrubJSON(t, s, big) != first {
			t.Fatal("which entries hit the node limit must not depend on map order")
		}
	}
}

func TestScrubHugeStringIsReplaced(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(`zzz`).WithLimits(0, 0, 1024).MustBuild()
	got := scrubJSON(t, s, map[string]any{"blob": strings.Repeat("a", 5000) + "secret-sentinel"})
	if strings.Contains(got, "secret-sentinel") || !strings.Contains(got, "[REDACTED]") {
		t.Errorf("got %.60s", got)
	}
}

func TestScrubNilScrubberChangesNothing(t *testing.T) {
	var s *Scrubber
	in := map[string]any{"password": "x"}
	if out := s.scrubValue(in); !reflect.DeepEqual(out, in) {
		t.Error("a nil scrubber must return the value unchanged")
	}
	if s.scrubText("a@b.io") != "a@b.io" || s.has(ScrubDebug) {
		t.Error("a nil scrubber must do nothing")
	}
}
