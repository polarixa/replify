package replify_test

import (
	"context"
	"fmt"
	"net/http/httptest"

	"github.com/polarixa/replify"
)

func ExampleSSEEvent_Encode() {
	b, _ := replify.NewSSEEvent().
		WithID("msg-123").
		WithEvent("token").
		WithData(map[string]string{"content": "Hello"}).
		WithRetry(3000).
		Encode()
	fmt.Printf("%q\n", b)
	// Output: "id: msg-123\nevent: token\nretry: 3000\ndata: {\"content\":\"Hello\"}\n\n"
}

func ExampleSSEEvent_Encode_multiline() {
	b, _ := replify.NewSSEEvent().WithData("line one\nline two").Encode()
	fmt.Printf("%q\n", b)
	// Output: "data: line one\ndata: line two\n\n"
}

func ExampleSSEEvent_WithTransliteration() {
	b, _ := replify.NewSSEEvent().
		WithTransliteration(). // opt-in: text fields become plain ASCII
		WithEvent("sự kiện").
		WithData("xin chào").
		Encode()
	fmt.Printf("%q\n", b)
	// Output: "event: su kien\ndata: xin chao\n\n"
}

func ExampleSSEEvent_Encode_keepAlive() {
	b, _ := replify.NewSSEEvent().WithComment("keep-alive").Encode()
	fmt.Printf("%q\n", b)
	// Output: ": keep-alive\n\n"
}

func ExampleSSEWriter_Send() {
	rec := httptest.NewRecorder() // in a handler this is the http.ResponseWriter
	s := replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone)
	if res := s.Open(rec); res.IsError() {
		return
	}
	_ = s.Send(replify.NewSSEEvent().WithEvent("token").WithData("Hello"))
	fmt.Println(rec.Header().Get("Content-Type"))
	fmt.Printf("%q\n", rec.Body.String())
	// Output:
	// text/event-stream; charset=utf-8
	// "event: token\ndata: Hello\n\n"
}

func ExampleSSEStream() {
	tokens := make(chan string)
	go func() {
		defer close(tokens)
		for _, t := range []string{"Hel", "lo"} {
			tokens <- t
		}
	}()

	rec := httptest.NewRecorder() // in a handler: rw, with r.Context() instead of Background
	res := replify.SSEStream(context.Background(),
		replify.New().OK().SSE().WithEnvelope(replify.SSEEnvelopeNone),
		rec, tokens,
		func(tok string) *replify.SSEEvent {
			return replify.NewSSEEvent().WithEvent("token").WithData(tok)
		})
	fmt.Println(res.IsError())
	fmt.Printf("%q\n", rec.Body.String())
	// Output:
	// false
	// "event: token\ndata: Hel\n\nevent: token\ndata: lo\n\n"
}
