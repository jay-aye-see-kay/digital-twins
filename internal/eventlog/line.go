package eventlog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"
)

// ErrDecode is wrapped by every error from reading a line.
var ErrDecode = errors.New("cannot decode event")

// wire is a write as a line of JSON:
//
//	{"seq":1,"at":"2026-01-01T00:00:00Z","actor":"alice","type":"user_created","payload":{...}}
type wire struct {
	Seq          int64           `json:"seq"`
	At           string          `json:"at"`
	Actor        string          `json:"actor"`
	Installation int64           `json:"installation,omitempty"`
	Job          int64           `json:"job,omitempty"`
	Type         Type            `json:"type"`
	Payload      json.RawMessage `json:"payload"`
}

const timeFormat = "2006-01-02T15:04:05Z"

// Types are the contents that a write can have, by their type.
type Types map[Type]reflect.Type

// Add adds payloads, and refuses a type that is there.
func (t Types) Add(payloads ...Payload) error {
	for _, p := range payloads {
		if _, dup := t[p.EventType()]; dup {
			return fmt.Errorf("%w: %s", ErrDuplicateType, p.EventType())
		}
		t[p.EventType()] = reflect.TypeOf(p)
	}
	return nil
}

// Decode reads a line. An unknown field, trailing data, an unknown type and a payload of
// the wrong shape all fail, so that a misspelt field fails and doesn't become a default. A
// line may leave out its time and its number, which are then zero.
func (t Types) Decode(line []byte) (Event, error) {
	var w wire
	if err := strictUnmarshal(line, &w); err != nil {
		return Event{}, fmt.Errorf("%w: %w", ErrDecode, err)
	}
	if _, ok := t[w.Type]; !ok {
		return Event{}, fmt.Errorf("%w: %q", ErrUnknownType, w.Type)
	}
	if len(w.Payload) == 0 || string(w.Payload) == "null" {
		return Event{}, fmt.Errorf("%w: no payload", ErrDecode)
	}
	var at time.Time
	if w.At != "" {
		var err error
		if at, err = time.Parse(timeFormat, w.At); err != nil {
			return Event{}, fmt.Errorf("%w: %w: %q", ErrTimestamp, err, w.At)
		}
	}
	payload, err := t.Payload(w.Type, w.Payload)
	if err != nil {
		return Event{}, err
	}
	return Event{Seq: w.Seq, At: at, Actor: w.Actor, Installation: w.Installation, Job: w.Job, Payload: payload}, nil
}

// Payload reads a write's content from its JSON, as strictly as Decode.
func (t Types) Payload(typ Type, raw []byte) (Payload, error) {
	of, ok := t[typ]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownType, typ)
	}
	ptr := reflect.New(of)
	if err := strictUnmarshal(raw, ptr.Interface()); err != nil {
		return nil, fmt.Errorf("%w: payload of %s: %w", ErrDecode, typ, err)
	}
	payload, _ := reflect.TypeAssert[Payload](ptr.Elem()) // as what was added is
	return payload, nil
}

// MarshalJSON writes the write as its line. There is no UnmarshalJSON: decoding needs the
// payloads there are (Types).
func (e Event) MarshalJSON() ([]byte, error) {
	payload, err := json.Marshal(e.Payload)
	if err != nil {
		return nil, fmt.Errorf("encode payload of event %d: %w", e.Seq, err)
	}
	return json.Marshal(wire{e.Seq, e.At.UTC().Format(timeFormat), e.Actor, e.Installation, e.Job, e.Type(), payload}) //nolint:wrapcheck // it says what it is
}

// strictUnmarshal rejects unknown fields and trailing data.
func strictUnmarshal(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	if dec.More() {
		return fmt.Errorf("%w: trailing data", ErrDecode)
	}
	return nil
}
