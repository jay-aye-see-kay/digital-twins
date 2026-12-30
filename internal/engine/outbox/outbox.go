// Package outbox is the calls a twin owes others because of what is written: a webhook
// delivered to a consumer, or a request to another service's API. What owes one,
// where it goes and its bytes are the twin's (Rules). That it is worked out in the
// transaction of its cause and frozen, sent once and one at a time with the twin
// unlocked, recorded as a write, made to go
// wrong on request, and driven and waited for under /_twin/webhooks, is here.
// GitHub's use of it is internal/webhook, whose document is this one's too
// (docs/webhooks.md).
//
// The engine tells it of every write (Outbox.Around). It is kept in memory, and learns of a
// transaction's calls as that commits. Like the state, it belongs to the twin's single
// writer. It starts no goroutine: on a wall clock the twin's caller runs one,
// KeepDelivering.
package outbox

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

var (
	// ErrRule means a rule of the twin's owes what can't be, which is a fault.
	ErrRule = errors.New("webhook rule")
	// ErrAttempt means an attempt is recorded at a call that there isn't, or
	// that wasn't to be sent.
	ErrAttempt = errors.New("attempt at a webhook delivery")
	// ErrConfig means a Config is missing something.
	ErrConfig = errors.New("invalid outbox config")
)

// Rules are the twin's half of its outbox. Both are asked holding the twin.
type Rules interface {
	// Owes says what a write owes. It is asked of every write once that is checked, with
	// the state as the write finds it, and what it returns is asked once the state is as the
	// write leaves it, and gives the calls, in the order to send them, whole but
	// for what the outbox says of a Call: nil for a write that owes none. So a rule reads on
	// each side what it needs. An error here refuses the write, which is how one that asks
	// for a call again hears that there is none; one from what it returns is a fault.
	//
	// It is asked of a seed's writes too, and must be a function of the state and the
	// write: no clock, no random source. An attempt is a write as any other, so what
	// a failure leads to, if anything, is owed here.
	Owes(ev eventlog.Event) (after func() ([]Call, error), err error)
	// Attempt is the write that records what came of the call with the ID, which
	// the harness's actor causes. The outbox knows it again as it comes.
	Attempt(call int64, o Outcome) Attempt
}

// Attempt is the payload of the event that a call was attempted, in the twin's
// own type and words. Only the twin records one, as it happens, and no clock steps
// for it. Its module checks what the state alone shows of it; that the call
// is there and was to be sent, the outbox does.
type Attempt interface {
	eventlog.SelfRecorded
	eventlog.Unstepped
	// AttemptOf is the ID of the call.
	AttemptOf() int64
}

// State is where a call stands.
type State string

// The states (docs/webhooks.md#driving-it).
const (
	// Owed is to be sent, now or at its due time.
	Owed State = "owed"
	// Past was caused by the seed, so it isn't owed.
	Past State = "past"
	// Withheld is one the service sends or may send and the twin can't make.
	Withheld State = "withheld"
	// InFlight is being posted. At most one call is.
	InFlight State = "in_flight"
	// Attempted has had its one attempt: Call.Recorded.
	Attempted State = "attempted"
	// Blocked wasn't sent, as its target isn't allowed.
	Blocked State = "blocked"
	// Dropped was lost by a fault rule: it is never sent.
	Dropped State = "dropped"
)

// states are all of them.
func states() []State {
	return []State{Owed, Past, Withheld, InFlight, Attempted, Blocked, Dropped}
}

// Header is one header of a call's request, spelt as it is sent.
type Header struct{ Name, Value string }

// Call is one request owed, frozen when it was caused, but for its Stamp and, of a past
// one, how its Body is kept.
type Call struct {
	// ID is the outbox's to give: the n'th call (from 1) that the event with
	// sequence s causes is 1000s+n, so IDs rise in the order calls are owed. Seq is s.
	ID, Seq int64
	// URL, Headers and Body are the request, a POST, sent as they are, with no
	// User-Agent unless Headers has one. InsecureSSL
	// is whether a certificate that can't be verified will do.
	URL         string
	InsecureSSL bool
	Headers     []Header
	Body        []byte
	// Make, if not nil, makes the Body, which is nil until then. A call that is owed has it
	// made at once. One that is past keeps what it is made of, and one that has been sent a
	// smaller form of it (pack), as few of a long seed's are ever looked at: it is made as
	// somebody lists it (Read) or asks for it (Find), and as it is owed again. It must be a
	// pure function of what it holds, which nothing may change: it is run without the twin,
	// and more than once.
	Make func() ([]byte, error)
	// Stamp, if not nil, is the headers that say when the call is sent, such as a
	// signature of the body and the time: they go after Headers, and are made as it is taken to be
	// sent, for the clock's now. It must be a pure function.
	Stamp func(at time.Time, body []byte) []Header
	// Due is when it is to be sent. One that is reordered may wait longer (turn).
	Due time.Time
	// State is the outbox's.
	State State
	// Reason is why the call can't be made, from the rule that owes it: it is then
	// Withheld, or Past as a seed is done. For a Blocked one it is the outbox's.
	Reason string
	// Fault is what the harness has go wrong with it, nil for nothing.
	Fault *Fault
	// DuplicateOf is the ID of the call that a fault had this one repeat, 0 for one
	// that isn't a duplicate. The outbox makes it.
	DuplicateOf int64
	// Recorded is the event that says what came of sending it, nil until then.
	Recorded *eventlog.Event
	// About is what the twin knows it by, in a type of the twin's.
	About any
}

// maxCalls is one more than an event can cause, so that IDs don't meet.
const maxCalls = 1000

// PastLimit begins the Reason of the call that stands for those an event owes past what it
// can have IDs for.
const PastLimit = "the twin numbers at most 999 deliveries of one event"

// Config is what an outbox is made from.
type Config struct {
	// Clock is the twin's, required.
	Clock *clock.Clock
	// Timers are the waits on real time, nil for the machine's (clock.RealTimers).
	Timers clock.Timers
	// Timeout is how long whoever is called has to answer, on a wall clock:
	// required, or every call would have run out of time as it was made.
	Timeout time.Duration
	// Allow are the targets that calls may go to besides loopback.
	Allow []Target
}

// Outbox holds every call that writes have caused, and sends them. Its methods that
// take the twin (Read, Deliver, KeepDelivering, Wait) are never for inside
// Exclusive; the others are only for who holds it.
type Outbox struct {
	rules   Rules
	clock   *clock.Clock
	timers  clock.Timers
	timeout time.Duration
	// sender is used without the lock.
	sender *Sender

	// held is the engine's inside, from Loaded on.
	held engine.Held
	// loading is true until Loaded: what an event causes meanwhile is past.
	loading bool
	calls   []Call
	// Of the first calls, as many as settled are neither owed nor in flight, and won't be
	// again but by oweFrom. blocked are how many are Blocked, of all.
	settled, blocked int
	packer           packer
	// delivering is whether Deliver or KeepDelivering is running: it is the one
	// that sends.
	delivering bool
}

// New is an empty outbox. Every call is past until Loaded.
func New(rules Rules, cfg Config) (*Outbox, error) {
	if cfg.Clock == nil || cfg.Timeout <= 0 {
		return nil, fmt.Errorf("%w: a clock and a timeout are required", ErrConfig)
	}
	o := &Outbox{rules: rules, clock: cfg.Clock, timers: cfg.Timers, timeout: cfg.Timeout, sender: NewSender(cfg.Allow), loading: true}
	if o.timers == nil {
		o.timers = clock.RealTimers
	}
	return o, nil
}

// Loaded says that engine.New has returned, with held: the seed is
// over, and what later writes cause is owed.
func (o *Outbox) Loaded(held engine.Held) { o.held, o.loading = held, false }

// Around is what the engine tells of every write (engine.Config).
func (o *Outbox) Around(tx projection.Tx, ev eventlog.Event) (after func() error, err error) {
	owes, err := o.rules.Owes(ev)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's own rule says what is wrong, and the state which write
	}
	attempt, ended := ev.Payload.(Attempt)
	if owes == nil && !ended {
		return nil, nil //nolint:nilnil // most writes owe nobody anything
	}
	learn := tx.OnCommit
	if o.loading {
		// A seed is one transaction, whose attempts are at calls of its own, and there is no twin
		// if it fails.
		learn = func(fn func()) { fn() }
	}
	return func() error {
		if ended {
			if err := o.attemptable(ev, attempt.AttemptOf()); err != nil {
				return err
			}
			learn(func() { o.attempted(ev, attempt.AttemptOf()) })
		}
		if owes == nil {
			return nil
		}
		owed, err := owes()
		if err != nil {
			return err
		}
		made, err := o.numbered(ev, owed)
		if err != nil {
			return err
		}
		learn(func() { o.calls = append(o.calls, made...) })
		return nil
	}, nil
}

// numbered are the calls that a write owes, in their first state.
func (o *Outbox) numbered(ev eventlog.Event, owed []Call) ([]Call, error) {
	var made []Call
	for i, c := range owed {
		c.ID, c.Seq = ev.Seq*maxCalls+int64(len(made)+1), ev.Seq
		more, err := o.put(made, c)
		if err != nil {
			return nil, err
		}
		// The last ID is for the rest, if there are more. How many somebody is owed follows
		// from what the harness has set up, which mustn't be a fault.
		if left := len(owed) - i; len(more) >= maxCalls || len(more) == maxCalls-1 && left > 1 {
			rest := Call{ID: c.ID, Seq: c.Seq, URL: c.URL, InsecureSSL: c.InsecureSSL, Due: c.Due, About: c.About}
			rest.Reason = fmt.Sprintf("%s: this one stands for the last %d of the %d that event %d owes, none of which is sent", PastLimit, left, len(owed), ev.Seq)
			return o.put(made, rest)
		}
		made = more
	}
	return made, nil
}

// Calls are all of them, oldest first. Their bodies are the outbox's own: don't
// change them. One's that isn't to be sent may have to be made yet (Complete).
func (o *Outbox) Calls() []Call { return slices.Clone(o.calls) }

// Read is Calls for who doesn't hold the twin, with every body made. The twin isn't held
// while they are.
func (o *Outbox) Read() ([]Call, error) {
	page, err := o.List(Query{})
	if err == nil {
		err = completeAll(page.Calls)
	}
	if err != nil {
		return nil, err
	}
	return page.Calls, nil
}

// Query says which calls List gives: the zero value all.
type Query struct {
	// After leaves out those with this ID or a lower one, and Limit those after so many,
	// 0 for no limit.
	After int64
	Limit int
	// States are those to give, nil for any.
	States []State
}

// Page is what a Query finds, oldest first.
type Page struct {
	// Calls are as Outbox.Calls gives them, so a body may have to be made.
	Calls []Call
	// More is that Limit left some out.
	More bool
	// Settled and NextDue are the function Settled's, of all there are.
	Settled bool
	NextDue *time.Time
}

// List is the calls that the query is for, for who doesn't hold the twin.
func (o *Outbox) List(q Query) (Page, error) {
	o.held.Lock()
	defer o.held.Unlock()
	if err := o.catchUp(); err != nil {
		return Page{}, err
	}
	var out Page
	out.Settled, out.NextDue = o.settle()
	if out.NextDue != nil {
		out.NextDue = new(*out.NextDue) // it is the outbox's own
	}
	from, found := slices.BinarySearchFunc(o.calls, q.After, func(c Call, id int64) int { return cmp.Compare(c.ID, id) })
	if found {
		from++
	}
	for _, c := range o.calls[from:] {
		if q.States != nil && !slices.Contains(q.States, c.State) {
			continue
		}
		if q.Limit > 0 && len(out.Calls) == q.Limit {
			out.More = true
			break
		}
		out.Calls = append(out.Calls, c)
	}
	return out, nil
}

func completeAll(calls []Call) error {
	for i := range calls {
		if err := Complete(&calls[i]); err != nil {
			return err
		}
	}
	return nil
}

// Complete has the call's body made, if it isn't yet.
func Complete(c *Call) error {
	if c.Make == nil {
		return nil
	}
	body, err := c.Make()
	if err != nil {
		return fmt.Errorf("%w: the body of delivery %d: %w", ErrRule, c.ID, err)
	}
	c.Body, c.Make = body, nil
	return nil
}

// Find is the call with the ID, with its body.
func (o *Outbox) Find(id int64) (c Call, ok bool, err error) {
	found := o.find(id)
	if found == nil {
		return Call{}, false, nil
	}
	c = *found
	err = Complete(&c)
	return c, true, err
}

func (o *Outbox) find(id int64) *Call {
	i, ok := slices.BinarySearchFunc(o.calls, id, func(c Call, id int64) int { return cmp.Compare(c.ID, id) })
	if !ok {
		return nil
	}
	return &o.calls[i]
}

// catchUp is engine.Held.CatchUp. The caller holds the twin.
func (o *Outbox) catchUp() error { return o.held.CatchUp() } //nolint:wrapcheck // it says what failed
