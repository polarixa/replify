// Package main demonstrates scrubbing an error response: the issue message in the JSON, the stack
// trace in debug, fmt printing (which calls Error), and Cause, which stays the original error.
//
// Run:      go run ./examples/51_scrub_errors
// Expected: issue.message and Error() show [REDACTED] instead of the email, one stack frame (main.run)
// is replaced, and "cause (raw)" still holds the original text.
package main

import (
	"fmt"
	"os"
	"strings"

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
	scrubber := replify.NewScrubberConfig().
		RedactRegex(
			`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`, // emails in the error text
			`main\.run`, // a frame you do not want to show, to illustrate the stack trace
		).
		MustBuild()

	w := replify.New().
		WithScrubber(scrubber).
		InternalServerError().
		WithError("lookup failed for user@example.com").
		InjectStackTrace() // adds debug["error_stack_trace"]

	env, err := exutil.Envelope(w.JSON())
	if err != nil {
		return err
	}
	issue, _ := env["issue"].(map[string]any)
	slogger.Info("issue", slogger.Any("message", issue["message"]))

	// Frames whose text matched a pattern are replaced; the others are kept.
	frames, _ := w.Debugging()["error_stack_trace"].([]string) // the stored trace is untouched
	dbg, _ := env["debug"].(map[string]any)
	scrubbed, _ := dbg["error_stack_trace"].([]any)
	redacted := 0
	for _, f := range scrubbed {
		if s, _ := f.(string); strings.HasPrefix(s, replify.DefaultScrubPlaceholder) {
			redacted++
		}
	}
	slogger.Info("stack trace", slogger.Int("frames", len(frames)), slogger.Int("redacted_frames", redacted))

	// fmt calls Error(), which is scrubbed too, so printing a wrapper does not leak.
	slogger.Info("printed", slogger.String("fmt", fmt.Sprintf("%v", w)))

	// Cause returns the original error value for code that needs it; it is not scrubbed.
	slogger.Info("cause (raw)", slogger.Err(w.Cause()))
	return nil
}
