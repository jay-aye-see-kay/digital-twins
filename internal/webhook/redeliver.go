package webhook

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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

// Asking is someone asking for a delivery to be sent again: an App, by its bot,
// or whoever administers a repository or owns an organisation, for one of its own
// webhooks.
type Asking struct {
	delivery int64
	bot      string // of an App's webhook
	webhook  int64  // the ID of a repository's or an organisation's own, 0 for an App's
}

// AskingOf is what an event by actor asks for; ok is false for one that asks for
// no redelivery.
func AskingOf(actor string, p eventlog.Payload) (a Asking, ok bool) {
	switch p := p.(type) {
	case hookdomain.RedeliveryRequested:
		return Asking{delivery: p.Delivery, bot: actor}, true
	case orgdomain.RepoWebhookRedeliveryRequested:
		return Asking{delivery: p.Delivery, webhook: p.ID}, true
	case orgdomain.OrgWebhookRedeliveryRequested:
		return Asking{delivery: p.Delivery, webhook: p.ID}, true
	}
	return Asking{}, false
}

// Redeliverable refuses, as of now, what can't be sent again: a delivery that
// there isn't or that isn't of the webhook asked about, and what no document says
// GitHub does (ErrUndocumented). Ask before appending the event: the outbox can't
// refuse one that is being recorded without breaking the twin.
func (o *Outbox) Redeliverable(ctx context.Context, a Asking, now time.Time) error {
	id := a.delivery
	d, err := o.redeliverable(a)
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
		return undocumented(id, "its webhook has changed since, or is inactive (open question W10)")
	}
	if d.Installation == 0 {
		return nil
	}
	in, err := o.world.Orgs.InstallationByID(ctx, d.Installation)
	switch {
	case errors.Is(err, orgproj.ErrNotFound): // uninstalled since
		return nil
	case err != nil:
		return fmt.Errorf("redelivery: %w", err)
	case in.Suspension != nil:
		return undocumented(id, "its installation is suspended (open question W164)")
	}
	return nil
}

// redeliverable is the delivery, if it is of the webhook asked about and was
// sent, or would have been before the load. It depends on nothing that changes with time
// or with the hook, so a log that was once admitted always loads.
func (o *Outbox) redeliverable(a Asking) (*Delivery, error) {
	id := a.delivery
	c, ok, err := o.Find(id)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says which delivery
	}
	if !ok {
		return nil, fmt.Errorf("%w: there is no delivery %d: %w", ErrRedelivery, id, eventlog.ErrReference)
	}
	d := DeliveryOf(c)
	if d.State == Dropped {
		return nil, fmt.Errorf("%w: GitHub has no delivery %d, as fault rule %d dropped it: %w", ErrRedelivery, id, d.Fault.ID, eventlog.ErrReference)
	}
	switch {
	case a.webhook != 0 && d.Hook.ID != a.webhook:
		return nil, fmt.Errorf("%w: webhook %d has no delivery %d: %w", ErrRedelivery, a.webhook, id, eventlog.ErrReference)
	case a.webhook == 0 && d.App == 0:
		return nil, fmt.Errorf("%w: delivery %d is a repository's or an organisation's webhook's, not %s's: %w", ErrRedelivery, id, a.bot, eventlog.ErrNotAllowed)
	case a.webhook == 0 && !strings.EqualFold(a.bot, d.AppSlug+orgdomain.BotSuffix):
		return nil, fmt.Errorf("%w: delivery %d is %s's, not %s's: %w", ErrRedelivery, id, d.AppSlug, a.bot, eventlog.ErrNotAllowed)
	case d.State == Attempted, d.State == Past && d.Reason == "":
		return &d, nil
	case d.Reason != "":
		return nil, undocumented(id, "it is "+string(d.State)+": "+d.Reason)
	}
	return nil, undocumented(id, "it is "+string(d.State)+", so it hasn't been sent yet (open question W39)")
}

func undocumented(id int64, why string) error {
	return fmt.Errorf("%w: %w for delivery %d: %s: %w", ErrRedelivery, ErrUndocumented, id, why, eventlog.ErrInvalid)
}

// sameHook reports whether the delivery's webhook is active and would be sent the
// same request at the same URL: its secret, which a delivery doesn't keep, shows
// in the signatures.
func (o *Outbox) sameHook(ctx context.Context, d Delivery) (bool, error) {
	hook, err := o.hookOf(ctx, d)
	if errors.Is(err, orgproj.ErrNotFound) {
		return false, fmt.Errorf("%w: webhook %d is gone: %w", ErrRedelivery, d.Hook.ID, eventlog.ErrReference)
	}
	if err != nil {
		return false, fmt.Errorf("redelivery: %w", err)
	}
	to := Recipient{AppID: d.App, AppSlug: d.AppSlug, RepoID: d.HookRepo, OrgID: d.HookOrg, Hook: hook}
	return to.Hook.Active && hookConfig(to.Hook) == d.Hook && slices.Equal(requestHeaders(to, d.Event, d.GUID, d.Body), d.Headers), nil
}

// hookOf is the webhook a delivery went to, as it is now.
func (o *Outbox) hookOf(ctx context.Context, d Delivery) (orgproj.Webhook, error) {
	var h orgproj.OwnWebhook
	var err error
	switch {
	case d.HookRepo != 0:
		h, err = o.world.Orgs.RepoWebhook(ctx, d.HookRepo, d.Hook.ID)
	case d.HookOrg != 0:
		h, err = o.world.Orgs.OrgWebhook(ctx, d.HookOrg, d.Hook.ID)
	default:
		return o.world.Orgs.AppWebhook(ctx, d.AppSlug) //nolint:wrapcheck // sameHook wraps it
	}
	return h.Webhook, err //nolint:wrapcheck // sameHook wraps it
}

// redeliver is the delivery that was asked for: the one it names, with an ID and a
// due time of its own, and the same GUID and request. What went wrong with that one
// doesn't with this one, but a fault rule may fire again.
func (o *Outbox) redeliver(ev eventlog.Event, a Asking) ([]outbox.Call, error) {
	d, err := o.redeliverable(a)
	if err != nil {
		return nil, fmt.Errorf("event %d (%s): %w", ev.Seq, ev.Type(), err)
	}
	about := d.Details
	about.RedeliveryOf = d.ID
	again := outbox.Call{URL: d.URL, InsecureSSL: d.InsecureSSL, Headers: d.Headers, Body: d.Body, Due: ev.At, About: about}
	err = o.pass.pinned(ev, func(ctx context.Context) error {
		in, err := o.disorder(ctx)
		if err != nil {
			return err
		}
		again = o.disturb(again, in)
		return nil
	})
	return []outbox.Call{again}, err
}
