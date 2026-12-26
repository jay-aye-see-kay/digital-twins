package rest

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"time"

	"github.com/go-faster/jx"
)

// ErrRepresentation means a body the twin built doesn't fit its schema in the
// description: a field the pages don't show, or a required one missing. It is a bug
// in the twin, answered with a 500 rather than a body that loses a field or fills
// one in.
var ErrRepresentation = errors.New("representation does not fit the description")

// object is a body as it is built: what isn't set is left out, and nil is a null
// that is sent. The order of the keys is the description's.
type object map[string]any

// coder is what ogen generates on every type.
type coder interface {
	Decode(d *jx.Decoder) error
	Encode(e *jx.Encoder)
}

// represent is o as the generated type of its schema, T, which is the check that it
// fits: decoding fails on a required field that is missing, and what is encoded
// again has to be what was built. An operation calls it once, for the whole of its
// body: what builds a part gives an object, to be put in another as it is.
func represent[T any, P interface {
	*T
	coder
}](o object) (*T, error) {
	built, err := json.Marshal(o)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRepresentation, err)
	}
	v := P(new(T))
	if err := v.Decode(jx.DecodeBytes(built)); err != nil {
		return nil, fmt.Errorf("%w: %T: %w", ErrRepresentation, v, err)
	}
	var e jx.Encoder
	v.Encode(&e)
	want, got := jsontext.Value(built), jsontext.Value(e.Bytes())
	if err := errors.Join(want.Canonicalize(), got.Canonicalize()); err != nil {
		return nil, fmt.Errorf("%w: %T: %w", ErrRepresentation, v, err)
	}
	if !bytes.Equal(want, got) {
		return nil, fmt.Errorf("%w: %T: built %s, and it has %s", ErrRepresentation, v, want, got)
	}
	return (*T)(v), nil
}

// representAll is represent for each body of a list.
func representAll[T any, P interface {
	*T
	coder
}](objects []object) ([]T, error) {
	out := make([]T, len(objects))
	for i, o := range objects {
		v, err := represent[T, P](o)
		if err != nil {
			return nil, err
		}
		out[i] = *v
	}
	return out, nil
}

// millis is a time with milliseconds, which most of the pages' examples have. The
// twin's clock is in whole seconds, so they are 000.
func millis(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// maybeMillis is millis, or nil for a time that hasn't come.
func maybeMillis(t *time.Time) any {
	if t == nil {
		return nil
	}
	return millis(*t)
}
