package webhook

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// kept is how long GitHub lists a delivery and lets it be redelivered.
const kept = 3 * 24 * time.Hour

// Recent reports whether a delivery is from the past 3 days: by when it was
// attempted, or for one that wasn't, when it was due.
func (d Delivery) Recent(now time.Time) bool {
	at := d.Due
	if d.Attempt != nil {
		at = d.Attempt.At
	}
	return !now.After(at.Add(kept))
}

// Redeliverable refuses, as of now, what actor can't have sent again: a delivery
// that there isn't or that isn't its App's, and what no document says GitHub
// does (ErrUndocumented). Ask before appending a RedeliveryRequested: the outbox
// can't refuse one that is being recorded without breaking the twin.
func (o *Outbox) Redeliverable(ctx context.Context, actor string, id int64, now time.Time) error {
	d, err := o.redeliverable(actor, id)
	if err != nil {
		return err
	}
	if !d.Recent(now) {
		return undocumented(id, "it is over 3 days old (open question W10)")
	}
	same, err := o.sameHook(ctx, *d)
	if err != nil {
		return err
	}
	if !same {
		return undocumented(id, "the App's webhook has changed since, or is inactive (open question W10)")
	}
	return nil
}

// redeliverable is the delivery, if it is the actor's App's and was sent, or
// would have been before the load. It depends on nothing that changes with time
// or with the hook, so a log that was once admitted always loads.
func (o *Outbox) redeliverable(actor string, id int64) (*Delivery, error) {
	d := o.find(id)
	if d == nil {
		return nil, fmt.Errorf("%w: there is no delivery %d: %w", ErrRedelivery, id, eventlog.ErrReference)
	}
	if d.State == Dropped {
		return nil, fmt.Errorf("%w: GitHub has no delivery %d, as fault rule %d dropped it: %w", ErrRedelivery, id, d.Fault.ID, eventlog.ErrReference)
	}
	if !strings.EqualFold(actor, d.AppSlug+orgdomain.BotSuffix) {
		return nil, fmt.Errorf("%w: delivery %d is %s's, not %s's: %w", ErrRedelivery, id, d.AppSlug, actor, eventlog.ErrNotAllowed)
	}
	switch {
	case d.State == Attempted, d.State == Past && d.Reason == "":
		return d, nil
	case d.Reason != "":
		return nil, undocumented(id, "it is "+string(d.State)+": "+d.Reason)
	}
	return nil, undocumented(id, "it is "+string(d.State)+", so it hasn't been sent yet (open question W39)")
}

func undocumented(id int64, why string) error {
	return fmt.Errorf("%w: %w for delivery %d: %s: %w", ErrRedelivery, ErrUndocumented, id, why, eventlog.ErrInvalid)
}

// sameHook reports whether the App's webhook is active and would be sent the
// same request at the same URL: its secret, which a delivery doesn't keep, shows
// in the signatures.
func (o *Outbox) sameHook(ctx context.Context, d Delivery) (bool, error) {
	h, err := o.world.Orgs.AppWebhook(ctx, d.AppSlug)
	if err != nil {
		return false, fmt.Errorf("redelivery: %w", err)
	}
	app := orgproj.HookedApp{AppID: d.App, Slug: d.AppSlug, Hook: h}
	return h.Active && hookConfig(h) == d.Hook && slices.Equal(requestHeaders(app, d.Event, d.GUID, d.Body), d.Headers), nil
}

// redeliver makes the delivery an App asked for: the one it names, with an ID
// and a due time of its own, and the same GUID and request. What went wrong with
// that one doesn't with this one, but a fault rule may fire again.
func (o *Outbox) redeliver(ev eventlog.Event, p hookdomain.RedeliveryRequested) error {
	d, err := o.redeliverable(ev.Actor, p.Delivery)
	if err != nil {
		return fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	again := *d
	again.ID, again.Seq, again.RedeliveryOf = ids.Child(ev.Seq, 1), ev.Seq, d.ID
	again.Due, again.State, again.Reason, again.Attempt = ev.At, Owed, "", nil
	again.Fault, again.DuplicateOf = nil, 0
	if o.loading {
		again.State = Past
	}
	return o.pinned(ev, func(ctx context.Context) error {
		in, err := o.disorder(ctx)
		if err != nil {
			return err
		}
		o.deliveries = o.put(o.deliveries, again, in)
		return nil
	})
}
