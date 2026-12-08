// Package main shows the most common real-life use of SSE: streaming an LLM chat completion.
// POST /v1/chat answers with "token" events, then one "done" event with the token usage; the
// client rebuilds the answer as the tokens arrive. An empty prompt is rejected with a normal
// replify JSON 400 before any stream starts.
//
// Run:      go run ./examples/39_sse_llm_chat
// Expected: the response status, one line per token, the "done" usage, the rebuilt answer,
// and a 400 for the empty prompt.
//
// Notes: the model is a fake that emits words with a short delay; replace generate with a real
// client. The sender watches the request context so a disconnect stops generation.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"time"

	"github.com/polarixa/replify"
	"github.com/polarixa/replify/examples/internal/exutil"
	"github.com/polarixa/replify/pkg/slogger"
)

type chatRequest struct {
	Prompt string `json:"prompt"`
}

// chunk is what the model produces: a piece of text, or the final usage.
type chunk struct {
	Text   string
	Done   bool
	Tokens int
}

func main() {
	exutil.SetupLogger()
	if err := run(); err != nil {
		slogger.Fatal("example failed", slogger.Err(err))
	}
}

// generate is a fake model: it streams the words of a canned answer, then the usage.
func generate(ctx context.Context, prompt string) <-chan chunk {
	out := make(chan chunk)
	go func() {
		defer close(out)
		words := strings.Fields("Server-Sent Events stream tokens to the browser over one HTTP response.")
		for _, w := range words {
			select {
			case out <- chunk{Text: w + " "}:
				time.Sleep(5 * time.Millisecond)
			case <-ctx.Done():
				return
			}
		}
		select {
		case out <- chunk{Done: true, Tokens: len(words) + len(strings.Fields(prompt))}:
		case <-ctx.Done():
		}
	}()
	return out
}

func chat(rw http.ResponseWriter, r *http.Request) {
	var req chatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Prompt) == "" {
		// Not a stream: Open writes the normal replify JSON response for a failed wrapper.
		replify.New().WithStatusCode(http.StatusBadRequest).WithMessage("prompt is required").SSE().Open(rw)
		return
	}
	res := replify.SSEStream(r.Context(), replify.New().OK().WithMessage("chat completion").SSE(), rw,
		generate(r.Context(), req.Prompt), func(c chunk) *replify.SSEEvent {
			if c.Done {
				return replify.NewSSEEvent().WithEvent("done").WithData(map[string]int{"total_tokens": c.Tokens})
			}
			return replify.NewSSEEvent().WithEvent("token").WithData(map[string]string{"content": c.Text})
		})
	if res.IsError() {
		slogger.Warn("chat stream ended", slogger.Err(res.Cause()))
	}
}

func ask(url, prompt string) error {
	body, err := json.Marshal(chatRequest{Prompt: prompt})
	if err != nil {
		return err
	}
	resp, err := http.Post(url+"/v1/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	slogger.Info("response", slogger.Int("status", resp.StatusCode), slogger.String("content_type", resp.Header.Get("Content-Type")))
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		return nil // a normal JSON response, no stream
	}

	var answer strings.Builder
	err = exutil.ReadEvents(resp.Body, func(ev exutil.Event) bool {
		switch ev.Name {
		case "token":
			var t struct{ Content string }
			if json.Unmarshal([]byte(ev.Data), &t) == nil {
				answer.WriteString(t.Content)
				slogger.Info("token", slogger.String("content", t.Content))
			}
		case "done":
			slogger.Info("done", slogger.String("usage", ev.Data))
		}
		return true
	})
	slogger.Info("answer", slogger.String("text", strings.TrimSpace(answer.String())))
	return err
}

func run() error {
	srv := httptest.NewServer(http.HandlerFunc(chat))
	defer srv.Close()
	if err := ask(srv.URL, "What is SSE?"); err != nil {
		return err
	}
	return ask(srv.URL, "") // rejected before any stream starts
}
