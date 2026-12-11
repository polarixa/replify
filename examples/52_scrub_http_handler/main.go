// Package main demonstrates scrubbing in a real handler: POST /v1/users validates its input and, on
// failure, puts the request details (headers, query, raw body) in debug to help the developer. The
// shared scrubber makes sure the client never receives the credentials in them.
//
// Run:      go run ./examples/52_scrub_http_handler
// Expected: a 400 response whose debug has Authorization, password and the email as [REDACTED],
// "leaked=false", and a 201 for a valid request.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

// scrubber is built once and shared by every request.
var scrubber = replify.NewScrubberConfig().
	RedactKeys(replify.DefaultSensitiveKeys()...).
	RedactRegex(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b`).
	MustBuild()

type createUser struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func createUserHandler(rw http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		replify.New().WithScrubber(scrubber).InternalServerError().WithErrorAck(err).WriteJSON(rw)
		return
	}
	var in createUser
	if err := json.Unmarshal(raw, &in); err != nil || !strings.Contains(in.Email, "@") || len(in.Password) < 8 {
		// Put the PARSED body in debug, not the raw string: keys can only be matched in a structure.
		// A secret inside a string, such as {"password":"x"} kept as text, is found only by a regex.
		var body any = string(raw)
		var parsed any
		if json.Unmarshal(raw, &parsed) == nil {
			body = parsed
		}
		// Handy while developing, dangerous in production: the scrubber is the safety net.
		replify.New().WithScrubber(scrubber).BadRequest().
			WithMessage("invalid user").
			WithDebuggingKV("request_headers", r.Header).
			WithDebuggingKV("request_query", r.URL.Query()).
			WithDebuggingKV("request_body", body).
			WriteJSON(rw)
		return
	}
	replify.New().WithScrubber(scrubber).Created().WithBody(map[string]string{"email": in.Email}).WriteJSON(rw)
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

func post(url, body string) (int, string, error) {
	req, err := http.NewRequest(http.MethodPost, url+"/v1/users?token=example-token", strings.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Authorization", "Bearer example-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(out), err
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(createUserHandler))
	defer srv.Close()

	// Invalid request: the debug explains what arrived, minus the secrets.
	status, body, err := post(srv.URL, `{"email":"user@example.com","password":"short"}`)
	if err != nil {
		return fmt.Errorf("post invalid user: %w", err)
	}
	env, err := exutil.Envelope(body)
	if err != nil {
		return err
	}
	dbg, _ := json.Marshal(env["debug"])
	leaked := strings.Contains(body, "example-token") || strings.Contains(body, "short") || strings.Contains(body, "user@example.com")
	slogger.Info("invalid request", slogger.Int("status", status), slogger.String("debug", string(dbg)), slogger.Bool("leaked", leaked))
	if leaked {
		return fmt.Errorf("the response leaked a credential")
	}

	// Valid request: the body is the API's own data and is not scrubbed.
	status, body, err = post(srv.URL, `{"email":"user@example.com","password":"long-enough-1"}`)
	if err != nil {
		return fmt.Errorf("post valid user: %w", err)
	}
	slogger.Info("valid request", slogger.Int("status", status), slogger.Bool("has_email", strings.Contains(body, "user@example.com")))
	return nil
}
