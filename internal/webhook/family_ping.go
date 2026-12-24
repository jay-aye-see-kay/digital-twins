package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutOwnWebhook is what the ping of a repository's or an organisation's own
// webhook is about.
type AboutOwnWebhook struct{ Webhook orgproj.OwnWebhook }

// ping is the ping event: a new webhook hears that it exists, and one of a
// repository's or an organisation's own when it is asked for.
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
		orgdomain.TypeRepoWebhookCreated: after(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookCreated) error {
			return t.pingOwn(ctx, t.ownOfRepo(p.Repo, orgdomain.RepoWebhookID(t.Event.Seq)))
		}),
		orgdomain.TypeRepoWebhookPinged: after(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookPinged) error {
			return t.pingOwn(ctx, t.ownOfRepo(p.Repo, p.ID))
		}),
		orgdomain.TypeRepoWebhookEdited: before(func(ctx context.Context, t *Tick, p orgdomain.RepoWebhookEdited) (After, error) {
			return t.pingEdited(ctx, t.ownOfRepo(p.Repo, p.ID), p.Webhook, again)
		}),
		orgdomain.TypeOrgWebhookCreated: after(func(ctx context.Context, t *Tick, p orgdomain.OrgWebhookCreated) error {
			return t.pingOwn(ctx, t.ownOfOrg(p.Org, orgdomain.OrgWebhookID(t.Event.Seq)))
		}),
		orgdomain.TypeOrgWebhookPinged: after(func(ctx context.Context, t *Tick, p orgdomain.OrgWebhookPinged) error {
			return t.pingOwn(ctx, t.ownOfOrg(p.Org, p.ID))
		}),
		orgdomain.TypeOrgWebhookEdited: before(func(ctx context.Context, t *Tick, p orgdomain.OrgWebhookEdited) (After, error) {
			return t.pingEdited(ctx, t.ownOfOrg(p.Org, p.ID), p.Webhook, again)
		}),
	}}
}

// own finds an own webhook, as it is now, and the audience that is it alone.
type own func(ctx context.Context) (Audience, orgproj.OwnWebhook, error)

func (t *Tick) ownOfRepo(repo string, id int64) own {
	return func(ctx context.Context) (Audience, orgproj.OwnWebhook, error) {
		on, err := t.Orgs.RepoID(ctx, repo)
		if err != nil {
			return Audience{}, orgproj.OwnWebhook{}, fmt.Errorf("own webhook: %w", err)
		}
		h, err := t.Orgs.RepoWebhook(ctx, on, id)
		if err != nil {
			return Audience{}, h, fmt.Errorf("own webhook: %w", err)
		}
		return RepoHook(on, id), h, nil
	}
}

func (t *Tick) ownOfOrg(org string, id int64) own {
	return func(ctx context.Context) (Audience, orgproj.OwnWebhook, error) {
		o, err := t.Orgs.Owner(ctx, org)
		if err != nil {
			return Audience{}, orgproj.OwnWebhook{}, fmt.Errorf("own webhook: %w", err)
		}
		h, err := t.Orgs.OrgWebhook(ctx, o.ID, id)
		if err != nil {
			return Audience{}, h, fmt.Errorf("own webhook: %w", err)
		}
		return OrgHook(o.Login, id), h, nil
	}
}

const inactivePing = "whether an inactive webhook is pinged isn't documented (open question W95)"

// pingOwn owes an own webhook a ping, withheld from an inactive one.
func (t *Tick) pingOwn(ctx context.Context, find own) error {
	to, h, err := find(ctx)
	if err != nil {
		return err
	}
	n := Notice{To: to, About: AboutOwnWebhook{Webhook: h}}
	if !h.Active {
		n.Withheld = inactivePing
	}
	return t.Owe(ctx, n)
}

// pingEdited withholds a ping from an own webhook whose URL changes, or that is
// made active again. It runs before the edit.
func (t *Tick) pingEdited(ctx context.Context, find own, is orgdomain.Webhook, again string) (After, error) {
	to, old, err := find(ctx)
	if err != nil {
		return nil, err
	}
	pings := is.IsActive() && (!old.Active || is.URL != old.URL)
	return func(ctx context.Context) error {
		if !pings {
			return nil
		}
		return t.Owe(ctx, Notice{To: to, Withheld: again})
	}, nil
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
