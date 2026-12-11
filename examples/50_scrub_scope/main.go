// Package main demonstrates what is scrubbed: debug and the issue message by default, WithScope to
// add the response message and meta, and the body, which is never scrubbed.
//
// Run:      go run ./examples/50_scrub_scope
// Expected: with the default scope only debug changes (message, meta and data keep the email);
// with the widened scope the message and meta custom fields change too; data keeps its email.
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

func build(s *replify.Scrubber) *replify.R {
	w := replify.New().OK().WithScrubber(s).
		WithMessage("welcome user@example.com").
		WithCustomFieldKV("tenant_secret", "example-secret").
		WithDebuggingKV("owner", "user@example.com").
		WithBody(map[string]string{"contact": "user@example.com"}) // a legitimate API value
	r := w.Reply()
	return &r
}

func report(name string, r *replify.R) error {
	env, err := exutil.Envelope(r.JSON())
	if err != nil {
		return err
	}
	meta, _ := env["meta"].(map[string]any)
	dbg, err := exutil.DebugJSON(r)
	if err != nil {
		return err
	}
	slogger.Info(name,
		slogger.String("message", env["message"].(string)),
		slogger.Any("custom_fields", meta["custom_fields"]),
		slogger.String("debug", dbg),
		slogger.Any("data", env["data"]),
	)
	return nil
}

func run() error {
	cfg := func() *replify.ScrubberConfig {
		return replify.NewScrubberConfig().
			RedactKeys("tenant_secret").
			RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`)
	}

	// Default scope: debug and the issue message.
	if err := report("default scope", build(cfg().MustBuild())); err != nil {
		return err
	}

	// Widened scope. There is no body scope: the body is the API's own data and is never scrubbed.
	wide := cfg().
		WithScope(replify.ScrubDebug, replify.ScrubIssue, replify.ScrubMessage, replify.ScrubMeta).
		MustBuild()
	return report("widened scope", build(wide))
}
