package webhook

import (
	"context"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
)

// Which deliveries a harness's rules have go wrong
// (docs/webhooks.md#faults-and-disorder). What a rule then does, the outbox does
// (outbox.Fault).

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

// disturb sets when a delivery just derived is due, and what goes wrong with it: it
// is counted against the rules in force, and one fires at most. One that can't be
// made isn't counted, as nothing is sent that could go wrong.
func (o *Outbox) disturb(c outbox.Call, in disorder) outbox.Call {
	if c.Reason != "" {
		return c
	}
	c.Due = c.Due.Add(in.delay)
	d := detailsOf(c)
	fired := o.hits.Count(in.rules, func(r faultproj.Rule) bool { return r.MatchesDelivery(d.named()) })
	if fired == nil {
		return c
	}
	rule := *fired
	c.Fault = &outbox.Fault{
		ID: rule.ID, Effect: outbox.Effect(rule.Effect), Later: time.Duration(rule.Seconds) * time.Second,
		// The next delivery to the same webhook that the rule matches: so a rule that
		// names synchronize swaps two of those, whatever comes between.
		Swaps: func(next outbox.Call) bool {
			n := detailsOf(next)
			return n.Hook.ID == d.Hook.ID && rule.MatchesDelivery(n.named())
		},
	}
	return c
}

// named is what a rule matches the delivery by.
func (d Details) named() faultdomain.Delivery {
	return faultdomain.Delivery{Event: d.Event, Action: d.Action, App: d.AppSlug}
}

// FaultHits is what a webhook rule has done, by its ID.
func (o *Outbox) FaultHits(rule int64) faultproj.Hits { return o.hits[rule] }
