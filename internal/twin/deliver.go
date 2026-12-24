package twin

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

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
	// ErrRecordedOnly means an event was appended that only the twin records.
	ErrRecordedOnly = errors.New("only the twin records this event, as it sends a webhook delivery")
	// errNoAnswer ends a delivery whose consumer took too long. It never leaves
	// the package: the attempt is recorded as timed out.
	errNoAnswer = errors.New("the consumer didn't answer the webhook in time")
)

// deliveryLimit is how long a consumer has to answer on a wall clock.
const deliveryLimit = hookdomain.TimeoutSeconds * time.Second

// DefaultMaxDeliveries is how many deliveries Deliver sends at most, unless
// told: two Apps that answer each other would never end.
const DefaultMaxDeliveries = 1000

// DeliverOptions say what Deliver sends.
type DeliverOptions struct {
	// Max is how many deliveries it may send, 0 for DefaultMaxDeliveries.
	Max int
	// FromSequence, if not 0, first makes the deliveries of the loaded log's
	// events from that one on, that had no attempt, owed.
	FromSequence int64
}

// Delivered is what Deliver did, and how things stood as it ended.
type Delivered struct {
	// Sent are the deliveries attempted, in order.
	Sent []webhook.Delivery
	Standing
}

// Standing is how the deliveries stand at a moment.
type Standing struct {
	// Withheld and Blocked are every delivery that is.
	Withheld, Blocked []webhook.Delivery
	// Settled and NextDue are webhook.Settled's.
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
func (t *Twin) Deliver(ctx context.Context, opts DeliverOptions) (Delivered, error) {
	if err := t.startDelivering(false, opts.FromSequence); err != nil {
		return Delivered{}, err
	}
	defer t.stopDelivering()
	limit := opts.Max
	if limit == 0 {
		limit = DefaultMaxDeliveries
	}
	var sent []int64
	for {
		if ctx.Err() != nil {
			return Delivered{}, fmt.Errorf("%w: %w", ErrDeliveryStopped, context.Cause(ctx))
		}
		next, done, err := t.nextDelivery(sent, limit)
		if err != nil {
			return Delivered{}, err
		}
		if done != nil {
			return *done, nil
		}
		attempted, err := t.send(ctx, *next)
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
// (docs/server.md#concurrency). It also releases the scheduled events and
// makes the deadlines (eventlog.Waker) as the clock reaches them, which on a wall
// clock nobody else may come to do.
//
// It returns nil once ctx has ended: a delivery that was in flight is then owed
// again, with no attempt recorded, though its consumer may have acted on it. It
// ends early only with what broke the twin, or a delivery it can't make sense
// of.
func (t *Twin) KeepDelivering(ctx context.Context) error {
	if err := t.startDelivering(true, 0); err != nil {
		return err
	}
	defer t.stopDelivering()
	for ctx.Err() == nil {
		next, idle, err := t.nextOrIdle()
		if err != nil {
			return err
		}
		if next == nil {
			t.sleep(ctx, idle)
			continue
		}
		if _, err := t.send(ctx, *next); err != nil {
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
func (t *Twin) nextOrIdle() (*taken, idle, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return nil, idle{}, err
	}
	if d := t.take(); d != nil {
		return d, idle{}, nil
	}
	until := idle{changed: t.changes()}
	due, some := t.log.NextDue()
	if owed, ok := t.outbox.NextDue(); ok && (!some || owed.Before(due)) {
		due, some = owed, true
	}
	if some {
		until.due, until.isDue = t.clock.RealUntil(due)
	}
	return nil, until, nil
}

func (t *Twin) sleep(ctx context.Context, until idle) {
	due := make(chan struct{})
	if until.isDue {
		stop := t.timers(until.due, func() { close(due) })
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
func (t *Twin) startDelivering(background bool, from int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.outbox == nil:
		return ErrNoWebhooks
	case background && t.clock.Mode() != clock.Wall:
		return ErrHarnessDelivers
	case !background && t.clock.Mode() == clock.Wall:
		return ErrWallClockDelivers
	case t.delivering:
		return ErrDelivering
	}
	if err := t.healthy(); err != nil {
		return err
	}
	t.delivering = true
	if from != 0 {
		t.outbox.OweFrom(from)
	}
	return nil
}

// stopDelivering also puts back a delivery whose sending ended with nothing
// recorded, however that was.
func (t *Twin) stopDelivering() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.outbox.PutBack()
	t.delivering = false
}

// taken is a delivery in flight, and the clock when it was taken.
type taken struct {
	webhook.Delivery
	at time.Time
}

// take takes the next delivery that is due, or nil. The caller holds the twin.
func (t *Twin) take() *taken {
	now := t.clock.Now()
	d, ok := t.outbox.Take(now)
	if !ok {
		return nil
	}
	return &taken{Delivery: d, at: now}
}

// nextDelivery takes the next delivery that is due. If there is none, or as many
// were sent as may be, it says how things stand instead, in the same hold of the
// twin, so that Settled is true of the moment the last one was looked for.
func (t *Twin) nextDelivery(sent []int64, limit int) (*taken, *Delivered, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return nil, nil, err
	}
	if len(sent) < limit {
		if d := t.take(); d != nil {
			return d, nil, nil
		}
	}
	out := Delivered{Sent: make([]webhook.Delivery, len(sent)), Standing: t.standing()}
	place := make(map[int64]int, len(sent))
	for i, id := range sent {
		place[id] = i
	}
	for _, d := range t.outbox.Deliveries() {
		if i, ok := place[d.ID]; ok {
			out.Sent[i] = d
		}
	}
	return nil, &out, nil
}

// standing is how the deliveries stand. The caller holds the twin.
func (t *Twin) standing() Standing {
	all := t.outbox.Deliveries()
	out := Standing{Seq: int64(t.log.Len())}
	out.Settled, out.NextDue = webhook.Settled(all)
	for _, d := range all {
		switch d.State { //nolint:exhaustive // the others aren't listed
		case webhook.Withheld:
			out.Withheld = append(out.Withheld, d)
		case webhook.Blocked:
			out.Blocked = append(out.Blocked, d)
		}
	}
	return out
}

// send posts a delivery that was taken, not holding the twin, and then records
// what came of it. attempted is false for one that is blocked. An error means
// nothing was recorded, and the delivery is still in flight: stopDelivering puts
// it back.
//
// On a wall clock the consumer has deliveryLimit to answer in, whole: one that
// takes longer is hung up on, which is an attempt. On the others a second isn't
// real, and only the harness ends the wait.
func (t *Twin) send(ctx context.Context, d taken) (attempted bool, err error) {
	limited := ctx
	if t.clock.Mode() == clock.Wall { // it never changes, so it needs no lock
		var cancel context.CancelFunc
		limited, cancel = t.timers.Limit(ctx, deliveryLimit, errNoAnswer)
		defer cancel()
	}
	attempt, err := t.sender.Send(limited, d.Delivery)
	timedOut := errors.Is(err, errNoAnswer)
	blocked := errors.Is(err, webhook.ErrBlocked)
	if err != nil && !blocked && !timedOut {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrDeliveryStopped, err)
		}
		return false, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if blocked {
		t.outbox.Block(d.ID, err.Error())
		t.wake() // no event says so
		return false, nil
	}
	if err := t.healthy(); err != nil {
		return false, err
	}
	if timedOut {
		attempt = hookdomain.TimedOut(d.ID)
	}
	if attempt.Status != hookdomain.StatusTimedOut { // which has its own, scripted or not
		attempt.Duration = int64(t.clock.Now().Sub(d.at) / time.Second)
	}
	if _, err := t.log.Append(eventlog.Draft{Actor: orgdomain.HarnessActor, Payload: attempt}); err != nil {
		return false, fmt.Errorf("record webhook delivery %d: %w", d.ID, t.failure(err))
	}
	return true, nil
}

// Deliveries are the webhook deliveries as API handlers read them. Only use it
// inside Exclusive.
type Deliveries struct{ t *Twin }

// Deliveries is the API's way to the webhook deliveries.
func (t *Twin) Deliveries() Deliveries { return Deliveries{t: t} }

// Of are the deliveries of the webhook with the ID, an App's, a repository's
// or an organisation's own, oldest first, whatever their state. ok is false if
// the twin was made without a payload renderer, and so derives none. The outbox
// isn't in the projection, so a request that reads it can't be verified by its
// read trace.
func (d Deliveries) Of(hook int64) (of []webhook.Delivery, ok bool) {
	if d.t.outbox == nil {
		return nil, false
	}
	if tr := d.t.recording(); tr != nil {
		tr.Incomplete("the request read the webhook deliveries")
	}
	return slices.DeleteFunc(d.t.outbox.Deliveries(), func(x webhook.Delivery) bool { return x.Hook.ID != hook }), true
}

// redeliverable refuses the first draft, by its index, that asks for a
// redelivery there can't be. Only the outbox knows, and as an observer it would
// break the twin by refusing, so it is asked before the append. It answers for
// the hook as it is, so a redelivery can't follow a change of a hook in one
// batch. Without an outbox the domain alone checks. The caller holds the twin.
func (t *Twin) redeliverable(drafts ...eventlog.Draft) (failed int, err error) {
	if t.outbox == nil {
		return -1, nil
	}
	changed := false
	for i, d := range drafts {
		switch d.Payload.(type) {
		case orgdomain.AppWebhookConfigured, orgdomain.AppWebhookChanged,
			orgdomain.RepoWebhookEdited, orgdomain.RepoWebhookDeleted, orgdomain.RepoDeleted,
			orgdomain.OrgWebhookEdited, orgdomain.OrgWebhookDeleted:
			changed = true
		}
		asking, ok := webhook.AskingOf(d.Actor, d.Payload)
		if !ok {
			continue
		}
		if changed {
			return i, fmt.Errorf("%w: %w: append a redelivery apart from the change of a webhook before it", webhook.ErrRedelivery, eventlog.ErrInvalid)
		}
		at := d.At
		if at.IsZero() {
			at = t.clock.Now()
		}
		if err := t.outbox.Redeliverable(context.Background(), asking, at); err != nil {
			return i, err //nolint:wrapcheck // the outbox's refusal, which says what it is of
		}
	}
	return -1, nil
}

// recordedOnly refuses a draft from outside of an event the twin records itself.
func recordedOnly(d eventlog.Draft) error {
	if _, ok := d.Payload.(hookdomain.DeliveryAttempted); ok {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrRecordedOnly, d.Payload.EventType())
	}
	return nil
}
