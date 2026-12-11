// Package main demonstrates that the scrubber fails closed: a depth bomb, a string above the size
// cap, a channel, a function, a panicking MarshalJSON and a node-limit hit all produce [REDACTED]
// instead of the original value, and the response is still valid JSON.
//
// A cyclic value is not shown: the wrapper's own response cache hashes debug before the scrubber
// runs and cannot hash a cycle (see the findings in examples/README.md).
//
// Run:      go run ./examples/55_scrub_fail_closed
// Expected: six lines, each with leaked=false, valid=true and has_placeholder=true.
package main

import (
	"encoding/json"
	"os"
	"strings"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/pkg/slogger"
)

const secret = "example-secret-value"

type panicking struct{}

func (panicking) MarshalJSON() ([]byte, error) { panic("boom " + secret) }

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
	deep := any(secret)
	for i := 0; i < 200; i++ {
		deep = map[string]any{"d": deep}
	}

	wide := map[string]any{}
	for i := 0; i < 100; i++ {
		wide[string(rune('a'+i%26))+string(rune('a'+i/26))] = secret
	}

	// Limits: depth 32, 10,000 nodes and 64 KiB per string by default; WithLimits changes them.
	scrubber := replify.NewScrubberConfig().
		RedactRegex(secret).
		WithLimits(0, 40, 1024).
		MustBuild()

	cases := []struct {
		name  string
		value any
	}{
		{"depth bomb", deep},
		{"string above the cap", strings.Repeat("a", 5000) + secret},
		{"channel", make(chan int)},
		{"panicking MarshalJSON", panicking{}},
		{"node limit", wide},
		{"function", func() {}},
	}
	for _, c := range cases {
		out := replify.New().OK().WithScrubber(scrubber).WithDebuggingKV("value", c.value).JSON()
		slogger.Info(c.name,
			slogger.Bool("leaked", strings.Contains(out, secret)),
			slogger.Bool("valid", json.Valid([]byte(out))),
			slogger.Bool("has_placeholder", strings.Contains(out, replify.DefaultScrubPlaceholder)),
		)
	}
	return nil
}
