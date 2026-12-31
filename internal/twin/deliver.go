package twin

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// Outbox is the webhook deliveries and what sends them, nil if the twin was made
// without a payload renderer.
func (t *Twin) Outbox() *webhook.Outbox { return t.outbox }

// KeepDelivering sends the webhook deliveries as they fall due while the clock runs, until ctx ends (outbox.Outbox.KeepDelivering). It is the twin's only
// goroutine, and the caller's to start and to wait for.
func (t *Twin) KeepDelivering(ctx context.Context) error {
	if t.outbox == nil {
		return ErrNoWebhooks
	}
	return t.outbox.KeepDelivering(ctx)
}

// Deliveries are the webhook deliveries as API handlers read them. Only use it
// inside Exclusive.
type Deliveries struct{ t *Twin }

// Deliveries is the API's way to the webhook deliveries.
func (t *Twin) Deliveries() Deliveries { return Deliveries{t: t} }

// Of are the deliveries of the webhook with the ID, an App's, a repository's
// or an organisation's own, oldest first, whatever their state. ok is false if
// the twin was made without a payload renderer, and so derives none.
func (d Deliveries) Of(hook int64) (of []webhook.Delivery, ok bool, err error) {
	if d.t.outbox == nil {
		return nil, false, nil
	}
	of, err = d.t.outbox.DeliveriesTo(hook)
	return of, true, err
}
