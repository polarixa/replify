// Package main demonstrates how keys are matched: case and the separators "_", "-" and space are
// ignored, a sensitive key replaces its whole subtree, X-API-Key is a different key, and
// RedactKeysContaining is the broader opt-in form (and over-matches).
//
// Run:      go run ./examples/47_scrub_key_matching
// Expected: "exact" redacts api_key, api-key, apiKey, API_KEY and the "authorization" subtree but
// not x-api-key or user; "contains" also redacts access_token, refreshToken and tokenizer.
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

func payload() map[string]any {
	return map[string]any{
		"api_key": "k1", "api-key": "k2", "apiKey": "k3", "API_KEY": "k4", "x-api-key": "k5",
		"user":          "alice",
		"authorization": map[string]any{"scheme": "Bearer", "value": "example-token"},
		"access_token":  "t1", "refreshToken": "t2", "tokenizer": "not a secret",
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
	// Exact match on the normalized key. "x-api-key" normalizes to "xapikey": list it to redact it.
	exact := replify.NewScrubberConfig().RedactKeys("api_key", "authorization").MustBuild()
	if err := show("exact", exact); err != nil {
		return err
	}

	// A fragment match is broader: "token" also hits "tokenizer", a key nobody meant to redact.
	contains := replify.NewScrubberConfig().
		RedactKeys("api_key", "authorization", "x-api-key").
		RedactKeysContaining("token").
		MustBuild()
	return show("contains", contains)
}
