package twin

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	// WaitOptions say what Wait waits for.
	WaitOptions = outbox.WaitOptions
	// Waited is how things stood as Wait ended.
	Waited = outbox.Waited
)

// Outbox is the webhook deliveries and what sends them, nil if the twin was made
// without a payload renderer.
func (t *Twin) Outbox() *webhook.Outbox { return t.outbox }

// Webhooks lists the deliveries the log has caused, oldest first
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

// Wait returns once a condition holds, holding the twin only to look
// (outbox.Outbox.Wait).
func (t *Twin) Wait(ctx context.Context, opts WaitOptions) (Waited, error) {
	if t.outbox == nil {
		return Waited{}, ErrNoWebhooks
	}
	return t.outbox.Wait(ctx, opts) //nolint:wrapcheck // it is what this is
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
	if tr := d.t.held.Trace(); tr != nil {
		tr.Incomplete("the request read the webhook deliveries")
	}
	return slices.DeleteFunc(d.t.outbox.Deliveries(), func(x webhook.Delivery) bool { return x.Hook.ID != hook }), true
}

// redeliverable refuses the first draft, by its index, that asks for a
// redelivery there can't be. Only the outbox knows, and as an observer it would
// break the twin by refusing, so it is asked before the append. It answers for
// the hook as it is, so a redelivery can't follow a change of a hook in one
// batch. Without an outbox the domain alone checks. The caller holds the twin: it is
// the engine (engine.Config.Admit).
func (t *Twin) redeliverable(drafts []eventlog.Draft) (failed int, err error) {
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
