// Package main demonstrates the smallest working scrubber: redact by key and by regex, attach it
// with WithScrubber, and see that the response is redacted while the stored data is untouched.
//
// Run:      go run ./examples/46_scrub_quickstart
// Expected: a "response debug" line with Authorization and the email replaced by [REDACTED] and
// "attempt" and "Accept" left as they were, then a "stored data" line that still has the email.
package main

import (
	"fmt"
	"net/http"
	"os"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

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

func run() error {
	// Build once at start-up and share the result. MustBuild panics on an invalid pattern, so a
	// typo fails at start-up and never at request time.
	scrubber := replify.NewScrubberConfig().
		RedactKeys("authorization", "password").
		RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`). // emails
		MustBuild()

	headers := http.Header{"Authorization": {"Bearer example-token"}, "Accept": {"application/json"}}
	w := replify.New().OK().
		WithScrubber(scrubber).
		WithDebuggingKV("raw_request", headers).           // the Authorization value is redacted
		WithDebuggingKV("user_email", "user@example.com"). // the email matches the pattern
		WithDebuggingKV("attempt", 3)                      // untouched

	dbg, err := exutil.DebugJSON(w)
	if err != nil {
		return err
	}
	slogger.Info("response debug", slogger.String("debug", dbg))

	// The scrubber works on a copy: the data you stored is never modified.
	slogger.Info("stored data", slogger.String("user_email", fmt.Sprint(w.Debugging()["user_email"])))
	return nil
}
