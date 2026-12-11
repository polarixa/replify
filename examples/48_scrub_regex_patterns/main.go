// Package main demonstrates RedactRegex: a partial match inside a longer string, several patterns
// applied in order, a custom placeholder, and Build reporting an invalid pattern as an error.
//
// Run:      go run ./examples/48_scrub_regex_patterns
// Expected: only the matched part of each string is replaced; the "invalid pattern" line shows the
// error from Build, and nothing panics.
package main

import (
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
	// Use [A-Za-z]{2,} for the top-level domain: [A-Z|a-z] also matches a literal "|".
	// Patterns run in the order they were added, each on the output of the previous one.
	scrubber, err := replify.NewScrubberConfig().
		RedactRegex(
			`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`, // emails
			`\bBearer\s+[A-Za-z0-9._~+/=-]+`,                     // bearer tokens
			`\b\d{4}[ -]?\d{4}[ -]?\d{4}[ -]?\d{4}\b`,            // card-like numbers
		).
		WithRedactPlaceholder("***").
		Build()
	if err != nil {
		return err
	}

	w := replify.New().OK().WithScrubber(scrubber).
		WithDebuggingKV("log_line", "user user@example.com sent Bearer example-token from 10.0.0.1").
		WithDebuggingKV("sql", "SELECT * FROM cards WHERE number = '4111 1111 1111 1111' LIMIT 1").
		WithDebuggingKV("recipients", []string{"a@example.com", "no secret here"})
	dbg, err := exutil.DebugJSON(w)
	if err != nil {
		return err
	}
	w.Logging()
	slogger.Info("scrubbed", slogger.String("debug", dbg))

	// A bad pattern is an error from Build (MustBuild would panic at start-up instead).
	_, err = replify.NewScrubberConfig().RedactRegex(`(unclosed`).Build()
	slogger.Info("invalid pattern", slogger.Bool("rejected", err != nil), slogger.Err(err))
	return nil
}
