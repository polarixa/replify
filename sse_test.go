package replify_test

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"

	"github.com/polarixa/replify"
)

// sseRes is the part of a replify *wrapper the SSE tests inspect (the type itself is unexported).
type sseRes interface {
	IsError() bool
	Cause() error
	StatusCode() int
}

// resErr converts an SSE result wrapper to the error it carries (nil on success).
func resErr(r sseRes) error {
	if !r.IsError() {
		return nil
	}
	return r.Cause()
}

// sseParsed is one event as a spec-compliant client would dispatch it.
type sseParsed struct {
	ID, Event, Data string
	Retry           int
	HasRetry        bool
	Comments        []string
	HasData         bool
}

// parseSSE is a small reference parser for the WHATWG "Server-sent events" wire format
// (test only). Lines end in \n, \r\n or \r; a blank line dispatches the pending event.
func parseSSE(r io.Reader) []sseParsed {
	raw, _ := io.ReadAll(r)
	s := strings.ReplaceAll(string(raw), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	var out []sseParsed
	var cur sseParsed
	var data []string
	pending := false
	flush := func() {
		if pending {
			if len(data) > 0 {
				cur.Data = strings.Join(data, "\n")
				cur.HasData = true
			}
			out = append(out, cur)
		}
		cur, data, pending = sseParsed{}, nil, false
	}
	sc := bufio.NewScanner(strings.NewReader(s))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			flush()
			continue
		}
		if line[0] == ':' {
			cur.Comments = append(cur.Comments, strings.TrimPrefix(line[1:], " "))
			pending = true
			continue
		}
		name, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		pending = true
		switch name {
		case "id":
			if !strings.Contains(value, "\x00") {
				cur.ID = value
			}
		case "event":
			cur.Event = value
		case "data":
			data = append(data, value)
		case "retry":
			if n, err := strconv.Atoi(value); err == nil && n >= 0 {
				cur.Retry, cur.HasRetry = n, true
			}
		}
	}
	return out
}

func TestSSEEvent_Encode_Table(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ev   *replify.SSEEvent
		want string
	}{
		{"data only", replify.NewSSEEvent().WithData("hello"), "data: hello\n\n"},
		{"all fields", replify.NewSSEEvent().WithComment("c").WithID("7").WithEvent("token").WithRetry(3000).WithData("x"),
			": c\nid: 7\nevent: token\nretry: 3000\ndata: x\n\n"},
		{"json map", replify.NewSSEEvent().WithEvent("token").WithData(map[string]string{"content": "Hello"}),
			"event: token\ndata: {\"content\":\"Hello\"}\n\n"},
		{"struct", replify.NewSSEEvent().WithData(struct {
			N int `json:"n"`
		}{5}), "data: {\"n\":5}\n\n"},
		{"bytes", replify.NewSSEEvent().WithData([]byte("raw")), "data: raw\n\n"},
		{"int", replify.NewSSEEvent().WithData(42), "data: 42\n\n"},
		{"negative int64", replify.NewSSEEvent().WithData(int64(-3)), "data: -3\n\n"},
		{"uint8", replify.NewSSEEvent().WithData(uint8(9)), "data: 9\n\n"},
		{"bool", replify.NewSSEEvent().WithData(true), "data: true\n\n"},
		{"float", replify.NewSSEEvent().WithData(1.5), "data: 1.5\n\n"},
		{"slice stays JSON", replify.NewSSEEvent().WithData([]int{1, 2}), "data: [1,2]\n\n"},
		{"nil data, event only", replify.NewSSEEvent().WithEvent("ping"), "event: ping\n\n"},
		{"comment only", replify.NewSSEEvent().WithComment("keep-alive"), ": keep-alive\n\n"},
		{"empty comment", replify.NewSSEEvent().WithComment(""), ":\n\n"},
		{"multiline LF", replify.NewSSEEvent().WithData("a\nb"), "data: a\ndata: b\n\n"},
		{"multiline CRLF", replify.NewSSEEvent().WithData("a\r\nb"), "data: a\ndata: b\n\n"},
		{"multiline CR", replify.NewSSEEvent().WithData("a\rb"), "data: a\ndata: b\n\n"},
		{"empty line inside", replify.NewSSEEvent().WithData("a\n\nb"), "data: a\ndata:\ndata: b\n\n"},
		{"trailing newline", replify.NewSSEEvent().WithData("a\n"), "data: a\ndata:\n\n"},
		{"empty string data", replify.NewSSEEvent().WithData(""), "data:\n\n"},
		{"unicode", replify.NewSSEEvent().WithData("xin chào 世界 🚀"), "data: xin chào 世界 🚀\n\n"},
		{"invalid utf8 replaced", replify.NewSSEEvent().WithData("a\xffb"), "data: a�b\n\n"},
		{"multiline comment", replify.NewSSEEvent().WithComment("a\nb"), ": a\n: b\n\n"},
		{"retry zero ignored", replify.NewSSEEvent().WithRetry(0).WithData("x"), "data: x\n\n"},
		{"retry negative ignored", replify.NewSSEEvent().WithRetry(-5).WithData("x"), "data: x\n\n"},
		{"empty id resets", replify.NewSSEEvent().WithID("").WithData("x"), "id:\ndata: x\n\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, res := tc.ev.Encode()
			err := resErr(res)
			if err != nil {
				t.Fatalf("Encode() error: %v", err)
			}
			if string(got) != tc.want {
				t.Fatalf("Encode() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSSEEvent_WithTransliteration(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ev   *replify.SSEEvent
		want string
	}{
		{"all text fields", replify.NewSSEEvent().WithTransliteration().WithComment("ghi chú").WithID("mã-1").
			WithEvent("sự kiện").WithData("xin chào 世界"), ": ghi chu\nid: ma-1\nevent: su kien\ndata: xin chao Shi Jie \n\n"},
		{"bytes data", replify.NewSSEEvent().WithTransliteration().WithData([]byte("café")), "data: cafe\n\n"},
		{"json data untouched", replify.NewSSEEvent().WithTransliteration().WithData(map[string]string{"k": "chào"}),
			"data: {\"k\":\"chào\"}\n\n"},
		{"off by default", replify.NewSSEEvent().WithData("chào"), "data: chào\n\n"},
		{"multiline", replify.NewSSEEvent().WithTransliteration().WithData("é\nà"), "data: e\ndata: a\n\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, res := tc.ev.Encode()
			if err := resErr(res); err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Fatalf("Encode() = %q, want %q", got, tc.want)
			}
		})
	}

	var nilEv *replify.SSEEvent
	if nilEv.WithTransliteration() != nil {
		t.Fatal("WithTransliteration on nil must return nil")
	}
}

func TestSSEEvent_Encode_RejectsInjection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		ev   *replify.SSEEvent
	}{
		{"event LF", replify.NewSSEEvent().WithEvent("a\ndata: evil")},
		{"event CR", replify.NewSSEEvent().WithEvent("a\rdata: evil")},
		{"id LF", replify.NewSSEEvent().WithID("1\nevent: x")},
		{"id CR", replify.NewSSEEvent().WithID("1\revent: x")},
		{"id NUL", replify.NewSSEEvent().WithID("1\x002")},
		{"empty event", replify.NewSSEEvent()},
		{"nil event", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, res := tc.ev.Encode()
			err := resErr(res)
			if !errors.Is(err, replify.ErrSSEInvalidField) {
				t.Fatalf("Encode() = %q, %v; want ErrSSEInvalidField", got, err)
			}
		})
	}

	// A comment may contain line breaks but can never inject a field.
	got, res := replify.NewSSEEvent().WithComment("x\ndata: evil\r\nevent: evil").Encode()
	err := resErr(res)
	if err != nil {
		t.Fatal(err)
	}
	evs := parseSSE(strings.NewReader(string(got)))
	if len(evs) != 1 || evs[0].HasData || evs[0].Event != "" {
		t.Fatalf("comment injected a field: %q -> %+v", got, evs)
	}
}

func TestSSEEvent_Encode_MarshalError(t *testing.T) {
	t.Parallel()

	for name, v := range map[string]any{"chan": make(chan int), "func": func() {}} {
		got, res := replify.NewSSEEvent().WithData(v).Encode()
		err := resErr(res)
		if err == nil {
			t.Fatalf("%s: Encode() = %q, want error", name, got)
		}
	}
}

func TestSSEEvent_Getters_NilSafe(t *testing.T) {
	t.Parallel()

	var e *replify.SSEEvent
	if e.WithID("x") != nil || e.WithEvent("x") != nil || e.WithData(1) != nil ||
		e.WithRetry(1) != nil || e.WithComment("x") != nil {
		t.Fatal("setters on nil must return nil")
	}
	if e.ID() != "" || e.Event() != "" || e.Data() != nil || e.Retry() != 0 || e.Comment() != "" {
		t.Fatal("getters on nil must return zero values")
	}
}

// TestSSEEvent_RoundTrip encodes events and parses them back with the reference parser.
func TestSSEEvent_RoundTrip(t *testing.T) {
	t.Parallel()

	var sb strings.Builder
	datas := []string{"one", "two\nlines", "a\n\nb", "trailing\n", "世界"}
	for i, d := range datas {
		b, res := replify.NewSSEEvent().WithID(strconv.Itoa(i)).WithEvent("e").WithRetry(100 + i).WithData(d).Encode()
		err := resErr(res)
		if err != nil {
			t.Fatal(err)
		}
		sb.Write(b)
	}
	got := parseSSE(strings.NewReader(sb.String()))
	if len(got) != len(datas) {
		t.Fatalf("parsed %d events, want %d", len(got), len(datas))
	}
	for i, d := range datas {
		if got[i].Data != d || got[i].ID != strconv.Itoa(i) || got[i].Event != "e" || got[i].Retry != 100+i {
			t.Fatalf("event %d = %+v, want data %q", i, got[i], d)
		}
	}
}

// FuzzSSEEvent_Encode checks the encoder invariants for arbitrary input: the output ends with a
// blank line, contains no other blank line unless the data has an empty line (which is written
// as "data:"), has only known fields, and round-trips the data.
func FuzzSSEEvent_Encode(f *testing.F) {
	f.Add("id", "event", "data\nmore", "comment", 10)
	f.Add("", "", "a\r\n\r\nb\r", "x\ny", -1)
	f.Add("1\n2", "e\r", "d", "", 0)
	f.Fuzz(func(t *testing.T, id, event, data, comment string, retry int) {
		ev := replify.NewSSEEvent().WithID(id).WithEvent(event).WithData(data).WithComment(comment).WithRetry(retry)
		out, res := ev.Encode()
		err := resErr(res)
		if err != nil {
			if !errors.Is(err, replify.ErrSSEInvalidField) {
				t.Fatalf("unexpected error type: %v", err)
			}
			return
		}
		s := string(out)
		if !strings.HasSuffix(s, "\n\n") || strings.HasSuffix(s, "\n\n\n") {
			t.Fatalf("bad terminator: %q", s)
		}
		body := strings.TrimSuffix(s, "\n")
		if strings.Contains(body, "\n\n") || strings.Contains(body, "\r") {
			t.Fatalf("unintended blank line or CR: %q", s)
		}
		for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
			switch {
			case strings.HasPrefix(line, ":"), line == "id:", line == "data:", line == "event:",
				strings.HasPrefix(line, "id: "), strings.HasPrefix(line, "event: "),
				strings.HasPrefix(line, "retry: "), strings.HasPrefix(line, "data: "):
			default:
				t.Fatalf("unknown field line %q in %q", line, s)
			}
		}
		evs := parseSSE(strings.NewReader(s))
		if len(evs) != 1 {
			t.Fatalf("parsed %d events from %q", len(evs), s)
		}
		// The transliterated variant must stay well-formed and be pure ASCII.
		asc, ares := replify.NewSSEEvent().WithID(id).WithEvent(event).WithData(data).WithComment(comment).
			WithRetry(retry).WithTransliteration().Encode()
		if ares.IsError() {
			if !errors.Is(ares.Cause(), replify.ErrSSEInvalidField) {
				t.Fatalf("unexpected transliterated error: %v", ares.Cause())
			}
		} else {
			for i := 0; i < len(asc); i++ {
				if asc[i] >= 0x80 {
					t.Fatalf("non-ASCII byte in transliterated output %q", asc)
				}
			}
			if !strings.HasSuffix(string(asc), "\n\n") || strings.Contains(strings.TrimSuffix(string(asc), "\n"), "\n\n") ||
				len(parseSSE(strings.NewReader(string(asc)))) != 1 {
				t.Fatalf("malformed transliterated output %q", asc)
			}
		}
		want := strings.ToValidUTF8(strings.ReplaceAll(strings.ReplaceAll(data, "\r\n", "\n"), "\r", "\n"), "�")
		if evs[0].Data != want {
			t.Fatalf("data round-trip: got %q want %q", evs[0].Data, want)
		}
	})
}
