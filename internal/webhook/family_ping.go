package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutRepoWebhook is what the ping of a repository's own webhook is about.
type AboutRepoWebhook struct{ Webhook orgproj.RepoWebhook }

// ping is the ping event: a new webhook hears that it exists, and one of a
// repository's own when it is asked for.
func ping() Family {
	const inactive = "whether an inactive webhook is pinged isn't documented (open question W95)"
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
		orgdomain.TypeRepoWebhookCreated: after(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookCreated) error {
			return t.pingRepo(ctx, p.Repo, orgdomain.RepoWebhookID(t.Event.Seq), inactive)
		}),
		orgdomain.TypeRepoWebhookPinged: after(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookPinged) error {
			return t.pingRepo(ctx, p.Repo, p.ID, inactive)
		}),
		orgdomain.TypeRepoWebhookEdited: before(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookEdited) (After, error) {
			repo, old, err := t.repoWebhook(ctx, p.Repo, p.ID)
			if err != nil {
				return nil, err
			}
			if !p.Webhook.IsActive() || old.Active && p.Webhook.URL == old.URL {
				return nil, nil
			}
			return func(ctx context.Context) error {
				return t.Owe(ctx, Notice{To: RepoHook(repo, p.ID), Withheld: again})
			}, nil
		}),
	}}
}

// pingRepo owes a repository's own webhook a ping, withheld from an inactive one.
func (t *Tick) pingRepo(ctx context.Context, repo string, id int64, inactive string) error {
	on, h, err := t.repoWebhook(ctx, repo, id)
	if err != nil {
		return err
	}
	n := Notice{To: RepoHook(on, id), About: AboutRepoWebhook{Webhook: h}}
	if !h.Active {
		n.Withheld = inactive
	}
	return t.Owe(ctx, n)
}

// repoWebhook is a repository's own webhook, with the repository's ID.
func (t *Tick) repoWebhook(ctx context.Context, repo string, id int64) (int64, orgproj.RepoWebhook, error) {
	on, err := t.Orgs.RepoID(ctx, repo)
	if err != nil {
		return 0, orgproj.RepoWebhook{}, fmt.Errorf("ping: %w", err)
	}
	h, err := t.Orgs.RepoWebhook(ctx, on, id)
	if err != nil {
		return 0, h, fmt.Errorf("ping: %w", err)
	}
	return on, h, nil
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
