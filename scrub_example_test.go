package replify_test

import (
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/polarixa/replify"
)

func debugJSON(w interface{ Respond() map[string]any }) string {
	b, _ := json.Marshal(w.Respond()["debug"])
	return string(b)
}

func ExampleNewScrubberConfig() {
	// Build once at start-up and share the result: a built Scrubber is immutable and safe for
	// concurrent use. MustBuild panics on an invalid pattern, so a typo fails at start-up.
	scrubber := replify.NewScrubberConfig().
		RedactKeys("authorization", "password", "cookie", "api_key").
		RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`). // emails
		WithRedactPlaceholder("[REDACTED]").
		MustBuild()

	headers := http.Header{"Authorization": {"Bearer abc"}, "Accept": {"application/json"}}
	w := replify.New().OK().
		WithScrubber(scrubber).
		WithDebuggingKV("raw_request", headers).           // the Authorization value is redacted
		WithDebuggingKV("user_email", "john@example.com"). // the email is redacted
		WithDebuggingKV("attempt", 3)                      // untouched

	fmt.Println(debugJSON(w))
	fmt.Println(w.Debugging()["user_email"]) // the stored data is never modified
	// Output:
	// {"attempt":3,"raw_request":{"Accept":["application/json"],"Authorization":"[REDACTED]"},"user_email":"[REDACTED]"}
	// john@example.com
}

func ExampleScrubberConfig_Build() {
	_, err := replify.NewScrubberConfig().RedactRegex(`(unclosed`).Build()
	fmt.Println(err != nil)
	// Output: true
}

func ExampleDefaultSensitiveKeys() {
	// The preset is opt-in: nothing is scrubbed unless you pass it on.
	scrubber := replify.NewScrubberConfig().
		RedactKeys(replify.DefaultSensitiveKeys()...).
		MustBuild()

	w := replify.New().OK().WithScrubber(scrubber).
		WithDebuggingKV("access_token", "t-1").
		WithDebuggingKV("page", 2)
	fmt.Println(debugJSON(w))
	// Output: {"access_token":"[REDACTED]","page":2}
}

func ExampleSetDefaultScrubber() {
	// A process-wide safety net: every wrapper without its own scrubber uses it.
	replify.SetDefaultScrubber(replify.NewScrubberConfig().RedactKeys("password").MustBuild())
	defer replify.SetDefaultScrubber(nil)

	fmt.Println(debugJSON(replify.New().OK().WithDebuggingKV("password", "hunter2")))
	// A wrapper can opt out.
	fmt.Println(debugJSON(replify.New().OK().WithoutScrubbing().WithDebuggingKV("password", "hunter2")))
	// Output:
	// {"password":"[REDACTED]"}
	// {"password":"hunter2"}
}
