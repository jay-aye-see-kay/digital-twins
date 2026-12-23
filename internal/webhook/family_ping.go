package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// ping is the ping event: a new webhook hears that it exists.
func ping() Family {
	const again = "whether a webhook whose URL changes, or that is made active again, is pinged isn't documented (open question W9)"
	return Family{Event: "ping", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeAppRegistered: after(func(ctx context.Context, t *Tick, p orgdomain.AppRegistered) error {
			if p.Webhook == nil {
				return nil
			}
			return t.Owe(ctx, Notice{To: Hook(t.Event.Seq)}) // the App's ID
		}),
		orgdomain.TypeAppWebhookConfigured: before(func(ctx context.Context, t *Tick, p orgdomain.AppWebhookConfigured) (After, error) {
			old, err := t.Orgs.AppWebhook(ctx, p.App)
			if err != nil {
				return nil, fmt.Errorf("ping: %w", err)
			}
			if p.URL == nil || *p.URL == old.URL {
				return nil, nil
			}
			return t.pingAgain(p.App, again), nil
		}),
		orgdomain.TypeAppWebhookChanged: before(func(ctx context.Context, t *Tick, p orgdomain.AppWebhookChanged) (After, error) {
			old, err := t.Orgs.AppWebhook(ctx, p.App)
			if err != nil {
				return nil, fmt.Errorf("ping: %w", err)
			}
			if old.Active || p.Active == nil || !*p.Active {
				return nil, nil
			}
			return t.pingAgain(p.App, again), nil
		}),
	}}
}

// pingAgain withholds a ping to an App whose webhook changed.
func (t *Tick) pingAgain(slug, reason string) After {
	return func(ctx context.Context) error {
		a, err := t.Orgs.AppBySlug(ctx, slug)
		if err != nil {
			return fmt.Errorf("ping: %w", err)
		}
		return t.Owe(ctx, Notice{To: Hook(a.ID), Withheld: reason})
	}
}
