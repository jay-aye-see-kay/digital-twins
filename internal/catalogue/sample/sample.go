// Package sample is events that no twin has, for the catalogue's tests: it reads the
// source of a payload, and of no file of tests.
package sample

import (
	"encoding/json"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Happened is something happening (card 336), or not. This isn't in the catalogue.
type Happened struct {
	Name   string            `json:"name"`
	Colour Colour            `json:"colour"`
	At     time.Time         `json:"at"`
	Log    blob.Content      `json:"log"`
	N      *int              `json:"n"`
	Parts  []Part            `json:"parts,omitempty"`
	Labels map[string]string `json:"labels,omitempty"`
	Raw    json.RawMessage   `json:"raw,omitempty"`
	Yes    bool              `json:"yes,omitempty"`
	Clear  Nullable[string]  `json:"clear,omitzero"`
	Hidden string            `json:"-"`
}

// EventType implements eventlog.Payload.
func (Happened) EventType() eventlog.Type { return "happened" }

// Unscheduled implements eventlog.Unscheduled.
func (Happened) Unscheduled() {}

// Colour is one of two.
type Colour string

// The colours.
const (
	Red  Colour = "red"
	Blue Colour = "blue"
)

// Part is a part, with another in it.
type Part struct {
	Within Within `json:"within"`
}

// Within is the innermost.
type Within struct{}

// Nullable is as Buildkite's.
type Nullable[T any] struct{ Value *T }

// MarshalJSON implements json.Marshaler.
func (n Nullable[T]) MarshalJSON() ([]byte, error) { return json.Marshal(n.Value) } //nolint:wrapcheck // the log says whose

type Undescribed struct{} //nolint:revive // it lacks a comment, which is what is tested

// EventType implements eventlog.Payload.
func (Undescribed) EventType() eventlog.Type { return "undescribed" }

// Nameless has a member with no name in JSON.
type Nameless struct{ A string }

// EventType implements eventlog.Payload.
func (Nameless) EventType() eventlog.Type { return "nameless" }

// Unwritable has a member that JSON can't hold.
type Unwritable struct {
	C complex128 `json:"c"`
}

// EventType implements eventlog.Payload.
func (Unwritable) EventType() eventlog.Type { return "unwritable" }

// Odd has a member that writes its own JSON.
type Odd struct {
	Own Own `json:"own"`
}

// EventType implements eventlog.Payload.
func (Odd) EventType() eventlog.Type { return "odd" }

// Own is always 1.
type Own struct{}

// MarshalJSON implements json.Marshaler.
func (Own) MarshalJSON() ([]byte, error) { return []byte("1"), nil }
