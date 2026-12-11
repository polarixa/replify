// Package main demonstrates DefaultSensitiveKeys, the opt-in preset: nothing is scrubbed until you
// pass it to RedactKeys, and you can extend it with your own keys.
//
// Run:      go run ./examples/54_scrub_presets
// Expected: "no scrubber config" leaves every value; "preset" redacts the credential keys; "preset
// plus own keys" also redacts tenant_id.
package main

import (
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

func payload() map[string]any {
	return map[string]any{
		"Password": "hunter2", "access_token": "t1", "Set-Cookie": "sid=1", "x-api-key": "k",
		"tenant_id": "t-42", "page": 2,
	}
}

func show(name string, s *replify.Scrubber) error {
	w := replify.New().OK().WithScrubber(s).WithDebugging(payload())
	dbg, err := exutil.DebugJSON(w)
	if err != nil {
		return err
	}
	slogger.Info(name, slogger.String("debug", dbg))
	return nil
}

func run() error {
	// The list is a copy; changing it does not change the preset.
	keys := replify.DefaultSensitiveKeys()
	slogger.Info("preset", slogger.Int("count", len(keys)), slogger.String("keys", strings.Join(keys, ",")))

	// A scrubber with no keys and no patterns changes nothing.
	if err := show("no keys configured", replify.NewScrubberConfig().MustBuild()); err != nil {
		return err
	}
	if err := show("preset", replify.NewScrubberConfig().RedactKeys(keys...).MustBuild()); err != nil {
		return err
	}
	own := replify.NewScrubberConfig().RedactKeys(keys...).RedactKeys("tenant_id").MustBuild()
	return show("preset plus own keys", own)
}
