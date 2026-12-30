// Package outbox is the calls a twin owes others because of what is written: a webhook
// delivered to a consumer, or a request to another service's API. What owes one,
// where it goes and its bytes are the twin's (Rules). That it is worked out in the
// transaction of its cause and frozen, sent once and one at a time with the twin
// unlocked, recorded as a write, made to go
// wrong on request, and driven and waited for under /__control/webhooks, is here.
// GitHub's use of it is internal/webhook, whose document is this one's too
// (docs/webhooks.md).
//
// The calls are rows (Module), and the engine tells it of every write (Outbox.Around). In
// memory is only which call is being sent now, which is this process's: whoever goes on from
// an image of the twin owes that one still. Like the state, it belongs to the twin's single
// writer. It starts no goroutine: the twin's caller runs one,
// KeepDelivering, for while the clock runs.
package outbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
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

// Rules are the twin's half of its outbox. They are asked holding the twin.
type Rules interface {
	// Owes says what a write owes. It is asked of every write once that is checked, with
	// the state as the write finds it, and what it returns is asked once the state is as the
	// write leaves it, and gives the calls, in the order to send them, whole but
	// for what the outbox says of a Call: nil for a write that owes none. So a rule reads on
	// each side what it needs. An error here refuses the write, which is how one that asks
	// for a call again hears that there is none; one from what it returns is a fault.
	//
	// It is asked of a story's writes too, and must be a function of the state and the
	// write: no clock, no random source. An attempt is a write as any other, so what
	// a failure leads to, if anything, is owed here.
	Owes(ev eventlog.Event) (after func() ([]Call, error), err error)
	// Attempt is the write that records what came of the call with the ID, which
	// the harness's actor causes. The outbox knows it again as it comes.
	Attempt(call int64, o Outcome) Attempt
	// Stamp is the headers that say when the call is sent, such as a signature of the body and
	// the time, or nil for none. They go after its Headers. It must be a pure function.
	Stamp(c Call, at time.Time) []Header
	// Swaps is whether a call that comes after a reordered one (Reorder) is one to go before
	// it. It must be a pure function.
	Swaps(reordered, next Call) bool
}

// Attempt is the payload of the event that a call was attempted, in the twin's
// own type and words. Only the twin records one, as it happens, and no clock steps
// for it. Its module checks what the state alone shows of it; that the call
// is there and was to be sent, the outbox does.
type Attempt interface {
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
	// Withheld is one the service sends or may send and the twin can't make, or that was Blocked
	// and let go.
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
	return []State{Owed, Withheld, InFlight, Attempted, Blocked, Dropped}
}

// Header is one header of a call's request, spelt as it is sent.
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Call is one request owed, frozen when it was caused.
type Call struct {
	// ID is the outbox's to give: the n'th call (from 1) that the event with
	// sequence s causes is 1000s+n, so IDs rise in the order calls are owed. Seq is s.
	ID, Seq int64
	// URL, Headers and Body are the request, a POST, sent as they are but for its stamp
	// (Rules.Stamp), with no User-Agent unless Headers has one. InsecureSSL
	// is whether a certificate that can't be verified will do.
	URL         string
	InsecureSSL bool
	Headers     []Header
	Body        []byte
	// Due is when it is to be sent. One that is reordered may wait longer (turn).
	Due time.Time
	// State is the outbox's.
	State State
	// Reason is why the call can't be made, from the rule that owes it: it is then
	// Withheld. For a Blocked one it is the outbox's.
	Reason string
	// Fault is what the harness has go wrong with it, nil for nothing.
	Fault *Fault
	// DuplicateOf is the ID of the call that a fault had this one repeat, 0 for one
	// that isn't a duplicate. The outbox makes it.
	DuplicateOf int64
	// Recorded is what came of sending it, nil until then.
	Recorded *Recorded
	// To is who it is for, by the twin's own number of them (Outbox.CallsTo).
	To int64
	// About is what the twin knows it by, in JSON of the twin's.
	About json.RawMessage
}

// Recorded is the write that says what came of a call.
type Recorded struct {
	Seq int64     `json:"seq"`
	At  time.Time `json:"at"`
	// Payload is the twin's own Attempt, as JSON (Is).
	Payload json.RawMessage `json:"payload"`
}

// Is reads the twin's own Attempt into one.
func (r *Recorded) Is(attempt any) {
	if err := json.Unmarshal(r.Payload, attempt); err != nil {
		panic(fmt.Errorf("%w: what was recorded as %d: %w", ErrAttempt, r.Seq, err)) // it was made of one
	}
}

// maxCalls is one more than an event can cause, so that IDs don't meet.
const maxCalls = 1000

// PastLimit begins the Reason of the call that stands for those an event owes past what it
// can have IDs for.
const PastLimit = "the twin numbers at most 999 deliveries of one event"

// Module is where the calls are. A twin has it among its own.
func Module() projection.Module {
	return projection.Module{Name: "outbox", Schema: []string{
		`CREATE TABLE calls (
			id INTEGER PRIMARY KEY,
			seq INTEGER NOT NULL,
			url TEXT NOT NULL,
			insecure_ssl INTEGER NOT NULL,
			headers TEXT NOT NULL, -- JSON
			due TEXT NOT NULL,
			state TEXT NOT NULL, -- never in_flight, which is owed here
			reason TEXT NOT NULL,
			fault TEXT, -- JSON
			duplicate_of INTEGER NOT NULL,
			-- Of a reordered one alone: the call that goes before it, 0 while there is none.
			swapped INTEGER,
			attempt TEXT, -- Recorded, as JSON
			goes_to INTEGER NOT NULL,
			about TEXT NOT NULL, -- JSON
			body BLOB -- null for one that can't be made; last, as SQLite reads past it for what comes after
		) STRICT`,
		// None is of every state: SQLite would take it for all that names one.
		`CREATE INDEX calls_stuck ON calls (state, id) WHERE state = 'withheld' OR state = 'blocked'`,
		`CREATE INDEX calls_owed ON calls (due, id) WHERE state = 'owed'`,
		`CREATE INDEX calls_reordered ON calls (due, id) WHERE state = 'owed' AND swapped > 0`,
		`CREATE INDEX calls_unswapped ON calls (id) WHERE swapped = 0`,
		`CREATE INDEX calls_seq ON calls (seq)`,
		`CREATE INDEX calls_to ON calls (goes_to, id)`,
	}}
}

// Config is what an outbox is made from.
type Config struct {
	// Timers are the waits on real time, nil for the machine's (clock.RealTimers).
	Timers clock.Timers
	// Timeout is how long whoever is called has to answer, while the clock runs:
	// required, or every call would have run out of time as it was made.
	Timeout time.Duration
	// Allow are the targets that calls may go to besides loopback.
	Allow []Target
}

// Outbox has every call that writes have caused, and sends them. Its methods that
// take the twin (Read, List, Deliver, KeepDelivering, Wait) are never for inside
// Exclusive; the others are only for who holds it.
type Outbox struct {
	rules   Rules
	state   *projection.Projection
	timers  clock.Timers
	timeout time.Duration
	// sender is used without the lock.
	sender *Sender

	// held is the engine's inside (Begin).
	held engine.Held
	// inFlight is the call that is being posted, 0 for none.
	inFlight int64
	// delivering is whether Deliver is running: it is the one that sends, and KeepDelivering
	// waits.
	delivering bool
}

// New is the outbox of a state, which has its Module.
func New(state *projection.Projection, rules Rules, cfg Config) (*Outbox, error) {
	if cfg.Timeout <= 0 {
		return nil, fmt.Errorf("%w: a timeout is required", ErrConfig)
	}
	o := &Outbox{rules: rules, state: state, timers: cfg.Timers, timeout: cfg.Timeout, sender: NewSender(cfg.Allow)}
	if o.timers == nil {
		o.timers = clock.RealTimers
	}
	return o, nil
}

// Begin is for once engine.New has returned, with what it held.
func (o *Outbox) Begin(held engine.Held) { o.held = held }

// Around is what the engine tells of every write (engine.Config).
func (o *Outbox) Around(tx projection.Tx, ev eventlog.Event) (after func() error, err error) {
	owes, err := o.rules.Owes(ev)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's own rule says what is wrong, and the state which write
	}
	attempt, ended := ev.Payload.(Attempt)
	if ended {
		if err := o.attempted(tx, ev, attempt.AttemptOf()); err != nil {
			return nil, err
		}
	}
	if owes == nil {
		return nil, nil //nolint:nilnil // most writes owe nobody anything
	}
	return func() error {
		owed, err := owes()
		if err != nil {
			return err
		}
		return o.owe(tx, ev, owed)
	}, nil
}

// owe has the state have the calls that a write owes.
func (o *Outbox) owe(tx projection.Tx, ev eventlog.Event, owed []Call) error {
	n := 0 // so many have an ID
	for i, c := range owed {
		c.ID, c.Seq = ev.Seq*maxCalls+int64(n+1), ev.Seq
		made, err := first(c)
		if err != nil {
			return err
		}
		// The last ID is for the rest, if there are more. How many somebody is owed follows
		// from what the harness has set up, which mustn't be a fault.
		left := len(owed) - i
		last := n+len(made) >= maxCalls || n+len(made) == maxCalls-1 && left > 1
		if last {
			rest := Call{ID: c.ID, Seq: c.Seq, URL: c.URL, InsecureSSL: c.InsecureSSL, Due: c.Due, To: c.To, About: c.About}
			rest.Reason = fmt.Sprintf("%s: this one stands for the last %d of the %d that event %d owes, none of which is sent", PastLimit, left, len(owed), ev.Seq)
			if made, err = first(rest); err != nil {
				return err
			}
		}
		for _, c := range made {
			if err := o.add(tx, c); err != nil {
				return err
			}
		}
		if last {
			return nil
		}
		n += len(made)
	}
	return nil
}

// add makes the row of a call, and has the reordered ones that waited for such a one know it.
func (o *Outbox) add(tx projection.Tx, c Call) error {
	headers, err := json.Marshal(c.Headers)
	if err != nil {
		return fmt.Errorf("%w: headers: %w", ErrRule, err)
	}
	var fault, swapped any
	if c.Fault != nil {
		raw, err := json.Marshal(c.Fault)
		if err != nil {
			return fmt.Errorf("%w: a fault: %w", ErrRule, err)
		}
		fault = string(raw)
	}
	if c.has(Reorder) {
		swapped = 0
	}
	if c.About == nil {
		c.About = json.RawMessage("null")
	}
	if c.Reason == "" && c.State != Dropped { // or it is never sent
		waiting, err := o.read(`WHERE swapped = 0 AND state = 'owed' ORDER BY id`)
		if err != nil {
			return err
		}
		for _, w := range waiting {
			if o.rules.Swaps(w, c) {
				tx.Exec(`UPDATE calls SET swapped = ? WHERE id = ?`, c.ID, w.ID)
			}
		}
	}
	tx.Exec(`INSERT INTO calls (id, seq, url, insecure_ssl, headers, body, due, state, reason, fault, duplicate_of, swapped, goes_to, about) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Seq, c.URL, c.InsecureSSL, string(headers), c.Body, projection.FormatTime(c.Due), string(c.State), c.Reason, fault, c.DuplicateOf, swapped, c.To, string(c.About))
	return nil
}

// stateNow is SQL for a call's State, with the one in flight.
const stateNow = `CASE WHEN state = 'owed' AND id = ? THEN 'in_flight' ELSE state END`

// read is the calls that the end of a query is for.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: it is the question of no request
func (o *Outbox) read(where string, args ...any) ([]Call, error) {
	return o.readWith(`body`, where, args...)
}

// readWith is read with an expression for the body.
//
//nolint:contextcheck,nolintlint // as above
func (o *Outbox) readWith(body, where string, args ...any) ([]Call, error) {
	ctx := context.Background()
	db, err := o.state.Read(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	return projection.QueryAll(ctx, db, o.scan, `SELECT id, seq, url, insecure_ssl, headers, `+body+`, due, `+stateNow+`, reason, fault, duplicate_of, attempt, goes_to, about FROM calls c `+where, //nolint:wrapcheck // as above
		append([]any{o.inFlight}, args...)...)
}

func (o *Outbox) scan(r *sql.Rows) (c Call, err error) {
	var about string
	var attempt sql.NullString
	if err := r.Scan(&c.ID, &c.Seq, &c.URL, &c.InsecureSSL, projection.ScanJSON(&c.Headers), &c.Body, projection.ScanTime(&c.Due), &c.State, &c.Reason, projection.ScanJSON(&c.Fault), &c.DuplicateOf, &attempt, &c.To, &about); err != nil {
		return c, fmt.Errorf("scan: %w", err)
	}
	c.About = json.RawMessage(about)
	if attempt.Valid {
		if err := json.Unmarshal([]byte(attempt.String), &c.Recorded); err != nil {
			return c, fmt.Errorf("the attempt at delivery %d: %w", c.ID, err)
		}
	}
	return c, nil
}

// CallsTo are those to who has the number (Call.To), oldest first.
func (o *Outbox) CallsTo(to int64) ([]Call, error) {
	return o.read(`WHERE goes_to = ? ORDER BY id`, to)
}

// Read is all of the calls, oldest first, for who doesn't hold the twin.
func (o *Outbox) Read() ([]Call, error) {
	page, err := o.List(Query{})
	return page.Calls, err
}

// Query says which calls List gives: the zero value all.
type Query struct {
	// After leaves out those with this ID or a lower one, and Limit those after so many,
	// 0 for no limit.
	After int64
	Limit int
	// States are those to give, nil for any.
	States []State
	// Bodiless has the calls without their bodies, which are most of what there is to read.
	Bodiless bool
}

// Page is what a Query finds, oldest first.
type Page struct {
	Calls []Call
	// More is that Limit left some out.
	More bool
	// Settled and NextDue are Outbox.settled's, of all there are.
	Settled bool
	NextDue *time.Time
}

// List is the calls that the query is for, for who doesn't hold the twin.
func (o *Outbox) List(q Query) (out Page, err error) {
	o.held.Lock()
	defer o.held.Unlock()
	if err := o.catchUp(); err != nil {
		return Page{}, err
	}
	if out.Settled, out.NextDue, err = o.settled(); err != nil {
		return Page{}, err
	}
	where, args := `WHERE id > ?`, []any{q.After}
	if q.States != nil {
		where, args = where+` AND `+stateNow+` IN (?`+strings.Repeat(`, ?`, len(q.States)-1)+`)`, append(args, o.inFlight)
		for _, s := range q.States {
			args = append(args, string(s))
		}
	}
	if where += ` ORDER BY id`; q.Limit > 0 {
		where, args = where+` LIMIT ?`, append(args, q.Limit+1)
	}
	body := `body`
	if q.Bodiless {
		body = `NULL`
	}
	if out.Calls, err = o.readWith(body, where, args...); err != nil {
		return Page{}, err
	}
	if q.Limit > 0 && len(out.Calls) > q.Limit {
		out.Calls, out.More = out.Calls[:q.Limit], true
	}
	return out, nil
}

// Waiting is how many calls keep the outbox from being settled.
//
//nolint:contextcheck,nolintlint // contextcheck reads it here: it is the question of no request
func (o *Outbox) Waiting() (n int, err error) {
	err = o.state.Ask(context.Background(), func(db projection.DB) error {
		for _, state := range []string{`'owed'`, `'blocked'`} { // each with its index
			var some int
			db.Get(`SELECT count(*) FROM calls WHERE state = `+state, nil, &some)
			n += some
		}
		return nil
	})
	return n, err //nolint:wrapcheck // it says what it is
}

// Find is the call with the ID.
func (o *Outbox) Find(id int64) (c Call, ok bool, err error) {
	found, err := o.read(`WHERE id = ?`, id)
	if err != nil || len(found) == 0 {
		return Call{}, false, err
	}
	return found[0], true, nil
}

// catchUp is engine.Held.CatchUp. The caller holds the twin.
func (o *Outbox) catchUp() error { return o.held.CatchUp() } //nolint:wrapcheck // it says what failed
