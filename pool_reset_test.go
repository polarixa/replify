package replify

import (
	"errors"
	"net/http"
	"reflect"
	"testing"
	"time"
	"unsafe"
)

var (
	errorType = reflect.TypeOf((*error)(nil)).Elem()
	timeType  = reflect.TypeOf(time.Time{})
)

// fillNonZero sets v and everything below it to non-zero values, so that a reset that forgets a
// field is caught. v must be addressable; unexported fields are reached through unsafe, which is
// acceptable in a test.
func fillNonZero(v reflect.Value, depth int) {
	if depth > 6 {
		return
	}
	switch v.Kind() {
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(7)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v.SetUint(7)
	case reflect.Float32, reflect.Float64:
		v.SetFloat(1.5)
	case reflect.String:
		v.SetString("sentinel")
	case reflect.Interface:
		switch {
		case v.Type() == errorType:
			v.Set(reflect.ValueOf(errors.New("sentinel")))
		case v.NumMethod() == 0:
			v.Set(reflect.ValueOf("sentinel"))
		}
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		k, e := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fillNonZero(k, depth+1)
		fillNonZero(e, depth+1)
		m.SetMapIndex(k, e)
		v.Set(m)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillNonZero(s.Index(0), depth+1)
		v.Set(s)
	case reflect.Ptr:
		switch v.Type().Elem() {
		case reflect.TypeOf(http.Request{}):
			v.Set(reflect.ValueOf(&http.Request{Method: http.MethodPost}))
		default:
			p := reflect.New(v.Type().Elem())
			fillNonZero(p.Elem(), depth+1)
			v.Set(p)
		}
	case reflect.Struct:
		if v.Type() == timeType {
			v.Set(reflect.ValueOf(time.Now()))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			fillNonZero(settable(v.Field(i)), depth+1)
		}
	}
}

// settable returns a settable view of f, even for an unexported field.
func settable(f reflect.Value) reflect.Value {
	return reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem()
}

// TestWrapperResetCoversEveryField fills every field of a wrapper (and of the objects it points
// to) with a non-zero value and checks that reset leaves nothing behind. It fails when somebody
// adds a field to wrapper and forgets to reset it, because the new field is filled here too.
func TestWrapperResetCoversEveryField(t *testing.T) {
	w := &wrapper{pool: &poolInfo{}}
	rv := reflect.ValueOf(w).Elem()
	for i := 0; i < rv.NumField(); i++ {
		if rv.Type().Field(i).Name == "pool" {
			continue // the pool keeps its poolInfo by design
		}
		fillNonZero(settable(rv.Field(i)), 0)
	}
	w.pool.meta = *Meta().WithLocale("x")

	// Every field except pool must be non-zero before the reset, or this test proves nothing.
	for i := 0; i < rv.NumField(); i++ {
		name := rv.Type().Field(i).Name
		if name != "pool" && rv.Field(i).IsZero() {
			t.Fatalf("field %q was not filled by the test; extend fillNonZero for its type", name)
		}
	}

	p := w.pool
	w.reset()

	if w.pool != p {
		t.Fatal("reset must keep the poolInfo")
	}
	for i := 0; i < rv.NumField(); i++ {
		name := rv.Type().Field(i).Name
		if name == "pool" {
			continue
		}
		if !rv.Field(i).IsZero() {
			t.Errorf("field %q survived reset: %v", name, rv.Field(i))
		}
	}
	if !reflect.ValueOf(&p.meta).Elem().IsZero() {
		t.Error("the reusable meta storage was not zeroed")
	}
}

// TestWrapperFieldCount is a tripwire: it fails when a field is added to or removed from wrapper,
// so that the author looks at reset, Clone and the pool docs on purpose.
func TestWrapperFieldCount(t *testing.T) {
	const want = 29 // 26 + scrubber and noScrub + gzipMode (reset clears all, Clone copies them)
	if got := reflect.TypeOf(wrapper{}).NumField(); got != want {
		t.Fatalf("wrapper has %d fields, the pool code was written for %d: review (*wrapper).reset, "+
			"update this constant and the wrapper field inventory in the docs", got, want)
	}
}
