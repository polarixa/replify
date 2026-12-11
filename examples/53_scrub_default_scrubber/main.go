// Package main demonstrates the process-wide default scrubber: a safety net for a forgotten
// WithScrubber, a wrapper's own scrubber winning over it, and the opt-out.
//
// Run:      go run ./examples/53_scrub_default_scrubber
// Expected: "New" and "Acquire" are redacted by the default, "own scrubber" uses <own> and leaves
// password alone, "opted out" shows the raw value, "default removed" shows the raw value again.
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

func show(name string, w *replify.R) error {
	dbg, err := exutil.DebugJSON(w)
	if err != nil {
		return err
	}
	slogger.Info(name, slogger.String("debug", dbg))
	return nil
}

func run() error {
	// Set it once at start-up. It is global state, so tests should restore the previous value.
	replify.SetDefaultScrubber(replify.NewScrubberConfig().RedactKeys("password").MustBuild())

	n := replify.New().OK().WithDebuggingKV("password", "hunter2").Reply()
	if err := show("New", &n); err != nil {
		return err
	}

	pooled := replify.Acquire()
	a := pooled.OK().WithDebuggingKV("password", "hunter2").Reply()
	if err := show("Acquire", &a); err != nil {
		return err
	}
	pooled.Release()

	// A wrapper's own scrubber replaces the default; it does not add to it.
	own := replify.NewScrubberConfig().RedactKeys("note").WithRedactPlaceholder("<own>").MustBuild()
	o := replify.New().OK().WithScrubber(own).WithDebuggingKV("password", "hunter2").WithDebuggingKV("note", "n").Reply()
	if err := show("own scrubber", &o); err != nil {
		return err
	}

	// Opt out for one wrapper: WithoutScrubbing, or WithScrubber(nil).
	x := replify.New().OK().WithoutScrubbing().WithDebuggingKV("password", "hunter2").Reply()
	if err := show("opted out", &x); err != nil {
		return err
	}

	replify.SetDefaultScrubber(nil) // remove the default
	d := replify.New().OK().WithDebuggingKV("password", "hunter2").Reply()
	return show("default removed", &d)
}
