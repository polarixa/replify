// Package main demonstrates that every way a wrapper is output goes through the scrubber: JSON,
// Respond, WriteJSON, String, fmt, Logging, the debug document, and DumpJSON. Debugging() is the
// exception: it returns your own data.
//
// Run:      go run ./examples/56_scrub_output_paths
// Expected: one line per path with leaked=false, and "Debugging()" with leaked=true.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

const secret = "example-secret-value"

func main() {
	// Development logger: text formatter on stdout. Use slogger.NewJSONFormatter() in production.
	slogger.SetGlobalLogger(slogger.New(
		slogger.WithOutput(os.Stdout),
		slogger.WithLevel(slogger.DebugLevel),
	))
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

func newWrapper() *replify.R {
	scrubber := replify.NewScrubberConfig().RedactKeys("password").RedactRegex(secret).MustBuild()
	w := replify.New().WithScrubber(scrubber).InternalServerError().
		WithMessage("failed").
		WithError("upstream said "+secret).
		WithDebuggingKV("password", secret)
	r := w.Reply()
	return &r
}

func run() error {
	var buf bytes.Buffer
	logger := slogger.New(slogger.WithOutput(&buf), slogger.WithLevel(slogger.DebugLevel))

	paths := []struct {
		name string
		out  func(r *replify.R) (string, error)
	}{
		{"JSON", func(r *replify.R) (string, error) { return r.JSON(), nil }},
		{"Respond", func(r *replify.R) (string, error) { b, err := json.Marshal(r.Respond()); return string(b), err }},
		{"WriteJSON", func(r *replify.R) (string, error) {
			rec := httptest.NewRecorder()
			r.WriteJSON(rec)
			return rec.Body.String(), nil
		}},
		{"String", func(r *replify.R) (string, error) { return r.String(), nil }},
		{"fmt %v", func(r *replify.R) (string, error) { return fmt.Sprintf("%v", r), nil }},
		{"Logging", func(r *replify.R) (string, error) {
			buf.Reset()
			r.Logging(logger)
			return buf.String(), nil
		}},
		{"DebugDoc", func(r *replify.R) (string, error) { return r.DebugDoc().String(), nil }},
		{"DumpJSON", func(r *replify.R) (string, error) {
			d, res := r.DumpJSON()
			if d == nil {
				return "", res.Cause()
			}
			defer d.Close()
			return d.ReadAll(), nil
		}},
		// Debugging() hands you the data you stored: it is the one accessor that is not scrubbed.
		{"Debugging()", func(r *replify.R) (string, error) { return fmt.Sprint(r.Debugging()), nil }},
	}
	for _, p := range paths {
		out, err := p.out(newWrapper())
		if err != nil {
			return fmt.Errorf("%s: %w", p.name, err)
		}
		slogger.Info(p.name, slogger.Bool("leaked", strings.Contains(out, secret)))
	}
	return nil
}
