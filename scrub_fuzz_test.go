package replify

import (
	"encoding/json"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const (
	fuzzKeySecret = "SENTINEL-KEY" // placed under a sensitive key
	fuzzRxSecret  = "SENTINEL-RX"  // placed inside a string that matches a pattern
)

type fuzzUser struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Note     string `json:"note"`
	Hidden   string `json:"-"`
}

// fuzzSensitiveKeys are spellings of the sensitive key "password" that the scrubber must treat alike.
var fuzzSensitiveKeys = []string{"password", "Password", "PASSWORD", "pass-word", "pass_word", "Pass Word"}

// genFuzzValue builds a random nested value from r. Every secret it creates is the sentinel, either
// as the value of a sensitive key or inside a string that matches the pattern.
func genFuzzValue(r *rand.Rand, depth int) any {
	if depth <= 0 {
		return genFuzzLeaf(r)
	}
	switch r.Intn(11) {
	case 0, 1:
		m := map[string]any{}
		for i, n := 0, r.Intn(4); i < n; i++ {
			m["k"+string(rune('a'+r.Intn(8)))] = genFuzzValue(r, depth-1)
		}
		if r.Intn(2) == 0 {
			m[fuzzSensitiveKeys[r.Intn(len(fuzzSensitiveKeys))]] = fuzzKeySecret
		}
		return m
	case 2:
		var l []any
		for i, n := 0, r.Intn(4); i < n; i++ {
			l = append(l, genFuzzValue(r, depth-1))
		}
		return l
	case 3:
		return map[string]string{"a": "plain", fuzzSensitiveKeys[r.Intn(len(fuzzSensitiveKeys))]: fuzzKeySecret, "n": "x " + fuzzRxSecret}
	case 4:
		return http.Header{"Authorization": {"x"}, "Accept": {"y " + fuzzRxSecret}, "Password": {fuzzKeySecret}}
	case 5:
		return url.Values{"password": {fuzzKeySecret}, "q": {"z"}}
	case 6:
		return &fuzzUser{Name: "n", Password: fuzzKeySecret, Note: "see " + fuzzRxSecret, Hidden: "h"}
	case 7:
		return customMarshaler{Inner: fuzzRxSecret}
	case 8:
		return []string{"a", "b " + fuzzRxSecret}
	case 9:
		return json.RawMessage(`{"password":"` + fuzzKeySecret + `","n":1.50,"s":"` + fuzzRxSecret + `"}`)
	default:
		return genFuzzLeaf(r)
	}
}

func genFuzzLeaf(r *rand.Rand) any {
	switch r.Intn(7) {
	case 0:
		return nil
	case 1:
		return r.Intn(1000)
	case 2:
		return r.Float64()
	case 3:
		return r.Intn(2) == 0
	case 4:
		return "text " + fuzzRxSecret + " more"
	case 5:
		return []byte("bytes " + fuzzRxSecret)
	default:
		return "harmless"
	}
}

// FuzzScrubberNeverLeaksTheSentinel checks, for random nested debug payloads, that neither the
// value under a sensitive key nor a pattern match reaches the output, and that the output is valid
// JSON. It also covers a payload that is placed several levels deep.
func FuzzScrubberNeverLeaksTheSentinel(f *testing.F) {
	for _, seed := range []int64{0, 1, 42, 1 << 20, -7} {
		f.Add(seed, uint8(3))
		f.Add(seed, uint8(9))
	}
	s := NewScrubberConfig().
		RedactKeys("password").
		RedactRegex(`SENTINEL-[A-Z]+`).
		MustBuild()
	f.Fuzz(func(t *testing.T, seed int64, depth uint8) {
		r := rand.New(rand.NewSource(seed))
		payload := genFuzzValue(r, int(depth%12))
		w := New().OK().WithScrubber(s).
			WithMessage("m").
			WithDebuggingKV("payload", payload).
			WithDebuggingKV("password", fuzzKeySecret).
			WithDebuggingKV("note", "x "+fuzzRxSecret)
		out := w.JSON()
		if strings.Contains(out, fuzzKeySecret) || strings.Contains(out, fuzzRxSecret) {
			t.Fatalf("seed=%d depth=%d leaked:\n%s", seed, depth, out)
		}
		if !json.Valid([]byte(out)) {
			t.Fatalf("seed=%d depth=%d produced invalid JSON:\n%s", seed, depth, out)
		}
		// The stored data must be untouched by the scrub.
		if w.Debugging()["password"] != fuzzKeySecret {
			t.Fatal("the stored debug data was modified")
		}
	})
}
