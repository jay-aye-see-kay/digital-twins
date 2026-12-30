package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/outbox"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

// disturbed are deliveries just derived, each disturbed by what is in force.
func (o *Outbox) disturbed(ctx context.Context, calls []outbox.Call) ([]outbox.Call, error) {
	rules, err := o.rules.Rules(ctx)
	if err != nil {
		return nil, fmt.Errorf("faults of webhook deliveries: %w", err)
	}
	s, err := o.settings.Settings(ctx)
	if err != nil {
		return nil, fmt.Errorf("delay of webhook deliveries: %w", err)
	}
	in := disorder{rules: rules, delay: time.Duration(s.WebhookDelay) * time.Second}
	err = o.state.Joined(func(tx projection.Tx) error {
		for i := range calls {
			if calls[i], err = disturb(tx, calls[i], in); err != nil {
				return err
			}
		}
		return nil
	})
	return calls, err //nolint:wrapcheck // it says what it is
}

// disturb sets when a delivery just derived is due, and what goes wrong with it: it
// is counted against the rules in force, and one fires at most. One that can't be
// made isn't counted, as nothing is sent that could go wrong.
func disturb(tx projection.Tx, c outbox.Call, in disorder) (outbox.Call, error) {
	if c.Reason != "" {
		return c, nil
	}
	c.Due = c.Due.Add(in.delay)
	fired := faultproj.Count(tx, in.rules, func(r faultproj.Rule) bool { return r.MatchesDelivery(detailsOf(c).named()) })
	if fired == nil {
		return c, nil
	}
	rule, err := json.Marshal(fired.Rule)
	if err != nil {
		return c, fmt.Errorf("%w: %w", ErrRule, err)
	}
	c.Fault = &outbox.Fault{ID: fired.ID, Effect: outbox.Effect(fired.Effect), Later: time.Duration(fired.Seconds) * time.Second, Rule: rule}
	return c, nil
}

// Swaps implements outbox.Rules: the next delivery to the same webhook that the rule matches. So
// a rule that names synchronize swaps two of those, whatever comes between.
func (*Outbox) Swaps(reordered, next outbox.Call) bool {
	var rule faultdomain.Rule
	if err := json.Unmarshal(reordered.Fault.Rule, &rule); err != nil {
		panic(fmt.Errorf("%w: the rule of delivery %d: %w", ErrRule, reordered.ID, err)) // disturb wrote it
	}
	return next.To == reordered.To && rule.MatchesDelivery(detailsOf(next).named())
}

// named is what a rule matches the delivery by.
func (d Details) named() faultdomain.Delivery {
	return faultdomain.Delivery{Event: d.Event, Action: d.Action, App: d.AppSlug}
}
