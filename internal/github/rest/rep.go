package rest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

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

// MarshalJSON writes the keys in order, as encoding/json writes each key and value. Nested objs,
// and lists of them, go straight into one buffer: encoding/json would check and compact each
// level's output again at every level above it.
func (o *obj) MarshalJSON() ([]byte, error) { return o.appendJSON(nil) }

// appendJSON appends o's encoding to b.
func (o *obj) appendJSON(b []byte) (_ []byte, err error) {
	b = append(b, '{')
	for i, k := range o.keys {
		if i > 0 {
			b = append(b, ',')
		}
		if b, err = appendValue(b, k); err != nil {
			return nil, err
		}
		if b, err = appendValue(append(b, ':'), o.vals[k]); err != nil {
			return nil, fmt.Errorf("encode %q: %w", k, err)
		}
	}
	return append(b, '}'), nil
}

// appendValue appends a value's encoding to b, which json.Marshal is only asked for where it
// isn't plain what that is: asking for every scalar would be a quarter of a body's time.
func appendValue(b []byte, v any) (_ []byte, err error) {
	switch v := v.(type) {
	case nil:
		return append(b, "null"...), nil
	case bool:
		return strconv.AppendBool(b, v), nil
	case int:
		return strconv.AppendInt(b, int64(v), 10), nil
	case int64:
		return strconv.AppendInt(b, v, 10), nil
	case string:
		if plain(v) {
			return append(append(append(b, '"'), v...), '"'), nil
		}
	case *obj:
		if v != nil {
			return v.appendJSON(b)
		}
	case json.RawMessage: // JSON already, and json.Marshal would escape its HTML
		if v != nil {
			return append(b, v...), nil
		}
	case []*obj:
		if v != nil {
			b = append(b, '[')
			for i, e := range v {
				if i > 0 {
					b = append(b, ',')
				}
				if b, err = appendValue(b, e); err != nil {
					return nil, err
				}
			}
			return append(b, ']'), nil
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	return append(b, raw...), nil
}

// plain says that a string's JSON is itself between quotes: ASCII with nothing that json.Marshal
// escapes.
func plain(s string) bool {
	for i := range len(s) {
		if c := s[i]; c < ' ' || c > '~' || c == '"' || c == '\\' || c == '<' || c == '>' || c == '&' {
			return false
		}
	}
	return true
}

// coder is what ogen generates on every type.
type coder interface {
	Decode(d *jx.Decoder) error
}

// decodeInto decodes o into v, a pointer to a generated type, and fails (ErrRepresentation) if it
// doesn't fit: a required key is missing, or there is one that the type doesn't have. The type
// changes no value either (gen's bodiesAndAnswers), so the body ogen sends is the one built.
func decodeInto(o *obj, v coder) error {
	data, err := o.MarshalJSON()
	if err != nil {
		return err
	}
	if err := v.Decode(jx.DecodeBytes(data)); err != nil {
		return fmt.Errorf("%w: %T: %w", ErrRepresentation, v, err)
	}
	return nil
}

// bodyOf is o as a generated type (decodeInto).
func bodyOf[T any, P interface {
	*T
	coder
}](o *obj) (P, error) {
	out := P(new(T))
	if err := decodeInto(o, out); err != nil {
		return nil, err
	}
	return out, nil
}

// represented is bodyOf an object that may not have been made, for why it wasn't.
func represented[T any, P interface {
	*T
	coder
}](o *obj, err error) (P, error) {
	if err != nil {
		return nil, err
	}
	return bodyOf[T, P](o)
}

// decodeEach is bodyOf each of a list, as object makes them.
func decodeEach[T any, P interface {
	*T
	coder
}, E any](list []E, object func(E) *obj) ([]T, error) {
	objs := make([]*obj, len(list))
	for i, e := range list {
		objs[i] = object(e)
	}
	return decodeAll[T, P](objs)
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
