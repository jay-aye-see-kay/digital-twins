package rest

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/go-faster/jx"
)

// obj is a JSON object built in code: keys in the order they were set,
// values that encoding/json can write (strings, numbers, bools, nil for
// null, slices, other objs). A representation is built as an obj and then
// decoded into the generated type for its schema, which is the check that it
// fits: a key the type doesn't have, or a required one missing, fails.
//
// Presence matters on GitHub (a field absent for one viewer and null for
// another), so the builder only sets what the viewer gets, and nil is a null
// that is sent.
type obj struct {
	keys []string
	vals map[string]any
}

func newObj() *obj { return &obj{vals: map[string]any{}} }

// set adds or replaces a key and returns the object.
func (o *obj) set(key string, v any) *obj {
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
	return o
}

// setIf sets the key only if ok.
func (o *obj) setIf(ok bool, key string, v any) *obj {
	if ok {
		o.set(key, v)
	}
	return o
}

// without removes keys.
func (o *obj) without(keys ...string) {
	for _, k := range keys {
		if _, ok := o.vals[k]; !ok {
			continue
		}
		delete(o.vals, k)
		o.keys = slices.DeleteFunc(o.keys, func(s string) bool { return s == k })
	}
}

// MarshalJSON writes the keys in order.
//
// Nested objs, and lists of them, are written straight into one buffer
// (appendJSON). Through encoding/json each level's output was checked and
// compacted again by every level above it, which was a sixth of building a
// REST body (card 062). The bytes are the same: every value still goes
// through json.Marshal, which writes compact, escaped JSON. If any value fails
// to encode, marshalEach makes the error encoding/json always gave.
func (o *obj) MarshalJSON() ([]byte, error) {
	if b, ok := o.appendJSON(nil); ok {
		return b, nil
	}
	return o.marshalEach()
}

// appendJSON appends o's encoding to b, or reports false if a value doesn't
// encode.
func (o *obj) appendJSON(b []byte) ([]byte, bool) {
	b = append(b, '{')
	for i, k := range o.keys {
		if i > 0 {
			b = append(b, ',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, false
		}
		b = append(append(b, kb...), ':')
		var ok bool
		if b, ok = appendValue(b, o.vals[k]); !ok {
			return nil, false
		}
	}
	return append(b, '}'), true
}

// appendValue appends a value's encoding to b: an obj or a list of them as
// appendJSON writes it, anything else as json.Marshal does.
func appendValue(b []byte, v any) ([]byte, bool) {
	switch v := v.(type) {
	case *obj:
		if v != nil {
			return v.appendJSON(b)
		}
	case json.RawMessage: // JSON already, and json.Marshal would escape its HTML
		if v != nil {
			return append(b, v...), true
		}
	case []*obj:
		if v != nil {
			b = append(b, '[')
			for i, e := range v {
				if i > 0 {
					b = append(b, ',')
				}
				var ok bool
				if b, ok = appendValue(b, e); !ok {
					return nil, false
				}
			}
			return append(b, ']'), true
		}
	}
	vb, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	return append(b, vb...), true
}

// marshalEach is MarshalJSON through json.Marshal for each key and value.
func (o *obj) marshalEach() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := json.Marshal(k)
		if err != nil {
			return nil, fmt.Errorf("encode key: %w", err)
		}
		b.Write(kb)
		b.WriteByte(':')
		vb, err := json.Marshal(o.vals[k])
		if err != nil {
			return nil, fmt.Errorf("encode %q: %w", k, err)
		}
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// coder is what ogen generates on every type.
type coder interface {
	Decode(*jx.Decoder) error
	Encode(*jx.Encoder)
}

// decodeInto decodes o into v, a pointer to a generated type, and fails
// (ErrRepresentation) if encoding v gives back anything different: a key the
// generated type dropped, a number or string it changed. So the body ogen
// sends is exactly the one built.
func decodeInto(o any, v coder) error {
	data, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	if err := v.Decode(jx.DecodeBytes(data)); err != nil {
		return fmt.Errorf("%w: %T: %w", ErrRepresentation, v, err)
	}
	e := jx.GetEncoder()
	defer jx.PutEncoder(e)
	v.Encode(e)
	if diff := diffJSON(data, e.Bytes()); diff != "" {
		return fmt.Errorf("%w: %T: %s", ErrRepresentation, v, diff)
	}
	return nil
}

// decodeAll is decodeInto for each of a list.
func decodeAll[T any, P interface {
	*T
	coder
}](objs []*obj) ([]T, error) {
	out := make([]T, len(objs))
	for i, o := range objs {
		if err := decodeInto(o, P(&out[i])); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// diffJSON describes how two JSON documents differ, or "" if they don't:
// if json.Unmarshal reads them to values that aren't reflect.DeepEqual.
func diffJSON(want, got []byte) string {
	if sameJSON(want, got) {
		return ""
	}
	var w, g any
	if err := json.Unmarshal(want, &w); err != nil {
		return err.Error()
	}
	if err := json.Unmarshal(got, &g); err != nil {
		return err.Error()
	}
	if reflect.DeepEqual(w, g) {
		return ""
	}
	return strings.Join(diffPaths("", w, g), "; ")
}

// sameJSON reports that two documents are the same by their canonical forms
// (RFC 8785: members sorted, strings and numbers written one way), which is
// about twice as fast as reading both into Go values and an eighth of the
// allocations (card 062). It answers true only when json.Unmarshal would read
// both to values that are reflect.DeepEqual, and false whenever it isn't sure,
// leaving diffJSON to decide as it always has:
//
//   - The canonical form fails on what Unmarshal reads differently: invalid
//     UTF-8 (which Unmarshal replaces) and a duplicate member (the last wins).
//   - Numbers are canonical as float64, which is what Unmarshal reads them
//     as, so two are equal in one exactly when they are in the other, except
//     past float64's range: canonicalisation clamps those to the largest
//     float64, where Unmarshal fails, so a document holding the largest
//     float64 isn't decided here.
func sameJSON(a, b []byte) bool {
	ca, cb := jsontext.Value(bytes.Clone(a)), jsontext.Value(bytes.Clone(b))
	if ca.Canonicalize() != nil || cb.Canonicalize() != nil {
		return false
	}
	return bytes.Equal(ca, cb) && !bytes.Contains(ca, []byte(maxFloat))
}

// maxFloat is how the canonical form writes the largest float64, and any
// number past it.
const maxFloat = "1.7976931348623157e+308"

func diffPaths(path string, want, got any) []string {
	wm, wok := want.(map[string]any)
	gm, gok := got.(map[string]any)
	if wok && gok {
		keys := make([]string, 0, len(wm)+len(gm))
		for k := range wm {
			keys = append(keys, k)
		}
		for k := range gm {
			if _, ok := wm[k]; !ok {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		var out []string
		for _, k := range keys {
			wv, inWant := wm[k]
			gv, inGot := gm[k]
			switch {
			case !inGot:
				out = append(out, path+k+" was dropped (not in the schema)")
			case !inWant:
				out = append(out, path+k+" appeared")
			default:
				out = append(out, diffPaths(path+k+".", wv, gv)...)
			}
		}
		return out
	}
	ws, wok := want.([]any)
	gs, gok := got.([]any)
	if wok && gok && len(ws) == len(gs) {
		var out []string
		for i := range ws {
			out = append(out, diffPaths(fmt.Sprintf("%s%d.", path, i), ws[i], gs[i])...)
		}
		return out
	}
	if reflect.DeepEqual(want, got) {
		return nil
	}
	return []string{fmt.Sprintf("%s changed from %v to %v", strings.TrimSuffix(path, "."), want, got)}
}
