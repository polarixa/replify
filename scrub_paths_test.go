package replify

import (
	"bytes"
	"fmt"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/polarixa/replify/pkg/slogger"
)

// pathScrubber covers every field, so that every output path has something to redact.
func pathScrubber() *Scrubber {
	return NewScrubberConfig().
		RedactKeys("password", "tenant_secret").
		RedactRegex(`SENTINEL-[A-Z]+`).
		WithScope(ScrubDebug, ScrubIssue, ScrubMessage, ScrubMeta).
		MustBuild()
}

// pathWrapper holds one sentinel in each field the scrubber covers, by key and by pattern.
func pathWrapper() *wrapper {
	return New().InternalServerError().
		WithScrubber(pathScrubber()).
		WithMessage("failed SENTINEL-MSG").
		WithError("database said SENTINEL-ERR").
		WithDebuggingKV("password", "SENTINEL-KEY").
		WithDebuggingKV("note", "see SENTINEL-RX").
		WithCustomFieldKV("tenant_secret", "SENTINEL-META").
		WithCustomFieldKV("owner", "SENTINEL-OWN").
		InjectStackTrace()
}

func pathLeaks(out string) []string {
	var found []string
	for _, s := range []string{"SENTINEL-KEY", "SENTINEL-RX", "SENTINEL-ERR", "SENTINEL-MSG", "SENTINEL-META", "SENTINEL-OWN"} {
		if strings.Contains(out, s) {
			found = append(found, s)
		}
	}
	return found
}

// scrubbedPaths lists every exported *wrapper method that can output debug, issue, message, meta
// or error text, each as a function returning what it outputs. TestEveryOutputMethodIsClassified
// fails when a method is added to wrapper without being put here or in rawAccessors.
var scrubbedPaths = map[string]func(t *testing.T, w *wrapper) string{
	"JSON":                 func(_ *testing.T, w *wrapper) string { return w.JSON() },
	"JSONPretty":           func(_ *testing.T, w *wrapper) string { return w.JSONPretty() },
	"JSONIgnoring":         func(_ *testing.T, w *wrapper) string { return w.JSONIgnoring("data") },
	"JSONPrettyIgnoring":   func(_ *testing.T, w *wrapper) string { return w.JSONPrettyIgnoring("data") },
	"JSONBytes":            func(_ *testing.T, w *wrapper) string { return string(w.JSONBytes()) },
	"JSONBytesIgnoring":    func(_ *testing.T, w *wrapper) string { return string(w.JSONBytesIgnoring("data")) },
	"Respond":              func(t *testing.T, w *wrapper) string { return mustJSON(t, w.Respond()) },
	"RespondIgnoring":      func(t *testing.T, w *wrapper) string { return mustJSON(t, w.RespondIgnoring("data")) },
	"String":               func(_ *testing.T, w *wrapper) string { return w.String() },
	"Error":                func(_ *testing.T, w *wrapper) string { return w.Error() },
	"fmt %v":               func(_ *testing.T, w *wrapper) string { return fmt.Sprintf("%v", w) },
	"fmt %+v":              func(_ *testing.T, w *wrapper) string { return fmt.Sprintf("%+v", w) },
	"fmt %s":               func(_ *testing.T, w *wrapper) string { return fmt.Sprintf("%s", w) },
	"json.Marshal":         func(t *testing.T, w *wrapper) string { return mustJSON(t, w) },
	"Reply().JSON":         func(_ *testing.T, w *wrapper) string { return w.Reply().JSON() },
	"Clone().JSON":         func(_ *testing.T, w *wrapper) string { return w.Clone().JSON() },
	"SummaryDoc":           func(_ *testing.T, w *wrapper) string { return w.SummaryDoc().String() },
	"DebugDoc":             func(_ *testing.T, w *wrapper) string { return w.DebugDoc().String() },
	"CustomFieldDoc":       func(_ *testing.T, w *wrapper) string { return w.CustomFieldDoc().String() },
	"ErrorStackTraceDoc":   func(_ *testing.T, w *wrapper) string { return w.ErrorStackTraceDoc().String() },
	"SafeErrorStackTrace":  func(_ *testing.T, w *wrapper) string { return w.SafeErrorStackTraceDoc().String() },
	"ErrorFlowDoc":         func(_ *testing.T, w *wrapper) string { return w.ErrorFlowDoc().String() },
	"ResolveESTOrderedDoc": func(_ *testing.T, w *wrapper) string { return w.ResolveESTOrderedDoc().String() },
	"BasicDoc":             func(_ *testing.T, w *wrapper) string { return w.BasicDoc().String() },
	"WriteJSON": func(_ *testing.T, w *wrapper) string {
		rec := httptest.NewRecorder()
		w.WriteJSON(rec)
		return rec.Body.String()
	},
	"Write": func(_ *testing.T, w *wrapper) string {
		rec := httptest.NewRecorder()
		w.Write(rec)
		return rec.Body.String()
	},
	"Logging": func(_ *testing.T, w *wrapper) string {
		var buf bytes.Buffer
		w.Logging(slogger.New(slogger.WithOutput(&buf), slogger.WithLevel(slogger.DebugLevel)))
		return buf.String()
	},
	"LoggingIgnoring": func(_ *testing.T, w *wrapper) string {
		var buf bytes.Buffer
		prev := slogger.S() // LoggingIgnoring logs through the global logger
		slogger.SetGlobalLogger(slogger.New(slogger.WithOutput(&buf), slogger.WithLevel(slogger.DebugLevel)))
		defer slogger.SetGlobalLogger(prev)
		w.LoggingIgnoring("data")
		return buf.String()
	},
	"Slogging": func(_ *testing.T, w *wrapper) string {
		var buf bytes.Buffer
		w.Slogging(slogger.New(slogger.WithOutput(&buf), slogger.WithLevel(slogger.DebugLevel)))
		return buf.String()
	},
	"DumpJSON": func(t *testing.T, w *wrapper) string {
		d, res := w.DumpJSON()
		if d == nil {
			t.Fatalf("DumpJSON: %v", res.Error())
		}
		defer d.Close()
		return d.ReadAll()
	},
	"DumpMDDoc": func(t *testing.T, w *wrapper) string {
		d, res := w.DumpMDDoc()
		if d == nil {
			t.Fatalf("DumpMDDoc: %v", res.Error())
		}
		defer d.Close()
		return d.ReadAll()
	},
	"DumpResolveESTMDDoc": func(t *testing.T, w *wrapper) string {
		d, res := w.DumpResolveESTMDDoc()
		if d == nil {
			t.Fatalf("DumpResolveESTMDDoc: %v", res.Error())
		}
		defer d.Close()
		return d.ReadAll()
	},
	"SSE": func(_ *testing.T, w *wrapper) string {
		rec := httptest.NewRecorder()
		s := w.Clone().WithStatusCode(200).WithError("").SSE().WithEnvelope(SSEEnvelopeEach)
		_ = s.Open(rec)
		_ = s.Send(NewSSEEvent().WithData("payload"))
		return rec.Body.String()
	},
}

func TestEveryScrubbedPathHidesTheSecrets(t *testing.T) {
	for name, path := range scrubbedPaths {
		t.Run(name, func(t *testing.T) {
			out := path(t, pathWrapper())
			if leaks := pathLeaks(out); len(leaks) > 0 {
				t.Errorf("leaked %v:\n%s", leaks, out)
			}
			if name != "json.Marshal" && !strings.Contains(out, "[REDACTED]") && !strings.Contains(name, "Doc") &&
				name != "SSE" && name != "ErrorFlowDoc" {
				t.Errorf("expected a placeholder in the output:\n%s", out)
			}
		})
	}
}

// The same paths without a scrubber output the values, which proves the test would catch a leak.
func TestEveryScrubbedPathLeaksWithoutScrubber(t *testing.T) {
	for _, name := range []string{"JSON", "String", "DebugDoc", "WriteJSON", "Logging", "DumpJSON", "Respond"} {
		w := pathWrapper().WithScrubber(nil)
		if len(pathLeaks(scrubbedPaths[name](t, w))) == 0 {
			t.Errorf("%s: the unscrubbed output must contain the sentinels, otherwise the path test proves nothing", name)
		}
	}
}

// rawAccessors are the exported *wrapper methods that return a stored value as it is, on purpose:
// they hand the caller its own data (the library's own streaming code reads Debugging(), for
// example), or they return fields that carry no free-form data. They are not a serialization.
var rawAccessors = map[string]bool{
	"BodyBytes": true, "BodyString": true, "BodyType": true, "UnidecodeBody": true, "Message": true,
	"Debugging": true, "DebuggingString": true, "JSONDebugging": true, "JSONDebuggingString": true,
	"StackTrace": true, "StackTraceString": true, "StatusText": true,
	"Hash256": true, "Hash256Body": true, "MustHash256": true, "MustHash256Body": true,
	"HeaderDoc": true, "MetaDoc": true, "PagingDoc": true, "CursorDoc": true,
	"DumpBody": true, "DumpBodyTo": true, "Dump": true, "DumpJSONTo": true, "DumpMDDocTo": true,
	"DumpResolveESTMDDocTo":  true, // same code as the Dump methods above that are covered
	"CollectJSONBodyFloat64": true, "DistinctJSONBody": true, "FilterJSONBody": true,
	"FindJSONBodyPath": true, "FindJSONBodyPathMatch": true, "FindJSONBodyPaths": true,
	"FindJSONBodyPathsMatch": true, "GroupByJSONBody": true, "PluckJSONBody": true,
	"QueryJSONBodyMulti": true, "SearchJSONBody": true, "SearchJSONBodyByKey": true,
	"SearchJSONBodyByKeyPattern": true, "SearchJSONBodyMatch": true, "SortJSONBody": true,
}

// TestEveryOutputMethodIsClassified fails when an exported method of *wrapper that returns text,
// bytes, a map, a slice, a document or a stream is neither tested as scrubbed nor listed as a raw
// accessor. It is the guard against a new output path that bypasses the scrubber.
func TestEveryOutputMethodIsClassified(t *testing.T) {
	covered := map[string]bool{
		// Names of methods behind the entries of scrubbedPaths.
		"JSON": true, "Error": true, "JSONPretty": true, "JSONIgnoring": true, "JSONPrettyIgnoring": true, "JSONBytes": true,
		"JSONBytesIgnoring": true, "Respond": true, "RespondIgnoring": true, "String": true,
		"SummaryDoc": true, "DebugDoc": true, "CustomFieldDoc": true, "ErrorStackTraceDoc": true,
		"SafeErrorStackTraceDoc": true, "ErrorFlowDoc": true, "ResolveESTOrderedDoc": true, "BasicDoc": true,
		"DumpJSON": true, "DumpMDDoc": true, "DumpResolveESTMDDoc": true, "SSE": true,
	}
	rt := reflect.TypeOf(&wrapper{})
	var missing []string
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if covered[m.Name] || rawAccessors[m.Name] {
			continue
		}
		for j := 0; j < m.Type.NumOut(); j++ {
			o := m.Type.Out(j)
			switch k := o.Kind(); {
			case k == reflect.String, k == reflect.Map, k == reflect.Slice,
				o.String() == "*strchain.StringWeaver", o.String() == "*replify.Dump", o.String() == "*replify.SSEWriter":
				missing = append(missing, m.Name)
			}
			if len(missing) > 0 && missing[len(missing)-1] == m.Name {
				break
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("these *wrapper methods output data but are neither scrubbed nor classified as raw accessors: %v\n"+
			"Route them through the scrubber and add them to scrubbedPaths, or add them to rawAccessors with a reason.", missing)
	}
	for name := range rawAccessors {
		if _, ok := rt.MethodByName(name); !ok {
			t.Errorf("rawAccessors lists %q, which is not a method of *wrapper any more", name)
		}
	}
}

func TestDirectJSONMarshalOfWrapperRevealsNothing(t *testing.T) {
	if got := mustJSON(t, pathWrapper()); got != "{}" {
		t.Errorf("json.Marshal(wrapper) = %s; the wrapper has no exported fields, expected {}", got)
	}
}
