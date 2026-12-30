package workflowplan

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// A Value as JSON, for whoever keeps the contexts of a run: a text, a number, a list and so on
// are JSON's own, and a map is {"of": [name, value, …], "rest": …}, in its order. What isn't known
// is {}.

// ErrKept is a kept value that nobody wrote.
var ErrKept = errors.New("not a value of an expression")

type keptMap struct {
	Of   []json.RawMessage `json:"of"`
	Rest *Value            `json:"rest,omitempty"`
}

// MarshalJSON implements json.Marshaler.
func (v Value) MarshalJSON() ([]byte, error) {
	switch v.kind {
	case workflowfile.KindNull:
		return []byte("null"), nil
	case workflowfile.KindBool:
		return json.Marshal(v.truth) //nolint:wrapcheck // it never fails
	case workflowfile.KindNumber:
		return json.Marshal(v.number) //nolint:wrapcheck // no context has one that JSON hasn't
	case workflowfile.KindText:
		return json.Marshal(v.text) //nolint:wrapcheck // as above
	case workflowfile.KindList:
		return json.Marshal(append([]Value{}, v.list.items...)) //nolint:wrapcheck // as above
	case workflowfile.KindMap:
		is := keptMap{Of: []json.RawMessage{}, Rest: v.object.rest}
		for _, f := range v.object.fields {
			for _, part := range []any{f.Name, f.Value} {
				text, err := json.Marshal(part)
				if err != nil {
					return nil, err //nolint:wrapcheck // as above
				}
				is.Of = append(is.Of, text)
			}
		}
		return json.Marshal(is) //nolint:wrapcheck // as above
	}
	return []byte("{}"), nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (v *Value) UnmarshalJSON(text []byte) error {
	switch text = bytes.TrimSpace(text); text[0] {
	case '[':
		var items []Value
		if err := json.Unmarshal(text, &items); err != nil {
			return fmt.Errorf("%w: %w", ErrKept, err)
		}
		*v = List(items...)
		return nil
	case '{':
		return v.readMap(text)
	}
	is, ok := FromJSON(string(text))
	if !ok {
		return fmt.Errorf("%w: %s", ErrKept, text)
	}
	*v = is
	return nil
}

func (v *Value) readMap(text []byte) error {
	if *v = (Value{}); string(text) == "{}" {
		return nil
	}
	var is keptMap
	if err := json.Unmarshal(text, &is); err != nil {
		return fmt.Errorf("%w: %w", ErrKept, err)
	}
	fields := make([]Field, len(is.Of)/2) //nolint:mnd // a name and a value
	for i := range fields {
		if err := errors.Join(json.Unmarshal(is.Of[2*i], &fields[i].Name), json.Unmarshal(is.Of[2*i+1], &fields[i].Value)); err != nil {
			return fmt.Errorf("%w: %w", ErrKept, err)
		}
	}
	if *v = Map(fields...); is.Rest != nil {
		*v = MapOr(*is.Rest, fields...)
	}
	return nil
}
