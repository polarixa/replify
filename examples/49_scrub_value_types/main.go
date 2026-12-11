// Package main demonstrates the value types the scrubber walks: http.Header, url.Values, structs
// (matched by JSON name, json:"-" is not output), pointers, slices of maps, json.RawMessage and a
// type with its own MarshalJSON.
//
// Run:      go run ./examples/49_scrub_value_types
// Expected: one "debug" line in which every password, token and email is [REDACTED] and every other
// value (name, page, 1.50, "ok") is unchanged.
package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

// account is matched by JSON name: password is redacted, Internal is never output (json:"-").
type account struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Internal string `json:"-"`
}

// card hides its fields behind MarshalJSON; the scrubber checks what it encodes to.
type card struct{ Number string }

func (c card) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"number": c.Number, "token": "tok_example"})
}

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
		RedactKeys("password", "token", "authorization").
		RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`).
		MustBuild()

	w := replify.New().OK().WithScrubber(scrubber).
		WithDebuggingKV("header", http.Header{"Authorization": {"Bearer example-token"}, "Accept": {"*/*"}}).
		WithDebuggingKV("query", url.Values{"token": {"example-token"}, "page": {"2"}}).
		WithDebuggingKV("account", &account{Name: "alice", Password: "hunter2", Internal: "x"}).
		WithDebuggingKV("rows", []any{map[string]any{"token": "t", "id": 1}, "ok"}).
		WithDebuggingKV("raw", json.RawMessage(`{"password":"p","ratio":1.50,"mail":"a@example.com"}`)).
		WithDebuggingKV("card", card{Number: "4111"})

	dbg, err := exutil.DebugJSON(w)
	if err != nil {
		return err
	}
	slogger.Info("debug", slogger.String("debug", dbg))
	return nil
}
