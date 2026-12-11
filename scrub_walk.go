package replify

import (
	"bytes"
	"encoding"
	"encoding/json"
	"maps"
	"reflect"
	"sort"
	"time"
	"unicode/utf8"
)

// Traversal. The walk produces a scrubbed copy of a value and never modifies the original. It is a
// hybrid: maps, slices, arrays and pointers are walked by reflection with copy-on-write (only the
// nodes that change are cloned, so untouched data keeps its type and its exact JSON bytes), while
// structs and types with a custom marshaler go through a JSON round trip, because reflection cannot
// see what their MarshalJSON emits. The walk looks at what encoding/json would emit, so a field
// json would not output (json:"-", unexported, an error without exported fields) is not a leak.
//
// Every failure fails closed: the affected value is replaced by the placeholder, never by the
// original.

var (
	jsonMarshalerType = reflect.TypeFor[json.Marshaler]()
	textMarshalerType = reflect.TypeFor[encoding.TextMarshaler]()
)

// scrubWalk is the state of one scrub call. It is not shared between goroutines.
type scrubWalk struct {
	s      *Scrubber
	nodes  int
	active map[uintptr]struct{} // maps and pointers on the current path, to stop cycles
}

// scrubValue returns v with the configured redactions applied. It never returns the original v
// when the walk fails, and it never panics: a panic anywhere replaces the whole value with the
// placeholder. A nil Scrubber returns v unchanged.
func (s *Scrubber) scrubValue(v any) (out any) {
	if s == nil {
		return v
	}
	defer func() {
		if recover() != nil {
			out = s.placeholder
		}
	}()
	w := scrubWalk{s: s}
	out, _ = w.value(v, 0)
	return out
}

// scrubText applies the patterns to one string, failing closed.
func (s *Scrubber) scrubText(v string) (out string) {
	if s == nil || len(s.patterns) == 0 {
		return v
	}
	defer func() {
		if recover() != nil {
			out = s.placeholder
		}
	}()
	return s.scrubString(v)
}

// value scrubs v. The bool reports whether the result differs from v; when it is false the result
// is v itself.
func (w *scrubWalk) value(v any, depth int) (any, bool) {
	if v == nil {
		return nil, false
	}
	s := w.s
	w.nodes++
	if w.nodes > s.maxNodes || depth > s.maxDepth {
		return s.placeholder, true
	}
	switch t := v.(type) {
	case string:
		n := s.scrubString(t)
		return n, n != t
	case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64, json.Number, time.Time:
		return v, false
	case map[string]any:
		return w.mapAny(t, depth)
	case []any:
		return w.sliceAny(t, depth)
	case []string:
		return w.sliceString(t)
	case map[string]string:
		return w.mapString(t)
	case []byte:
		return w.bytes(t)
	}
	return w.reflected(reflect.ValueOf(v), v, depth)
}

// enter marks p as being walked; it reports false when p is already on the current path (a cycle).
func (w *scrubWalk) enter(p uintptr) bool {
	if p == 0 {
		return true
	}
	if _, ok := w.active[p]; ok {
		return false
	}
	if w.active == nil {
		w.active = make(map[uintptr]struct{}, 4)
	}
	w.active[p] = struct{}{}
	return true
}

// leave unmarks p as being walked. It must be called only when enter returned true.
func (w *scrubWalk) leave(p uintptr) {
	if p != 0 {
		delete(w.active, p)
	}
}

// ordered reports whether the entries of a container of n elements must be visited in sorted key
// order. That is only needed when the node limit could be reached inside it, so that which
// siblings are replaced does not depend on Go's random map order.
func (w *scrubWalk) ordered(n int) bool {
	return w.nodes+n > w.s.maxNodes
}

// mapAny scrubs a map[string]any. It returns a new map only if something changed, otherwise it returns the original map.
// The bool reports whether the result differs from m.
func (w *scrubWalk) mapAny(m map[string]any, depth int) (any, bool) {
	if len(m) == 0 {
		return m, false
	}
	p := reflect.ValueOf(m).Pointer()
	if !w.enter(p) {
		return w.s.placeholder, true
	}
	defer w.leave(p)

	var out map[string]any
	visit := func(k string, val any) {
		var nv any
		var ch bool
		if w.s.sensitiveKey(k) {
			nv, ch = w.s.placeholder, true
		} else {
			nv, ch = w.value(val, depth+1)
		}
		if ch {
			if out == nil {
				out = make(map[string]any, len(m))
				maps.Copy(out, m)
			}
			out[k] = nv
		}
	}
	if w.ordered(len(m)) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			visit(k, m[k])
		}
	} else {
		for k, val := range m {
			visit(k, val)
		}
	}
	if out == nil {
		return m, false
	}
	return out, true
}

// mapString scrubs a map[string]string. It returns a new map only if something changed, otherwise it returns the original map.
// The bool reports whether the result differs from m.
func (w *scrubWalk) mapString(m map[string]string) (any, bool) {
	var out map[string]string
	for k, val := range m {
		nv := val
		if w.s.sensitiveKey(k) {
			nv = w.s.placeholder
		} else {
			nv = w.s.scrubString(val)
		}
		if nv != val {
			if out == nil {
				out = make(map[string]string, len(m))
				maps.Copy(out, m)
			}
			out[k] = nv
		}
	}
	if out == nil {
		return m, false
	}
	return out, true
}

// sliceAny scrubs a []any. It returns a new slice only if something changed, otherwise it returns the original slice.
// The bool reports whether the result differs from sl.
func (w *scrubWalk) sliceAny(sl []any, depth int) (any, bool) {
	var out []any
	for i, el := range sl {
		nv, ch := w.value(el, depth+1)
		if ch {
			if out == nil {
				out = make([]any, len(sl))
				copy(out, sl)
			}
			out[i] = nv
		}
	}
	if out == nil {
		return sl, false
	}
	return out, true
}

// sliceString scrubs a []string. It returns a new slice only if something changed, otherwise it returns the original slice.
// The bool reports whether the result differs from sl.
func (w *scrubWalk) sliceString(sl []string) (any, bool) {
	if len(w.s.patterns) == 0 {
		return sl, false
	}
	var out []string
	for i, el := range sl {
		nv := w.s.scrubString(el)
		if nv != el {
			if out == nil {
				out = make([]string, len(sl))
				copy(out, sl)
			}
			out[i] = nv
		}
	}
	if out == nil {
		return sl, false
	}
	return out, true
}

// bytes scrubs a []byte that holds text. JSON encodes bytes as base64, which no pattern can match,
// so binary data (not valid UTF-8) is left as it is; that is a documented limit.
func (w *scrubWalk) bytes(b []byte) (any, bool) {
	if len(w.s.patterns) == 0 || !utf8.Valid(b) {
		return b, false
	}
	str := string(b)
	n := w.s.scrubString(str)
	if n == str {
		return b, false
	}
	return n, true
}

// reflected handles everything that is not one of the common types.
func (w *scrubWalk) reflected(rv reflect.Value, v any, depth int) (any, bool) {
	if isMarshaler(rv.Type()) {
		return w.roundTrip(v, depth)
	}
	s := w.s
	switch rv.Kind() {
	case reflect.Pointer:
		if rv.IsNil() {
			return v, false
		}
		p := rv.Pointer()
		if !w.enter(p) {
			return s.placeholder, true
		}
		defer w.leave(p)
		inner, ch := w.value(rv.Elem().Interface(), depth+1)
		if !ch {
			return v, false
		}
		return inner, true
	case reflect.Interface:
		if rv.IsNil() {
			return v, false
		}
		inner, ch := w.value(rv.Elem().Interface(), depth+1)
		if !ch {
			return v, false
		}
		return inner, true
	case reflect.Struct:
		return w.roundTrip(v, depth)
	case reflect.Map:
		return w.reflectMap(rv, v, depth)
	case reflect.Slice, reflect.Array:
		return w.reflectSeq(rv, v, depth)
	case reflect.String:
		str := rv.String()
		n := s.scrubString(str)
		return n, n != str
	case reflect.Chan, reflect.Func, reflect.Complex64, reflect.Complex128, reflect.UnsafePointer:
		return s.placeholder, true // json cannot encode these; never fall back to the original
	}
	return v, false // bool, ints, uints, floats
}

// reflectMap scrubs a reflect.Value of kind Map. It returns a new map only if something changed, otherwise it returns the original map.
// The bool reports whether the result differs from v.
func (w *scrubWalk) reflectMap(rv reflect.Value, v any, depth int) (any, bool) {
	if rv.IsNil() || rv.Len() == 0 {
		return v, false
	}
	p := rv.Pointer()
	if !w.enter(p) {
		return w.s.placeholder, true
	}
	defer w.leave(p)

	type entry struct {
		key string
		val any
	}
	entries := make([]entry, 0, rv.Len())
	for it := rv.MapRange(); it.Next(); {
		entries = append(entries, entry{scrubKeyString(it.Key()), it.Value().Interface()})
	}
	if w.ordered(len(entries)) {
		sort.Slice(entries, func(i, j int) bool { return entries[i].key < entries[j].key })
	}
	changed := false
	for i := range entries {
		e := &entries[i]
		if w.s.sensitiveKey(e.key) {
			e.val, changed = w.s.placeholder, true
			continue
		}
		nv, ch := w.value(e.val, depth+1)
		if ch {
			e.val, changed = nv, true
		}
	}
	if !changed {
		return v, false
	}
	out := make(map[string]any, len(entries))
	for _, e := range entries {
		out[e.key] = e.val
	}
	return out, true
}

// reflectSeq scrubs a [reflect.Value] of kind Slice or Array. It returns a new slice only if something changed, otherwise it returns the original slice.
// The bool reports whether the result differs from v.
func (w *scrubWalk) reflectSeq(rv reflect.Value, v any, depth int) (any, bool) {
	if rv.Kind() == reflect.Slice {
		if rv.IsNil() {
			return v, false
		}
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			return w.bytes(rv.Bytes())
		}
	}
	n := rv.Len()
	var out []any
	for i := range n {
		el := rv.Index(i).Interface()
		nv, ch := w.value(el, depth+1)
		if ch {
			if out == nil {
				out = make([]any, n)
				for j := 0; j < i; j++ {
					out[j] = rv.Index(j).Interface()
				}
			}
			out[i] = nv
		} else if out != nil {
			out[i] = el
		}
	}
	if out == nil {
		return v, false
	}
	return out, true
}

// roundTrip scrubs a value by what it encodes to: marshal, decode into generic values with
// UseNumber (numbers keep their text), scrub those, and return them only if something changed. An
// untouched value is returned as it was, so its JSON is byte-identical. A marshal or decode
// failure, including a panicking MarshalJSON and a cyclic struct, yields the placeholder.
func (w *scrubWalk) roundTrip(v any, depth int) (any, bool) {
	b, err := marshalRecovered(v)
	if err != nil {
		return w.s.placeholder, true
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var generic any
	if err := dec.Decode(&generic); err != nil {
		return w.s.placeholder, true
	}
	out, ch := w.value(generic, depth+1)
	if !ch {
		return v, false
	}
	return out, true
}
