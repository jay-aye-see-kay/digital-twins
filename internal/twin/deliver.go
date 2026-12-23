package twin

import (
	"context"
	"errors"
	"fmt"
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
	ErrWallClockDelivers = errors.New("not implemented: webhook deliveries on a wall clock, which the twin is to send by itself; use a manual or step clock")
	// ErrDeliveryStopped means the context Deliver was given ended. It wraps the
	// cause.
	ErrDeliveryStopped = errors.New("webhook deliveries were stopped; one that was in flight is owed again")
	// ErrRecordedOnly means an event was appended that only the twin records.
	ErrRecordedOnly = errors.New("only the twin records this event, as it sends a webhook delivery")
)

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
	if err := t.startDelivering(opts.FromSequence); err != nil {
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

func (t *Twin) startDelivering(from int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch {
	case t.outbox == nil:
		return ErrNoWebhooks
	case t.clock.Mode() == clock.Wall:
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

// nextDelivery takes the next delivery that is due. If there is none, or as many
// were sent as may be, it says how things stand instead, in the same hold of the
// twin, so that Settled is true of the moment the last one was looked for.
func (t *Twin) nextDelivery(sent []int64, limit int) (*taken, *Delivered, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.healthy(); err != nil {
		return nil, nil, err
	}
	if now := t.clock.Now(); len(sent) < limit {
		if d, ok := t.outbox.Take(now); ok {
			return &taken{Delivery: d, at: now}, nil, nil
		}
	}
	all := t.outbox.Deliveries()
	out := Delivered{Sent: make([]webhook.Delivery, len(sent)), Seq: int64(t.log.Len())}
	out.Settled, out.NextDue = webhook.Settled(all)
	place := make(map[int64]int, len(sent))
	for i, id := range sent {
		place[id] = i
	}
	for _, d := range all {
		switch d.State { //nolint:exhaustive // the others aren't listed
		case webhook.Attempted:
			if i, ok := place[d.ID]; ok {
				out.Sent[i] = d
			}
		case webhook.Withheld:
			out.Withheld = append(out.Withheld, d)
		case webhook.Blocked:
			out.Blocked = append(out.Blocked, d)
		}
	}
	return nil, &out, nil
}

// send posts a delivery that was taken, not holding the twin, and then records
// what came of it. attempted is false for one that is blocked. An error means
// nothing was recorded, and the delivery is still in flight: stopDelivering puts
// it back.
func (t *Twin) send(ctx context.Context, d taken) (attempted bool, err error) {
	attempt, err := t.sender.Send(ctx, d.Delivery)
	blocked := errors.Is(err, webhook.ErrBlocked)
	if err != nil && !blocked {
		if ctx.Err() != nil {
			err = fmt.Errorf("%w: %w", ErrDeliveryStopped, err)
		}
		return false, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if blocked {
		t.outbox.Block(d.ID, err.Error())
		return false, nil
	}
	if err := t.healthy(); err != nil {
		return false, err
	}
	attempt.Duration = int64(t.clock.Now().Sub(d.at) / time.Second)
	if _, err := t.log.Append(eventlog.Draft{Actor: orgdomain.HarnessActor, Payload: attempt}); err != nil {
		return false, fmt.Errorf("record webhook delivery %d: %w", d.ID, t.failure(err))
	}
	return true, nil
}

// recordedOnly refuses a draft from outside of an event the twin records itself.
func recordedOnly(d eventlog.Draft) error {
	if _, ok := d.Payload.(hookdomain.DeliveryAttempted); ok {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrRecordedOnly, d.Payload.EventType())
	}
	return nil
}
