package outbox

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// A webhook's delivery is what most calls are, and so what the errors here and
// /_twin call one.
var (
	// ErrDelivering means deliveries are being sent already: one is in flight at
	// a time.
	ErrDelivering = errors.New("webhook deliveries are already being sent; a webhook's handler can't ask for more, and needn't")
	// ErrWallClockDelivers means deliveries were asked for on a wall clock.
	ErrWallClockDelivers = errors.New("on a wall clock the twin sends webhook deliveries by itself; to know when it has, POST /_twin/webhooks/wait")
	// ErrHarnessDelivers means KeepDelivering was called on a manual or step
	// clock.
	ErrHarnessDelivers = errors.New("on a manual or step clock webhook deliveries are sent only when the harness asks (Deliver)")
	// ErrDeliveryStopped means the context Deliver was given ended. It wraps the
	// cause.
	ErrDeliveryStopped = errors.New("webhook deliveries were stopped; one that was in flight is owed again")
	// errNoAnswer ends a delivery whose consumer took too long. It never leaves
	// the package: the attempt is recorded as timed out.
	errNoAnswer = errors.New("the consumer didn't answer the webhook in time")
)

// DefaultMaxDeliveries is how many deliveries Deliver sends at most, unless
// told: two consumers that answer each other would never end.
const DefaultMaxDeliveries = 1000

// DeliverOptions say what Deliver sends.
type DeliverOptions struct {
	// Max is how many deliveries it may send, 0 for DefaultMaxDeliveries.
	Max int
	// FromSequence, if not 0, first makes the deliveries of the seed's
	// events from that one on, that had no attempt, owed.
	FromSequence int64
}

// Delivered is what Deliver did, and how things stood as it ended.
type Delivered struct {
	// Sent are the deliveries attempted, in order.
	Sent []Call
	Standing
}

// Standing is how the deliveries stand at a moment.
type Standing struct {
	// Withheld and Blocked are every delivery that is.
	Withheld, Blocked []Call
	// Settled and NextDue are Outbox.settled's.
	Settled bool
	NextDue *time.Time
	// Seq is the sequence of the last event.
	Seq int64
}

// Deliver sends the webhook deliveries that are due, one at a time, oldest
// first, those that their own handlers cause included, until none is
// (docs/webhooks.md#sending-and-settling). It holds the twin to take a delivery
// and to record its attempt, and never while it is sent, so the consumer may
// use the twin before it answers. Never call it inside Exclusive.
//
// If ctx ends, it stops: the delivery in flight is owed again, with no attempt
// recorded, though its consumer may have acted on it. The attempts before it
// stay recorded.
func (o *Outbox) Deliver(ctx context.Context, opts DeliverOptions) (Delivered, error) {
	if err := o.startDelivering(false, opts.FromSequence); err != nil {
		return Delivered{}, err
	}
	defer o.stopDelivering()
	limit := opts.Max
	if limit == 0 {
		limit = DefaultMaxDeliveries
	}
	var sent []int64
	for {
		if ctx.Err() != nil {
			return Delivered{}, fmt.Errorf("%w: %w", ErrDeliveryStopped, context.Cause(ctx))
		}
		next, done, err := o.nextDelivery(sent, limit)
		if err != nil {
			return Delivered{}, err
		}
		if done != nil {
			return *done, nil
		}
		attempted, err := o.send(ctx, *next)
		if err != nil {
			return Delivered{}, err
		}
		if attempted {
			sent = append(sent, next.ID)
		}
	}
}

// KeepDelivering sends the deliveries of a twin on a wall clock as they fall
// due, one at a time, until ctx ends, and sleeps while none is. It is the twin's
// only goroutine, and the caller's to start and to wait for
// (docs/server.md#concurrency). It also makes the deadlines (projection.Module) as the
// clock reaches them, which on a wall clock nobody else may come to do.
//
// It returns nil once ctx has ended: a delivery that was in flight is then owed
// again, with no attempt recorded, though its consumer may have acted on it. It
// ends early only with a fault of the twin's, or a delivery it can't make sense
// of.
func (o *Outbox) KeepDelivering(ctx context.Context) error {
	if err := o.startDelivering(true, 0); err != nil {
		return err
	}
	defer o.stopDelivering()
	for ctx.Err() == nil {
		next, idle, err := o.nextOrIdle()
		if err != nil {
			return err
		}
		if next == nil {
			o.sleep(ctx, idle)
			continue
		}
		if _, err := o.send(ctx, *next); err != nil {
			if errors.Is(err, ErrDeliveryStopped) {
				return nil
			}
			return err
		}
	}
	return nil
}

// idle is what ends a sleep: a change, or the time until something is due, if
// anything is.
type idle struct {
	changed <-chan struct{}
	due     time.Duration
	isDue   bool
}

// nextOrIdle takes the next delivery that is due, or says until when there is
// none, in the same hold of the twin, so that nothing falls between.
func (o *Outbox) nextOrIdle() (*taken, idle, error) {
	o.held.Lock()
	defer o.held.Unlock()
	if err := o.catchUp(); err != nil {
		return nil, idle{}, err
	}
	if d, err := o.takeDue(); d != nil || err != nil {
		return d, idle{}, err
	}
	until := idle{changed: o.held.Changes()}
	due, some, err := o.held.NextDue()
	if err != nil {
		return nil, idle{}, err //nolint:wrapcheck // it says what failed
	}
	_, owed, err := o.settled()
	if err != nil {
		return nil, idle{}, err
	}
	if owed != nil && (!some || owed.Before(due)) {
		due, some = *owed, true
	}
	if some {
		until.due, until.isDue = o.held.Clock().RealUntil(due)
	}
	return nil, until, nil
}

func (o *Outbox) sleep(ctx context.Context, until idle) {
	due := make(chan struct{})
	if until.isDue {
		stop := o.timers(until.due, func() { close(due) })
		defer stop()
	}
	select {
	case <-ctx.Done():
	case <-until.changed:
	case <-due:
	}
}

// startDelivering makes the caller the one sender. background is whether it is
// the wall clock's.
func (o *Outbox) startDelivering(background bool, from int64) error {
	o.held.Lock()
	defer o.held.Unlock()
	switch {
	case background && o.held.Clock().Mode() != clock.Wall:
		return ErrHarnessDelivers
	case !background && o.held.Clock().Mode() == clock.Wall:
		return ErrWallClockDelivers
	case o.delivering:
		return ErrDelivering
	}
	if err := o.catchUp(); err != nil {
		return err
	}
	if from != 0 {
		if err := o.oweFrom(from); err != nil {
			return err
		}
	}
	o.delivering = true
	return nil
}

// stopDelivering also puts back a delivery whose sending ended with nothing
// recorded, however that was.
func (o *Outbox) stopDelivering() {
	o.held.Lock()
	defer o.held.Unlock()
	o.inFlight, o.delivering = 0, false
}

// taken is a delivery in flight, and the clock when it was taken.
type taken struct {
	Call
	at time.Time
}

// takeDue takes the next delivery that is due, or nil. The caller holds the twin.
func (o *Outbox) takeDue() (*taken, error) {
	now := o.held.Clock().Now()
	c, ok, err := o.take(now)
	if !ok {
		return nil, err
	}
	return &taken{Call: c, at: now}, nil
}

// nextDelivery takes the next delivery that is due. If there is none, or as many
// were sent as may be, it says how things stand instead, in the same hold of the
// twin, so that Settled is true of the moment the last one was looked for.
func (o *Outbox) nextDelivery(sent []int64, limit int) (*taken, *Delivered, error) {
	o.held.Lock()
	defer o.held.Unlock()
	if err := o.catchUp(); err != nil {
		return nil, nil, err
	}
	if len(sent) < limit {
		if d, err := o.takeDue(); d != nil || err != nil {
			return d, nil, err
		}
	}
	out := Delivered{Sent: make([]Call, len(sent))}
	var err error
	for i, id := range sent {
		if out.Sent[i], _, err = o.Find(id); err != nil {
			return nil, nil, err
		}
	}
	out.Standing, err = o.standing()
	return nil, &out, err
}

// standing is how the deliveries stand. The caller holds the twin.
func (o *Outbox) standing() (out Standing, err error) {
	out.Seq = o.held.Seq()
	if out.Settled, out.NextDue, err = o.settled(); err != nil {
		return out, err
	}
	if out.Withheld, err = o.read(`WHERE state = 'withheld' ORDER BY id`); err != nil {
		return out, err
	}
	out.Blocked, err = o.read(`WHERE state = 'blocked' ORDER BY id`)
	return out, err
}

// send posts a delivery that was taken, not holding the twin, and then records
// what came of it. attempted is false for one that is blocked. An error means
// nothing was recorded, and the delivery is still in flight: stopDelivering puts
// it back.
//
// On a wall clock the consumer has Config.Timeout to answer in, whole: one that
// takes longer is hung up on, which is an attempt. On the others a second isn't
// real, and only the harness ends the wait.
func (o *Outbox) send(ctx context.Context, d taken) (attempted bool, err error) {
	limited := ctx
	if o.held.Clock().Mode() == clock.Wall { // it never changes, so it needs no lock
		var cancel context.CancelFunc
		limited, cancel = o.timers.Limit(ctx, o.timeout, errNoAnswer)
		defer cancel()
	}
	out, err := o.sender.Send(limited, d.Call)
	timedOut := errors.Is(err, errNoAnswer)
	blocked := errors.Is(err, ErrBlocked)
	if err != nil && !blocked && !timedOut {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrDeliveryStopped, err)
		}
		return false, err
	}
	o.held.Lock()
	defer o.held.Unlock()
	if blocked {
		if err := o.block(err.Error()); err != nil {
			return false, err
		}
		o.held.Wake() // no event says so
		return false, nil
	}
	if err := o.catchUp(); err != nil {
		return false, err
	}
	if timedOut {
		out = Outcome{End: TimedOut}
	}
	out.Took = o.held.Clock().Now().Sub(d.at)
	if _, _, err := o.held.Do(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: o.rules.Attempt(d.ID, out)}); err != nil {
		return false, fmt.Errorf("record webhook delivery %d: %w", d.ID, err)
	}
	o.inFlight = 0
	return true, nil
}
