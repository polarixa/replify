package replify

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/polarixa/replify/pkg/fj"
)

type clientUser struct {
	ID   int64    `json:"id"`
	Name string   `json:"name"`
	Tags []string `json:"tags"`
}

// fakeResponse is a response with a body that records that it was closed.
func fakeResponse(body string) (*http.Response, *closeRecorder) {
	rc := &closeRecorder{Reader: strings.NewReader(body)}
	return &http.Response{StatusCode: http.StatusOK, Body: rc}, rc
}

type closeRecorder struct {
	io.Reader
	closed bool
}

func (c *closeRecorder) Close() error { c.closed = true; return nil }

func TestClient_Roundtrip(t *testing.T) {
	want := clientUser{ID: 9007199254740993, Name: "123", Tags: []string{"a", "b"}}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		New().WithHeader(Created).WithMessage("made").WithBody(want).WriteJSON(rw)
	}))
	defer srv.Close()

	get := func() *http.Response {
		resp, err := srv.Client().Get(srv.URL)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	r, err := UnwrapHTTP(get())
	if err != nil || r.StatusCode() != 201 || r.Message() != "made" {
		t.Fatalf("UnwrapHTTP = %v, %v", r, err)
	}
	if got := r.QueryJSONBody("tags.1").String(); got != "b" {
		t.Errorf("tags.1 = %q", got)
	}
	got, r, err := Decode[clientUser](get())
	if err != nil || r == nil || !reflect.DeepEqual(got, want) {
		t.Errorf("Decode = %+v, %v", got, err)
	}
}

func TestClient_DataTypes(t *testing.T) {
	decode := func(data string) (any, error) {
		resp, _ := fakeResponse(`{"status_code":200,"data":` + data + `}`)
		v, _, err := Decode[any](resp)
		return v, err
	}
	for _, data := range []string{`"123"`, `"{\"a\":1}"`, `[]`, `{}`, `""`, `false`, `null`, `[1,"2"]`} {
		var want any
		if err := json.Unmarshal([]byte(data), &want); err != nil {
			t.Fatal(err)
		}
		if got, err := decode(data); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %#v, %v", data, got, err)
		}
	}
	resp, _ := fakeResponse(`{"status_code":200,"data":"123"}`)
	if got, _, err := Decode[string](resp); got != "123" || err != nil {
		t.Errorf("string = %q, %v", got, err)
	}
}

func TestClient_EnvelopeStatusAndFailures(t *testing.T) {
	// The transport says 200, the envelope 404.
	resp, body := fakeResponse(`{"status_code":404,"message":"no such user","data":{"name":"x"}}`)
	got, r, err := Decode[clientUser](resp)
	if err == nil || r == nil || r.StatusCode() != 404 || !r.IsError() || got.Name != "" {
		t.Errorf("Decode = %+v, %v, %v", got, r, err)
	}
	if !body.closed {
		t.Error("body not closed")
	}
	resp, _ = fakeResponse(`{"status_code":404}`)
	if r, err := UnwrapHTTP(resp); err != nil || r.StatusCode() != 404 {
		t.Errorf("UnwrapHTTP = %v, %v", r, err)
	}

	// Data that does not fit leaves nothing half filled.
	resp, _ = fakeResponse(`{"status_code":200,"data":{"name":"x","id":"not a number"}}`)
	got, r, err = Decode[clientUser](resp)
	var typeErr *json.UnmarshalTypeError
	if !errors.As(err, &typeErr) || r == nil || !reflect.DeepEqual(got, clientUser{}) {
		t.Errorf("Decode = %+v, %v, %v", got, r, err)
	}

	resp, _ = fakeResponse(`{"status_code":204}`)
	if got, r, err := Decode[clientUser](resp); err != nil || r == nil || got.Name != "" {
		t.Errorf("no data: %+v, %v", got, err)
	}
}

func TestClient_NotEnvelope(t *testing.T) {
	for _, payload := range []string{
		"", "<html>secret</html>", "null", `"x"`, "[1]", "{}", `{"foo":"secret"}`, `{"status_code":"200"}`,
		`{"status_code":0}`, `{"status_code":999}`, `{"status_code":200,}`, `{"status_code":200} secret`,
		`{"status_code":200`, `{"Status_Code":200}`,
		`{"status_code":200,"data":"` + strings.Repeat("a", maxEnvelopeBytes) + `"}`,
	} {
		resp, body := fakeResponse(payload)
		got, r, err := Decode[clientUser](resp)
		if !errors.Is(err, ErrNotEnvelope) || r == nil || r.StatusCode() != 502 || !r.IsError() || got.Name != "" {
			t.Errorf("%.40q: %v, %v", payload, r, err)
			continue
		}
		if !body.closed || strings.Contains(err.Error(), "secret") {
			t.Errorf("%.40q: closed = %v, err = %v", payload, body.closed, err)
		}
	}
	// No response, and a response without a Body or a status.
	for _, resp := range []*http.Response{nil, {}} {
		if r, err := UnwrapHTTP(resp); r == nil || r.StatusCode() != 502 || !errors.Is(err, ErrNotEnvelope) {
			t.Errorf("UnwrapHTTP(%v) = %v, %v", resp, r, err)
		}
		if _, r, err := Decode[clientUser](resp); r == nil || !errors.Is(err, ErrNotEnvelope) {
			t.Errorf("Decode(%v) = %v, %v", resp, r, err)
		}
		if _, _, r, err := DecodeOr[clientUser, clientProblem](resp); r == nil || !errors.Is(err, ErrNotEnvelope) {
			t.Errorf("DecodeOr(%v) = %v, %v", resp, r, err)
		}
	}
}

func TestClient_BodyAtLimit(t *testing.T) {
	const head, tail = `{"status_code":200,"data":"`, `"}`
	resp, _ := fakeResponse(head + strings.Repeat("a", maxEnvelopeBytes-len(head)-len(tail)) + tail)
	got, _, err := Decode[string](resp)
	if err != nil || len(got) != maxEnvelopeBytes-len(head)-len(tail) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
}

func TestClient_Concurrent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		id, _ := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
		New().WithHeader(OK).WithBody(clientUser{ID: id}).WriteJSON(rw)
	}))
	defer srv.Close()

	var wg sync.WaitGroup
	for i := range int64(32) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := srv.Client().Get(srv.URL + "?id=" + strconv.FormatInt(i, 10))
			if err != nil {
				t.Error(err)
				return
			}
			got, _, err := Decode[clientUser](resp)
			if err != nil || got.ID != i {
				t.Errorf("%d: %+v, %v", i, got, err)
			}
		}()
	}
	wg.Wait()
}

func TestClient_BodyStaysReadable(t *testing.T) {
	boom := errors.New("connection reset")
	reread := func(t *testing.T, resp *http.Response) (string, error) {
		t.Helper()
		data, err := io.ReadAll(resp.Body)
		if cerr := resp.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
		return string(data), err
	}

	for _, body := range []string{`{"status_code":200,"data":[1]}`, `{"status_code":404}`, `not an envelope`, ""} {
		resp, original := fakeResponse(body)
		_, _ = UnwrapHTTP(resp)
		if got, err := reread(t, resp); got != body || err != nil || !original.closed {
			t.Errorf("%q: %q, %v, closed = %v", body, got, err, original.closed)
		}
	}

	// A body cut short must not look complete to whoever reads it next.
	resp := &http.Response{Body: io.NopCloser(io.MultiReader(strings.NewReader(`{"status_code":200}`), errorReader{boom}))}
	if _, err := UnwrapHTTP(resp); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
	if got, err := reread(t, resp); got != `{"status_code":200}` || !errors.Is(err, boom) {
		t.Errorf("replay = %q, %v", got, err)
	}

	large := strings.Repeat("a", maxEnvelopeBytes+100)
	resp, _ = fakeResponse(large)
	resp.ContentLength = 1 << 62 // not trusted
	if _, err := UnwrapHTTP(resp); !errors.Is(err, ErrNotEnvelope) {
		t.Errorf("err = %v", err)
	}
	if got, err := reread(t, resp); len(got) != maxEnvelopeBytes+1 || !errors.Is(err, ErrNotEnvelope) {
		t.Errorf("replay = %d bytes, %v", len(got), err)
	}
}

// Skipping UnwrapJSON for "data" must not change the values of the response.
func TestClient_SameAsUnwrapJSON(t *testing.T) {
	const rest = `"status_code":200,"message":"m","total":3,"meta":{"api_version":"v1","locale":"en_US",` +
		`"request_id":"r","requested_time":"2026-01-02T03:04:05Z"},"pagination":{"page":1,"per_page":2}`
	for _, data := range []string{
		`{"b":1,"a":{"c":[1,2.50,null,"<x>"]},"id":9007199254740993}`, `[9007199254740993,"123",{}]`,
		"{ \"a\" : \"é \\u00e9 \\n\" , \"a\": 2 }", `[]`, `{}`, `[[["x"]]]`, `"123"`, `"text"`, `7`, `true`, `false`, `null`,
	} {
		body := `{` + rest + `,"data":` + data + `}`
		want, err := UnwrapJSON(body)
		if err != nil {
			t.Fatal(err)
		}
		resp, _ := fakeResponse(body)
		got, err := UnwrapHTTP(resp)
		if err != nil {
			t.Fatal(err)
		}
		if !sameJSON(t, got.JSON(), want.JSON()) || got.IsBodyPresent() != want.IsBodyPresent() {
			t.Errorf("%s:\n got %s\nwant %s", data, got.JSON(), want.JSON())
		}
	}
}

// sameJSON compares two documents, ignoring key order but not number text.
func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	decode := func(s string) (v any) {
		dec := json.NewDecoder(strings.NewReader(s))
		dec.UseNumber()
		if err := dec.Decode(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	return reflect.DeepEqual(decode(a), decode(b))
}

func TestClient_Signature(t *testing.T) {
	cfg := NewSignatureConfig("example-secret")
	type unsorted struct {
		Z int    `json:"z"`
		A string `json:"a"`
	}
	for _, data := range []any{unsorted{1, "<&>"}, []unsorted{{1, "x"}}, map[string]any{"b": 1, "a": 2}, "text", 7} {
		sent := New().OK().WithBody(data).ApplySignature(cfg).JSON()
		resp, _ := fakeResponse(sent)
		r, err := UnwrapHTTP(resp)
		if err != nil || !r.VerifySignature(cfg) {
			t.Errorf("%v: signature does not verify: %v", data, err)
		}
		resp, _ = fakeResponse(strings.Replace(sent, `"status_code":200`, `"status_code":201`, 1))
		if r, err := UnwrapHTTP(resp); err != nil || r.VerifySignature(cfg) {
			t.Errorf("%v: a changed response verifies: %v", data, err)
		}
	}
}

func BenchmarkDecode(b *testing.B) {
	for _, n := range []int{10, 1000, 20000} {
		items := make([]clientUser, n)
		for i := range items {
			items[i] = clientUser{ID: int64(i), Name: "user name", Tags: []string{"a", "b"}}
		}
		body := New().OK().WithBody(items).JSON()
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				resp := &http.Response{Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
				if _, _, err := Decode[[]clientUser](resp); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

type clientProblem struct {
	Field string `json:"field"`
}

func TestClient_DecodeOr(t *testing.T) {
	decode := func(body string) (clientUser, clientProblem, *R, error) {
		resp, _ := fakeResponse(body)
		return DecodeOr[clientUser, clientProblem](resp)
	}
	for _, status := range []int{200, 201, 299} {
		u, p, r, err := decode(`{"status_code":` + strconv.Itoa(status) + `,"data":{"name":"a","field":"f"}}`)
		if err != nil || r == nil || u.Name != "a" || p.Field != "" {
			t.Errorf("%d: %+v, %+v, %v", status, u, p, err)
		}
	}
	// Everything outside 2xx is a failure, also below 400.
	for _, status := range []int{102, 199, 300, 304, 400, 422, 500} {
		body := `{"status_code":` + strconv.Itoa(status) + `,"message":"bad","data":{"name":"a","field":"f"}}`
		u, p, r, err := decode(body)
		if err == nil || r == nil || u.Name != "" || p.Field != "f" {
			t.Errorf("%d: %+v, %+v, %v", status, u, p, err)
		}
		resp, _ := fakeResponse(body)
		if got, r, err := Decode[clientUser](resp); err == nil || r == nil || got.Name != "" {
			t.Errorf("Decode %d: %+v, %v", status, got, err)
		}
	}

	// No data, or data of another shape, does not hide the status.
	var typeErr *json.UnmarshalTypeError
	for _, data := range []string{``, `,"data":null`} {
		_, p, r, err := decode(`{"status_code":404,"message":"gone"` + data + `}`)
		if err == nil || r == nil || p != (clientProblem{}) || errors.As(err, &typeErr) {
			t.Errorf("%q: %+v, %v", data, p, err)
		}
	}
	for _, data := range []string{`"text"`, `[1]`, `{"field":7}`} {
		_, p, r, err := decode(`{"status_code":404,"message":"gone","data":` + data + `}`)
		if r == nil || p != (clientProblem{}) || !errors.As(err, &typeErr) || !strings.Contains(err.Error(), `404: "gone"`) {
			t.Errorf("%s: %+v, %v", data, p, err)
		}
		// Decode does not look at the data of a failure.
		resp, _ := fakeResponse(`{"status_code":404,"data":` + data + `}`)
		if _, _, err := Decode[clientUser](resp); errors.As(err, &typeErr) {
			t.Errorf("Decode %s: %v", data, err)
		}
	}
	if _, _, r, err := decode(`nope`); r == nil || r.IsSuccess() || !errors.Is(err, ErrNotEnvelope) {
		t.Errorf("not an envelope: %v, %v", r, err)
	}
}

func TestClient_FailureResponse(t *testing.T) {
	boom := errors.New("read tcp 10.0.0.7: reset")
	for _, c := range []struct {
		transport, want int
		body            io.Reader
		code            ReasonCode
	}{
		{0, 502, strings.NewReader("secret"), ReasonCodeDependencyInvalidResponse},
		{200, 502, strings.NewReader("<html>secret</html>"), ReasonCodeDependencyInvalidResponse},
		{204, 502, strings.NewReader(""), ReasonCodeDependencyInvalidResponse},
		{302, 502, strings.NewReader(""), ReasonCodeDependencyInvalidResponse},
		{404, 404, strings.NewReader("secret"), ReasonCodeDependencyInvalidResponse},
		{503, 503, strings.NewReader(`{"secret":1}`), ReasonCodeDependencyInvalidResponse},
		{200, 502, errorReader{boom}, ReasonCodeDependencyFailed},
		{504, 504, errorReader{boom}, ReasonCodeDependencyFailed},
	} {
		resp := &http.Response{StatusCode: c.transport, Body: io.NopCloser(c.body)}
		r, err := UnwrapHTTP(resp)
		if r == nil || r.StatusCode() != c.want || !r.IsError() || !errors.Is(r, ErrNotEnvelope) || !errors.Is(err, ErrNotEnvelope) {
			t.Fatalf("%d: %v, %v", c.transport, r, err)
		}
		if c.code == ReasonCodeDependencyFailed && (!errors.Is(err, boom) || !errors.Is(r, boom)) {
			t.Errorf("%d: the cause is lost: %v", c.transport, err)
		}
		sent := r.JSON()
		if fj.Get(sent, "reason.code").String() != string(c.code) || fj.Get(sent, "status_code").Int64() != int64(c.want) {
			t.Errorf("%d: %s", c.transport, sent)
		}
		for _, leak := range []string{"secret", "10.0.0.7", "invalid character"} {
			if strings.Contains(sent, leak) {
				t.Errorf("%d: %q is serialized: %s", c.transport, leak, sent)
			}
		}
		// The failure response is itself a valid envelope.
		again, _ := fakeResponse(sent)
		if r, err := UnwrapHTTP(again); err != nil || r.StatusCode() != c.want {
			t.Errorf("%d: roundtrip: %v, %v", c.transport, r, err)
		}
	}
}

func TestClient_HostileEnvelope(t *testing.T) {
	get := func(transport int, body string) (*R, error) {
		resp, _ := fakeResponse(body)
		resp.StatusCode = transport
		return UnwrapHTTP(resp)
	}

	// The HTTP status denies the success that the body claims.
	for _, transport := range []int{400, 500, 503} {
		r, err := get(transport, `{"status_code":200}`)
		if !errors.Is(err, ErrNotEnvelope) || r.StatusCode() != transport || r.IsSuccess() {
			t.Errorf("%d: %v, %v", transport, r, err)
		}
		// A failure in the body is taken as it is.
		if r, err := get(transport, `{"status_code":404}`); err != nil || r.StatusCode() != 404 {
			t.Errorf("%d: %v, %v", transport, r, err)
		}
	}

	big := strings.Repeat("a", maxMetadataBytes)
	for _, field := range []string{`"message":"` + big + `"`, `"debug":{"k":"` + big + `"}`, `"other":"` + big + `"`} {
		if _, err := get(200, `{"status_code":200,`+field+`}`); !errors.Is(err, ErrNotEnvelope) {
			t.Errorf("%.20s: %v", field, err)
		}
	}
	// "data" does not count.
	for _, field := range []string{`"data":"` + big + `"`, `"data":["` + big + `"]`} {
		if _, err := get(200, `{"status_code":200,`+field+`}`); err != nil {
			t.Errorf("%.20s: %v", field, err)
		}
	}

	resp, _ := fakeResponse(`{"status_code":500,"message":"x\nlevel=ERROR forged ` + strings.Repeat("é", 10000) + `"}`)
	_, _, err := Decode[any](resp)
	if err == nil || strings.Contains(err.Error(), "\n") || len([]rune(err.Error())) > maxMessageRunes+80 {
		t.Errorf("err = %.400v", err)
	}
}

func TestClient_FieldLimit(t *testing.T) {
	// body has n top-level fields, and commas that do not separate any.
	body := func(n int) string {
		fields := []string{`"status_code":200`, `"data":[1,2,{"a":3,"b":4}]`, `"message":"a,\\\",{,["`}
		for i := len(fields); i < n; i++ {
			fields = append(fields, `"k`+strconv.Itoa(i)+`":",,,"`)
		}
		return "{" + strings.Join(fields, ",") + "}"
	}
	for n, ok := range map[int]bool{3: true, maxEnvelopeFields: true, maxEnvelopeFields + 1: false, 100000: false} {
		resp, _ := fakeResponse(body(n))
		if _, err := UnwrapHTTP(resp); (err == nil) != ok || (!ok && !errors.Is(err, ErrNotEnvelope)) {
			t.Errorf("%d fields: %v", n, err)
		}
	}
}

func TestClient_GatewayStatus(t *testing.T) {
	check := func(response *http.Response, wantCode int, wantClass string) {
		t.Helper()
		if code, class := gatewayStatus(response); code != wantCode || class != wantClass {
			t.Errorf("%+v: %d %q, want %d %q", response, code, class, wantCode, wantClass)
		}
	}
	check(nil, 502, "Server Error")
	for _, status := range []int{0, 101, 200, 302, 399, 600, 999} {
		check(&http.Response{StatusCode: status}, 502, "Server Error")
	}
	for _, status := range []int{400, 404, 499} {
		check(&http.Response{StatusCode: status}, status, "Client Error")
	}
	for _, status := range []int{500, 503, 599} {
		check(&http.Response{StatusCode: status}, status, "Server Error")
	}
}
