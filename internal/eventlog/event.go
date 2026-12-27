package eventlog

import (
	"errors"
	"time"
)

// Sentinel errors. Domains wrap these with %w so callers can tell the class of
// failure with errors.Is.
var (
	// ErrInvalid means the event is malformed: a missing or badly formed field.
	ErrInvalid = errors.New("invalid event")
	// ErrReference means the event refers to something the log doesn't contain
	// yet (an unknown user, repository or organisation, including the actor).
	ErrReference = errors.New("unknown reference")
	// ErrExists means the event would create something that already exists.
	ErrExists = errors.New("already exists")
	// ErrNotAllowed means the actor may not cause this, or GitHub forbids it.
	ErrNotAllowed = errors.New("not allowed")
	// ErrUnknownType means the event's type is registered by no domain.
	ErrUnknownType = errors.New("unknown event type")
	// ErrSequence means a loaded event's sequence number is not the next one.
	ErrSequence = errors.New("sequence out of order")
	// ErrTimestamp means a timestamp is not whole-second UTC, or would go
	// backwards as the sequence rises.
	ErrTimestamp = errors.New("invalid timestamp")
	// ErrNoClock means an event needed stamping and the log has no clock.
	ErrNoClock = errors.New("no clock")
	// ErrObserver means an observer failed on an otherwise valid event. It is
	// fatal: see ErrBroken.
	ErrObserver = errors.New("observer failed")
	// ErrScheduled wraps the reason a scheduled event was refused, when it was
	// scheduled (a dry run found it can't be admitted) or when it came due.
	ErrScheduled = errors.New("scheduled event refused")
	// ErrBroken means an observer failed earlier, or a domain has a fault that
	// nothing gets past (own.go) or panicked (panic.go), so the log refuses to move until it is rebuilt from
	// its events, which are sound: Save still gives them.
	ErrBroken = errors.New("event log is broken")
	// ErrClockFixed means the log's clock can't be set or advanced by the log.
	ErrClockFixed = errors.New("clock cannot be moved by the log")
	// ErrBatchClock means a batch can't be rehearsed because the log's clock
	// can't be copied (it isn't a Cloner).
	ErrBatchClock = errors.New("clock cannot be copied to rehearse a batch")
	// ErrDuplicateType means two payloads claim the same event type.
	ErrDuplicateType = errors.New("duplicate event type")
)

// Type names an event type, in snake_case, as it appears in the JSONL.
type Type string

// Payload is the cause-specific content of an event. Implementations are
// plain structs (used by value) that marshal to JSON, hold only causes, and
// never hold the sequence, the timestamp or the actor, which the envelope owns.
type Payload interface {
	EventType() Type
}

// Unstepped is a Payload that doesn't move a fixed-step clock when the log
// stamps it: a harness instruction to the twin (a fault rule), not a write on
// GitHub, so scripting one leaves the world's timestamps where they would
// have been. It still takes a sequence number, like every event.
type Unstepped interface {
	Payload
	Unstepped()
}

// Unscheduled is a Payload that can't be dated after the clock's now: what it
// records comes from outside the twin as it happens (a consumer's answer to a
// webhook delivery, or its asking for one again), so a future one has nothing to
// be about.
type Unscheduled interface {
	Payload
	Unscheduled()
}

// SelfRecorded is a Payload that only the twin records, as it does what the event
// says (it calls a webhook): nobody can append one from outside a running twin
// (engine.Shell.Append). A seed can have one, since a saved log does.
type SelfRecorded interface {
	Payload
	SelfRecorded()
}

// HarnessActor is the actor of what no person of the service caused: the
// harness's instructions to the twin (a fault rule), and the service's own doings.
// It is the same in every twin's log, and a twin lets nobody else have the name.
const HarnessActor = "twin"

// Event is the envelope around one cause.
type Event struct {
	// Seq is the sequence number, assigned by the log. It starts at 1 and rises
	// by one for every event. Database IDs derive from it (internal/ids). It is
	// 0 for an event that is scheduled and not yet sequenced.
	Seq int64
	// At is the event's time: whole seconds, UTC. Timestamps may repeat but
	// never decrease as Seq rises. An event dated after the clock's now is
	// scheduled and only sequenced once the clock reaches it, so every
	// recorded event is visible.
	At time.Time
	// Actor is the login of who caused the event: a user, an App's bot
	// ("slug[bot]"), or the harness for causes that are GitHub's own.
	Actor string
	// Installation is, for an event an App's bot caused with an installation
	// access token, the installation it acted through (the sequence of its
	// app_installed); 0 otherwise. The domains bound the bot's reach by it:
	// a token acts for its own installation's account only.
	Installation int64
	// Job is, for an event that a GitHub Actions job caused with its own token, the
	// job, by its check run's ID; 0 otherwise, for what a runner reports of it too. The
	// domains bound what the event may do by the token's permissions.
	Job int64
	// Refused is why the log refused the event, for one that the twin made itself:
	// it didn't happen, has no Seq, and is none of Log.Events (Log.Refused).
	Refused string
	// Payload is the cause. Its EventType is the event's type.
	Payload Payload
}

// Scheduled reports whether the event is waiting for the clock to reach it, so
// has no sequence number yet.
func (e Event) Scheduled() bool { return e.Seq == 0 }

// Type is the event's type.
func (e Event) Type() Type { return e.Payload.EventType() }

// Draft is an event before the log has numbered and stamped it.
type Draft struct {
	// Actor is required.
	Actor string
	// Installation is optional: the installation a bot acted through
	// (Event.Installation).
	Installation int64
	// Job is optional: the job whose token was used (Event.Job).
	Job int64
	// At is optional: the zero time asks the log to stamp the event from its
	// clock. A seed file or a builder sets it to give the event a fixed date;
	// a date after the clock's now schedules the event until the clock gets there.
	At time.Time
	// Payload is required, and its type must be registered.
	Payload Payload
}

// Clock supplies event timestamps, and says when scheduled events are due.
// internal/clock has the real clocks (manual, fixed step, wall).
//
// Timestamps are whole seconds in UTC. The log only advances the clock after
// an append succeeds, so a rejected event never moves a stepping clock.
type Clock interface {
	// Now is the timestamp for the next event, in whole seconds and UTC. It
	// must not change the clock, and never returns a time earlier than before.
	Now() time.Time
	// Advance moves the clock on by its step after an event stamped from Now
	// was recorded: a fixed-step clock moves, a manual or wall clock does not.
	Advance()
}

// Cloner is a Clock that can copy itself, which AppendBatch needs to rehearse
// a batch without moving the real clock.
type Cloner interface {
	Clock
	// CloneClock returns an independent clock at the same time and mode.
	CloneClock() Clock
}

// Holder is a Clock that moves by itself and can be held, which AppendBatch does to do
// again what it rehearsed.
type Holder interface {
	// Hold keeps the clock, and its clones, at the present second until release.
	Hold() (release func())
}

// MovableClock is a Clock the harness can move. Log.SetClock and
// Log.AdvanceClock use it, and release what became due.
type MovableClock interface {
	Clock
	Set(t time.Time) error
	AdvanceBy(d time.Duration) error
}

// Observer sees every admitted event, once, in sequence order. The projection
// (card 007) is an observer, so the log and the projection can't diverge.
type Observer interface {
	// Observe applies ev to the observer's state. It is called after the event
	// passed validation and before the log records it. If it returns an error
	// the event is rejected and not recorded, so an observer should leave its
	// state unchanged on error (a projection applies in a transaction).
	Observe(ev Event) error
}

// Domain is one GitHub domain's contribution to the log: the payloads it owns
// and the rules for admitting them.
type Domain interface {
	// Payloads returns one zero value of each payload type the domain owns.
	// They are used to decode JSONL, so they must be struct values.
	Payloads() []Payload
	// Check validates ev against the events applied so far. It must not change
	// any state. Errors wrap ErrInvalid, ErrReference, ErrExists or
	// ErrNotAllowed.
	Check(ev Event) error
	// Apply records an event that passed Check. It cannot fail.
	Apply(ev Event)
}

// Completer is a Domain whose events name things kept beside the log (an
// image's layers), so that a log can come without them. Load asks it, once an
// event is refused, for everything the log lacks: whoever moves a world wants the
// list, not its first line.
type Completer interface {
	Domain
	// Missing names what p names that isn't there.
	Missing(p Payload) []string
}

// Follower is a Domain in which an event can bring on another that nobody asks
// for as it happens: GitHub's own doing, by the authority of whoever set it up
// (the merge auto-merge was waiting to make). It is a cause like any other, with
// its own sequence number, and the log appends it itself, in the tick of the
// event that brought it on (docs/event-log.md#an-event-the-twin-makes).
type Follower interface {
	Domain
	// Follow is the event the world now calls for, if any, given the last event
	// recorded (by this domain or another) and applied. It is asked again after
	// that one, so a chain is made one event at a time. It must be decided by the
	// events applied and nothing else, change no state, and return only a draft
	// its own Check accepts. The draft's time is the log's to set: last's.
	//
	// An event it is wrong about, which is refused all the same, is a fault of the
	// twin's, and skip says so from then on: Follow passes over it, and answers with
	// what is behind it.
	Follow(last Event, skip Skip) (Draft, bool)
}

// Skip says whether the log has refused the event that a draft is, made at that time,
// and still would: a Follower or a Waker that offers it all the same has the log broken,
// as nothing behind it would ever happen, and nobody would know.
type Skip func(at time.Time, d Draft) bool

// Waker is a Domain in which time alone can bring on an event: something GitHub
// does because nothing else happened first (the merge queue gives up on a group
// whose checks never reported). It is an event like a Follower's, but for having
// a time of its own (docs/event-log.md#a-deadline).
type Waker interface {
	Domain
	// Wake is the next such event, and when, if nothing else is recorded before
	// then. The log asks again after every event and keeps no answer, so there is
	// nothing to cancel. It must be decided by the events applied and nothing else,
	// not even what time it is, change no state, and return only a draft its own
	// Check accepts at that time, after which it isn't called for any more. The
	// draft's At is ignored. A time already past means at once. What skip says true
	// of it passes over, as a Follower does.
	Wake(skip Skip) (at time.Time, d Draft, ok bool)
}

// Taker is a Domain in which something takes a while that whoever asks for it waits for: a
// repository's creation, which GitHub answers once it is set up. A step clock then steps
// until it is done, so that the next write finds it so.
type Taker interface {
	// TakesUntil is when what the event did, which has just been applied, is done, the zero
	// time for at once.
	TakesUntil(ev Event) time.Time
}

// Omitter is a Waker that may be asked for more than anyone wants: a schedule that is due
// every few minutes, and a test that moves the clock a year. What it leaves out is an event
// like any other, so a log says it, and a load makes the same of it.
type Omitter interface {
	Waker
	// Omit is the event that says what won't be made of what Wake would offer before a
	// time, if that is too much. It happens before any of the rest, at the last event's
	// time. As Wake, it is decided by the events applied, and by that time, changes no
	// state, and isn't called for again once it is applied. What skip says true of it leaves.
	Omit(before time.Time, skip Skip) (d Draft, ok bool)
}
