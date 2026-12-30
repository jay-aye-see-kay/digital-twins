package twin

import (
	"context"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The outbox's own, by the names the twin's callers know them by.
var (
	ErrDelivering        = outbox.ErrDelivering
	ErrWallClockDelivers = outbox.ErrWallClockDelivers
	ErrHarnessDelivers   = outbox.ErrHarnessDelivers
	ErrWaitTimeout       = outbox.ErrWaitTimeout
	ErrWaitStopped       = outbox.ErrWaitStopped
	ErrNeverSettles      = outbox.ErrNeverSettles
)

// The outbox's own, as above.
type (
	// DeliverOptions say what Deliver sends.
	DeliverOptions = outbox.DeliverOptions
	// Delivered is what Deliver did.
	Delivered = outbox.Delivered
	// Standing is how the deliveries stand.
	Standing = outbox.Standing
)

// Outbox is the webhook deliveries and what sends them, nil if the twin was made
// without a payload renderer.
func (t *Twin) Outbox() *webhook.Outbox { return t.outbox }

// Webhooks lists the deliveries that writes have caused, oldest first
// (internal/webhook), or ErrNoWebhooks if the twin was made without a renderer.
func (t *Twin) Webhooks() ([]webhook.Delivery, error) {
	if t.outbox == nil {
		return nil, ErrNoWebhooks
	}
	return t.outbox.ReadDeliveries() //nolint:wrapcheck // it says what broke
}

// Deliver sends the webhook deliveries that are due (outbox.Outbox.Deliver).
// Never call it inside Exclusive.
func (t *Twin) Deliver(ctx context.Context, opts DeliverOptions) (Delivered, error) {
	if t.outbox == nil {
		return Delivered{}, ErrNoWebhooks
	}
	return t.outbox.Deliver(ctx, opts) //nolint:wrapcheck // it is what this is
}

// KeepDelivering sends the webhook deliveries of a twin on a wall clock as they
// fall due, until ctx ends (outbox.Outbox.KeepDelivering). It is the twin's only
// goroutine, and the caller's to start and to wait for.
func (t *Twin) KeepDelivering(ctx context.Context) error {
	if t.outbox == nil {
		return ErrNoWebhooks
	}
	return t.outbox.KeepDelivering(ctx) //nolint:wrapcheck // it is what this is
}

// Wait returns once every delivery is settled, holding the twin only to look
// (outbox.Outbox.Wait).
func (t *Twin) Wait(ctx context.Context, timeout time.Duration) (Standing, error) {
	if t.outbox == nil {
		return Standing{}, ErrNoWebhooks
	}
	return t.outbox.Wait(ctx, timeout) //nolint:wrapcheck // it is what this is
}

// Deliveries are the webhook deliveries as API handlers read them. Only use it
// inside Exclusive.
type Deliveries struct{ t *Twin }

// Deliveries is the API's way to the webhook deliveries.
func (t *Twin) Deliveries() Deliveries { return Deliveries{t: t} }

// Of are the deliveries of the webhook with the ID, an App's, a repository's
// or an organisation's own, oldest first, whatever their state. ok is false if
// the twin was made without a payload renderer, and so derives none. Which one is being sent now
// isn't in the state, so a request that reads them can't be verified by its
// read trace.
func (d Deliveries) Of(hook int64) (of []webhook.Delivery, ok bool, err error) {
	if d.t.outbox == nil {
		return nil, false, nil
	}
	if tr := d.t.held.Trace(); tr != nil {
		tr.Incomplete("the request read the webhook deliveries")
	}
	of, err = d.t.outbox.DeliveriesTo(hook)
	return of, true, err //nolint:wrapcheck // it says what broke
}
