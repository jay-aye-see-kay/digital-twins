package pipedomain

import (
	"encoding/json"
	"fmt"
)

// Nullable is a value that can be left out, null, or given: three things to an update,
// which are to change nothing, to clear it, and to set it. It needs `omitzero`.
type Nullable[T any] struct {
	Given bool
	// Value is nil for null.
	Value *T
}

// IsZero is whether it was left out.
func (n Nullable[T]) IsZero() bool { return !n.Given }

// MarshalJSON implements json.Marshaler.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	data, err := json.Marshal(n.Value)
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}
	return data, nil
}

// UnmarshalJSON implements json.Unmarshaler. It is called for null too.
func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	n.Given = true
	if err := json.Unmarshal(data, &n.Value); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	return nil
}
