package replify

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func scrubbedWrapper() *wrapper {
	return New().OK().WithScrubber(testScrubber()).
		WithMessage("done").
		WithBody(map[string]any{"contact": "owner@example.com"}).
		WithDebuggingKV("raw_request", http.Header{"Authorization": {"Bearer abc"}, "Accept": {"*/*"}}).
		WithDebuggingKV("user_email", "john@example.com").
		WithDebuggingKV("password", "hunter2").
		WithDebuggingKV("attempt", 3)
}

func decodeEnvelope(t *testing.T, raw string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, raw)
	}
	return m
}

func TestWithScrubberRedactsDebugInJSON(t *testing.T) {
	out := scrubbedWrapper().JSON()
	for _, leak := range []string{"Bearer abc", "john@example.com", "hunter2"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q: %s", leak, out)
		}
	}
	dbg := decodeEnvelope(t, out)["debug"].(map[string]any)
	if dbg["password"] != "[REDACTED]" || dbg["user_email"] != "[REDACTED]" || dbg["attempt"] != float64(3) {
		t.Errorf("debug = %v", dbg)
	}
	if dbg["raw_request"].(map[string]any)["Accept"].([]any)[0] != "*/*" {
		t.Errorf("untouched header lost: %v", dbg["raw_request"])
	}
}

func TestWithScrubberNeverScrubsTheBody(t *testing.T) {
	if out := scrubbedWrapper().JSON(); !strings.Contains(out, "owner@example.com") {
		t.Errorf("the body must not be scrubbed: %s", out)
	}
}

func TestWithScrubberDoesNotChangeStoredData(t *testing.T) {
	w := scrubbedWrapper()
	before := w.Debugging()["raw_request"].(http.Header).Get("Authorization")
	_ = w.JSON()
	_ = w.Respond()
	if w.Debugging()["password"] != "hunter2" || w.Debugging()["user_email"] != "john@example.com" ||
		w.Debugging()["raw_request"].(http.Header).Get("Authorization") != before {
		t.Error("serialization modified the stored debug data")
	}
}

func TestWithScrubberRespondAndWriteJSON(t *testing.T) {
	w := scrubbedWrapper()
	if b, _ := json.Marshal(w.Respond()); strings.Contains(string(b), "hunter2") {
		t.Error("Respond leaked")
	}
	rec := httptest.NewRecorder()
	w.WriteJSON(rec)
	if strings.Contains(rec.Body.String(), "hunter2") || strings.Contains(rec.Body.String(), "john@example.com") {
		t.Errorf("WriteJSON leaked: %s", rec.Body.String())
	}
}

func TestWithScrubberAfterCachedRespond(t *testing.T) {
	// A response cached before a scrubber was attached must not be served afterwards.
	w := New().OK().WithDebuggingKV("password", "hunter2")
	if !strings.Contains(w.JSON(), "hunter2") {
		t.Fatal("setup: without a scrubber the value is output as is")
	}
	w.WithScrubber(testScrubber())
	if strings.Contains(w.JSON(), "hunter2") {
		t.Error("a cached unscrubbed response was served after WithScrubber")
	}
	w.WithScrubber(nil)
	if !strings.Contains(w.JSON(), "hunter2") {
		t.Error("WithScrubber(nil) must turn scrubbing off")
	}
}

func TestWithScrubberRedactsIssueMessage(t *testing.T) {
	w := New().WithScrubber(testScrubber()).InternalServerError().WithError("lookup failed for jane@example.com")
	out := w.JSON()
	if strings.Contains(out, "jane@example.com") {
		t.Errorf("the issue message leaked: %s", out)
	}
	if !strings.Contains(out, "lookup failed for [REDACTED]") {
		t.Errorf("unexpected issue message: %s", out)
	}
}

func TestWithScrubberRedactsStackTraceInDebug(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(`replify\.\w+`).MustBuild()
	if plain := New().InternalServerError().WithError("boom").InjectStackTrace().JSON(); !strings.Contains(plain, "replify.Test") {
		t.Fatalf("setup: expected a frame containing replify.Test: %s", plain)
	}
	w := New().WithScrubber(s).InternalServerError().WithError("boom").InjectStackTrace()
	if strings.Contains(w.JSON(), "replify.Test") {
		t.Errorf("a stack frame matching a pattern leaked: %s", w.JSON())
	}
}

func TestWithScrubberScopeWidening(t *testing.T) {
	s := NewScrubberConfig().RedactRegex(testEmailPattern).RedactKeys("tenant_secret").
		WithScope(ScrubDebug, ScrubIssue, ScrubMessage, ScrubMeta).MustBuild()
	w := New().OK().WithScrubber(s).WithMessage("hello a@b.io").
		WithCustomFieldKV("tenant_secret", "s3").WithCustomFieldKV("contact", "c@d.io")
	out := w.JSON()
	for _, leak := range []string{"a@b.io", "s3", "c@d.io"} {
		if strings.Contains(out, leak) {
			t.Errorf("leaked %q: %s", leak, out)
		}
	}
	// With the default scope the same fields are left alone.
	if out := New().OK().WithScrubber(testScrubber()).WithMessage("hello a@b.io").JSON(); !strings.Contains(out, "a@b.io") {
		t.Error("the message is not scrubbed by default")
	}
}

func TestWithScrubberNilWrapper(t *testing.T) {
	var w *wrapper
	if w.WithScrubber(testScrubber()) != nil {
		t.Error("WithScrubber on nil must return nil")
	}
}

func TestWithScrubberCloneKeepsScrubber(t *testing.T) {
	c := scrubbedWrapper().Clone()
	if strings.Contains(c.JSON(), "hunter2") {
		t.Error("a clone must serialize with the same scrubber")
	}
}

func TestWithScrubberClearedOnRelease(t *testing.T) {
	w := Acquire().WithScrubber(testScrubber())
	w.Release()
	if w.scrubber != nil {
		t.Error("Release must clear the scrubber reference")
	}
}

func TestWithoutScrubberOutputIsUnchanged(t *testing.T) {
	build := func() *wrapper {
		return New().OK().WithMessage("m").WithDebuggingKV("password", "p").WithDebuggingKV("n", 1)
	}
	a, b := build(), build()
	b.WithScrubber(nil)
	strip := func(s string) map[string]any {
		m := decodeEnvelope(t, s)
		delete(m, "meta") // fresh request id and time per wrapper
		return m
	}
	if !reflect.DeepEqual(strip(a.JSON()), strip(b.JSON())) {
		t.Error("a nil scrubber must serialize exactly like no scrubber")
	}
	if !strings.Contains(a.JSON(), `"password":"p"`) {
		t.Error("without a scrubber nothing is redacted")
	}
}

func TestDisabledScrubberAddsNoAllocations(t *testing.T) {
	w := New().OK().WithDebuggingKV("k", "v")
	if n := testing.AllocsPerRun(100, func() {
		if w.activeScrubber().has(ScrubDebug) || w.scrubberID() != 0 {
			t.Fatal("no scrubber expected")
		}
	}); n != 0 {
		t.Errorf("the disabled check allocates %v times, want 0", n)
	}
}

func TestRawAccessorsStayRaw(t *testing.T) {
	w := pathWrapper()
	if w.Cause() == nil || !strings.Contains(w.Cause().Error(), "SENTINEL-ERR") {
		t.Error("Cause returns the original error value, unscrubbed")
	}
	if w.Debugging()["password"] != "SENTINEL-KEY" || w.DebuggingString("note", "") != "see SENTINEL-RX" {
		t.Error("the debug accessors return the caller's own data")
	}
	if strings.Contains(w.Error(), "SENTINEL-ERR") {
		t.Error("Error is printed by fmt, so it is scrubbed")
	}
}
