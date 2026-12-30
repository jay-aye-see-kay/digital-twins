package eventlog

import (
	"errors"
	"fmt"
	"time"
)

// Why a write is refused. A module wraps these with %w, so that callers can tell the class
// of a refusal with errors.Is.
var (
	// ErrInvalid means the write is malformed: a missing or badly formed field.
	ErrInvalid = errors.New("invalid event")
	// ErrReference means it refers to something that isn't there (an unknown user,
	// repository or organisation, including the actor).
	ErrReference = errors.New("unknown reference")
	// ErrExists means it would create something that already exists.
	ErrExists = errors.New("already exists")
	// ErrNotAllowed means the actor may not cause this, or the service forbids it.
	ErrNotAllowed = errors.New("not allowed")
	// ErrUnknownType means no module has the write's type.
	ErrUnknownType = errors.New("unknown event type")
	// ErrTimestamp means a time that isn't whole-second UTC, or is before the clock's.
	ErrTimestamp = errors.New("invalid timestamp")
	// ErrDuplicateType means two payloads claim the same type.
	ErrDuplicateType = errors.New("duplicate event type")
)

// Type names a type of write, in snake_case.
type Type string

// Payload is the content of a write. Implementations are plain structs (used by value)
// that marshal to JSON, hold only causes, and never hold the number, the time or the actor.
type Payload interface {
	EventType() Type
}

// Unstepped is a Payload that doesn't step the clock: a harness instruction to the
// twin (a fault rule), not a write on the service, so scripting one leaves the world's
// timestamps where they would have been. It still takes a number, like every write.
type Unstepped interface {
	Payload
	Unstepped()
}

// SelfRecorded is a Payload that only the twin writes, as it does what that says (it calls
// a webhook): nobody can post one (engine.Shell.Append).
type SelfRecorded interface {
	Payload
	SelfRecorded()
}

// HarnessActor is the actor of what no person of the service caused: the
// harness's instructions to the twin (a fault rule), and the service's own doings.
// It is the same in every twin, and a twin lets nobody else have the name.
const HarnessActor = "twin"

// Event is a write that has its number and its time.
type Event struct {
	// Seq is the number, from 1, one more for every write. Database IDs derive from it
	// (internal/ids).
	Seq int64
	// At is when it happens: whole seconds, UTC. Times may repeat but never decrease as
	// Seq rises.
	At time.Time
	// Actor is the login of who caused it: a user, an App's bot
	// ("slug[bot]"), or the harness for causes that are the service's own.
	Actor string
	// Installation is, for what an App's bot caused with an installation
	// access token, the installation it acted through (the number of its
	// app_installed); 0 otherwise. The domains bound the bot's reach by it:
	// a token acts for its own installation's account only.
	Installation int64
	// Job is, for what a GitHub Actions job caused with its own token, the
	// job, by its check run's ID; 0 otherwise, for what a runner reports of it too. The
	// domains bound what it may do by the token's permissions.
	Job int64
	// Payload is what is done.
	Payload Payload
}

// Type is the payload's.
func (e Event) Type() Type { return e.Payload.EventType() }

// Draft is the write as it was given, with its time, to be done again elsewhere.
func (e Event) Draft() Draft {
	return Draft{Actor: e.Actor, Installation: e.Installation, Job: e.Job, At: e.At, Payload: e.Payload}
}

// Valid is why no state would take the write, for what of that needs none.
func (e Event) Valid() error {
	switch {
	case e.Payload == nil:
		return fmt.Errorf("%w: no payload", ErrInvalid)
	case e.Actor == "":
		return fmt.Errorf("%w: no actor", ErrInvalid)
	case e.Installation < 0:
		return fmt.Errorf("%w: installation %d", ErrInvalid, e.Installation)
	case e.Job < 0:
		return fmt.Errorf("%w: job %d", ErrInvalid, e.Job)
	}
	return nil
}

// Draft is a write before the engine has numbered and dated it.
type Draft struct {
	// Actor is required.
	Actor string
	// Installation and Job are Event's.
	Installation int64
	Job          int64
	// At is the zero time for now, or when it happens, to which a simulated clock is moved
	// first. It can't be before the clock's now.
	At time.Time
	// Payload is required, and its type must be a module's.
	Payload Payload
}

// By is a draft of what somebody does now.
func By(actor string, p Payload) Draft { return Draft{Actor: actor, Payload: p} }

// Holds says a time can be written down: its year in UTC has the four digits that JSON's
// times have.
func Holds(t time.Time) bool { return t.UTC().Year() >= 0 && t.UTC().Year() <= 9999 }
