package webhook

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// What a harness has go wrong with deliveries
// (docs/webhooks.md#faults-and-disorder). All of it is settled in the tick that
// derives a delivery, but for whether a reordered one still has another to wait
// for, so it is a function of the log.

// named is what a rule matches the delivery by.
func (d Delivery) named() faultdomain.Delivery {
	return faultdomain.Delivery{Event: d.Event, Action: d.Action, App: d.AppSlug}
}

// has reports whether a fault rule does this to the delivery.
func (d Delivery) has(e faultdomain.Effect) bool { return d.Fault != nil && d.Fault.Effect == e }

// disorder is what is in force in a tick: the fault rules, oldest first, and the
// consistency setting webhook_delay.
type disorder struct {
	rules []faultproj.Rule
	delay time.Duration
}

// disorder reads it. The caller has pinned the projection.
func (o *Outbox) disorder(ctx context.Context) (disorder, error) {
	rules, err := o.rules.Rules(ctx)
	if err != nil {
		return disorder{}, fmt.Errorf("faults of webhook deliveries: %w", err)
	}
	s, err := o.settings.Settings(ctx)
	if err != nil {
		return disorder{}, fmt.Errorf("delay of webhook deliveries: %w", err)
	}
	return disorder{rules: rules, delay: time.Duration(s.WebhookDelay) * time.Second}, nil
}

// put adds a delivery just derived, counted against the rules in force and with
// what the one that fires does to it. A duplicate comes right after it, with the
// next ID, and isn't counted: a rule that repeats everything would never end. Nor
// is a delivery that can't be made, as nothing is sent that could go wrong.
func (o *Outbox) put(to []Delivery, d Delivery, in disorder) []Delivery {
	if d.Reason != "" {
		return append(to, d)
	}
	d.Due = d.Due.Add(in.delay)
	d.Fault = o.hits.Count(in.rules, func(r faultproj.Rule) bool { return r.MatchesDelivery(d.named()) })
	if d.Fault == nil {
		return append(to, d)
	}
	switch d.Fault.Effect { //nolint:exhaustive // the others take effect as it is sent (turnOf, Sender.Send)
	case faultdomain.Drop:
		d.State = Dropped
	case faultdomain.Delay:
		d.Due = d.Due.Add(time.Duration(d.Fault.Seconds) * time.Second)
	case faultdomain.Duplicate:
		again := d
		again.ID, again.DuplicateOf, again.Fault = d.ID+1, d.ID, nil
		return append(to, d, again)
	}
	return append(to, d)
}

// FaultHits is what a webhook rule has done, by its ID.
func (o *Outbox) FaultHits(rule int64) faultproj.Hits { return o.hits[rule] }

// turn is a delivery's place among those that are due.
type turn int

const (
	// released is a reordered one whose next has gone: it is sent at once.
	released turn = iota
	// ordinary is by due time, then ID.
	ordinary
	// alone is a reordered one with no next: it is sent when nothing else is due.
	alone
	// held is a reordered one whose next is still owed. It waits for that one,
	// however long, so it is due no sooner.
	held
)

// turnOf is the turn of the i-th of all the deliveries, in the order of their
// IDs. A reordered one's next is the next delivery to the same webhook that its rule
// matches and that is sent at all: so a rule that names synchronize swaps two of
// those, whatever comes between. If that one is reordered too, it waits in its
// turn, so several in a row come backwards.
func turnOf(all []Delivery, i int) turn {
	d := all[i]
	if !d.has(faultdomain.Reorder) {
		return ordinary
	}
	for _, next := range all[i+1:] {
		switch {
		case next.Hook.ID != d.Hook.ID, !d.Fault.MatchesDelivery(next.named()), next.State == Dropped, next.State == Withheld, next.State == Past && next.Reason != "":
			continue
		case next.State == Owed:
			return held
		}
		return released
	}
	return alone
}
