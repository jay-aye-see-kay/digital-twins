package webhook

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Tick is one event as its rules see it.
type Tick struct {
	Event eventlog.Event
	World

	renderer Renderer
	// hear, if not nil, is told of each notice in place of its audience (Stream).
	hear func(ctx context.Context, a Announced) error
	// family is the running rule's place in the catalogue, and event its
	// webhook event.
	family  int
	event   string
	notices []notice
}

// Notice is one webhook event: an action, to whom, and what it is about.
type Notice struct {
	// Action is the payload's action, empty for an event without one, or for a
	// withheld one the twin can't name.
	Action string
	To     Audience
	// About is what the family's renderer needs beyond the World, in a type of
	// the family's: IDs of what to read, and values read before the event.
	About any
	// Sender is who did it, where that isn't the event's actor.
	Sender string
	// Withheld says why the twin can't make it, naming the open question if
	// there is one. The deliveries are then listed and never sent.
	Withheld string
}

// Audience is which webhooks a notice goes to: always only active ones, but for
// RepoHook and OrgHook. Make one with Repository, Owner, Installation, Hook,
// RepoHook or OrgHook.
type Audience struct {
	repo, installation, hook int64
	// own narrows repo or owner to its own webhook with this ID.
	own   int64
	owner string
	// orgs narrows repo to its organisation's own webhooks.
	orgs bool
	// apps narrows repo to Apps.
	apps bool
	// beside is the repository that a notice to an owner is about.
	beside int64
	app    int64
	write  bool
}

// Repository is every App subscribed to the event, or that gets it
// automatically, with an installation that isn't suspended, covers the
// repository and holds the event's permission, then each of the repository's own webhooks that is
// subscribed to it, and then each of its organisation's.
func Repository(id int64) Audience { return Audience{repo: id} }

// Owner is every App that gets the event with an installation on the account,
// whichever repositories it covers, and then each of the organisation's own
// webhooks that is subscribed to it: for what is about no repository.
func Owner(login string) Audience { return Audience{owner: login} }

// Beside puts a repository in the payloads of an Owner audience: the event is
// the organisation's, and names one. An installation that doesn't cover it has
// its delivery withheld.
func (a Audience) Beside(repo int64) Audience { a.beside = repo; return a }

// Only narrows a Repository audience to one App: the one a check belongs to. No
// webhook of the repository's or the organisation's own is told (documented: those "only receive
// payloads for the created and completed event types").
func (a Audience) Only(app int64) Audience { a.app = app; return a }

// Writing narrows a Repository audience to installations that hold the event's
// permission at write, and so to Apps, as Only does.
func (a Audience) Writing() Audience { a.write = true; return a }

// Apps narrows a Repository audience to Apps: for what no repository's or
// organisation's own webhook can subscribe to (orgdomain.WebhookEvent's AppsOnly).
func (a Audience) Apps() Audience { a.apps = true; return a }

// OrgHooks narrows a Repository audience to the own webhooks of the organisation it
// is in: for what "GitHub Apps and repository webhooks will not receive".
func (a Audience) OrgHooks() Audience { a.orgs = true; return a }

// Installation is the App of the installation, whatever it subscribed to.
func Installation(id int64) Audience { return Audience{installation: id} }

// Hook is the App itself, about its webhook.
func Hook(app int64) Audience { return Audience{hook: app} }

// RepoHook is one of the repository's own webhooks, about itself, active or not:
// the rule withholds what an inactive one gets.
func RepoHook(repo, id int64) Audience { return Audience{repo: repo, own: id} }

// OrgHook is likewise one of the organisation's own.
func OrgHook(org string, id int64) Audience { return Audience{owner: org, own: id} }

type recipient struct {
	Recipient
	installation *orgproj.Installation
	credential   orgproj.Credential
}

// notice is a Notice with its deliveries, not numbered yet.
type notice struct {
	family     int
	deliveries []draft
}

// draft is a delivery before it has its ID, GUID and request.
type draft struct {
	payload  Payload
	body     []byte
	withheld string
}

// Owe owes the notice to its audience as the world is now, rendering each
// payload now: call it before the event is applied for what the event removes,
// and after for everything else.
func (t *Tick) Owe(ctx context.Context, n Notice) error {
	if t.hear != nil && n.To.own != 0 {
		return nil // one webhook's own business, and no news
	}
	if t.hear != nil {
		return t.hear(ctx, Announced{Notice: n, Event: t.event, Cause: t.Event, Repo: cmp.Or(n.To.repo, n.To.beside)})
	}
	to, err := t.recipients(ctx, n.To)
	if err != nil {
		return err
	}
	made := notice{family: t.family}
	for _, r := range to {
		withheld, err := t.unseen(ctx, n, r)
		if err != nil {
			return err
		}
		d := draft{withheld: withheld, payload: Payload{
			Event: t.event, Action: n.Action, Seq: t.Event.Seq, At: t.Event.At, Sender: cmp.Or(n.Sender, t.Event.Actor),
			To: r.Recipient, Installation: r.installation, Credential: r.credential, Repo: cmp.Or(n.To.repo, n.To.beside), Org: n.To.owner, About: n.About,
		}}
		if d.withheld == "" {
			body, withheld, err := t.renderer.Render(ctx, t.World, d.payload)
			if err != nil {
				return fmt.Errorf("render %s %s: %w", t.event, n.Action, err)
			}
			if d.withheld = withheld; withheld == "" {
				// One way to write JSON, as REST's answers have it: compact, and
				// nothing escaped that needn't be.
				if err := body.Format(); err != nil {
					return fmt.Errorf("render %s %s: %w", t.event, n.Action, err)
				}
				d.body = body
			}
		}
		made.deliveries = append(made.deliveries, d)
	}
	t.notices = append(t.notices, made)
	return nil
}

// unseen is why the notice is withheld from the recipient: its own reason, that
// its installation is suspended, or that it names a repository the installation
// doesn't cover.
func (t *Tick) unseen(ctx context.Context, n Notice, r recipient) (string, error) {
	// Only a notice about the installation itself comes here suspended (takes).
	if n.Withheld == "" && r.installation != nil && r.installation.Suspension != nil && n.Action != actionSuspend {
		return "whether an App hears of its installation while that is suspended isn't documented (open question W163)", nil
	}
	if n.Withheld != "" || n.To.beside == 0 || r.installation == nil {
		return n.Withheld, nil
	}
	covered, err := t.Orgs.InstalledRepos(ctx, r.installation.ID)
	if err != nil {
		return "", fmt.Errorf("webhook audience: %w", err)
	}
	if slices.ContainsFunc(covered, func(o orgproj.InstalledRepo) bool { return o.ID == n.To.beside }) {
		return "", nil
	}
	return "whether an installation that doesn't cover the repository hears of a team there isn't documented (open question W150)", nil
}

// recipients are the audience: Apps by ID, then the repository's own webhooks by
// ID, then its organisation's by theirs. Each own webhook's payload is read as its
// owner (open question W90).
func (t *Tick) recipients(ctx context.Context, a Audience) ([]recipient, error) {
	var out []recipient
	if a.own == 0 && !a.orgs {
		var err error
		if out, err = t.appRecipients(ctx, a); err != nil || a.app != 0 || a.write || a.apps {
			return out, err
		}
	}
	hooks, err := t.ownWebhooks(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("webhook audience: %w", err)
	}
	for _, h := range hooks {
		if !a.has(t.event, h) {
			continue
		}
		c, err := t.ownerCredential(ctx, h)
		if err != nil {
			return nil, fmt.Errorf("webhook audience: %w", err)
		}
		out = append(out, recipient{RepoID: h.RepoID, OrgID: h.OrgID, Hook: h.Webhook, credential: c})
	}
	return out, nil
}

// ownWebhooks are those of the audience's repository and organisation, whatever
// they are subscribed to.
func (t *Tick) ownWebhooks(ctx context.Context, a Audience) ([]orgproj.OwnWebhook, error) {
	var own, orgs []orgproj.OwnWebhook
	var err error
	if a.repo != 0 && !a.orgs {
		if own, err = t.Orgs.RepoWebhooks(ctx, a.repo); err != nil {
			return nil, err //nolint:wrapcheck // recipients wraps it
		}
	}
	switch {
	case a.repo != 0:
		orgs, err = t.Orgs.OrgWebhooksOver(ctx, a.repo)
	case a.owner != "":
		orgs, err = t.Orgs.OrgWebhooksOf(ctx, a.owner)
	}
	return slices.Concat(own, orgs), err
}

// has reports whether an own webhook is in the audience of the event.
func (a Audience) has(event string, h orgproj.OwnWebhook) bool {
	if a.own != 0 {
		return h.ID == a.own
	}
	return h.Active && Subscribed(h, event)
}

// Subscribed reports whether an own webhook is subscribed to the event, active or
// not.
func Subscribed(h orgproj.OwnWebhook, event string) bool {
	return slices.Contains(h.Events, event) || slices.Contains(h.Events, orgdomain.AnyWebhookEvent)
}

func (t *Tick) ownerCredential(ctx context.Context, h orgproj.OwnWebhook) (orgproj.Credential, error) {
	if h.OrgID != 0 {
		return t.Orgs.OrgOwnerCredential(ctx, h.OrgID) //nolint:wrapcheck // recipients wraps it
	}
	return t.Orgs.RepoOwnerCredential(ctx, h.RepoID) //nolint:wrapcheck // recipients wraps it
}

// appRecipients are the Apps of the audience, by ID.
func (t *Tick) appRecipients(ctx context.Context, a Audience) ([]recipient, error) {
	apps, err := t.Orgs.HookedApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("webhook audience: %w", err)
	}
	active := map[int64]Recipient{}
	for _, app := range apps {
		if app.Hook.Active {
			active[app.AppID] = Recipient{AppID: app.AppID, AppSlug: app.Slug, Hook: app.Hook}
		}
	}
	var ins []orgproj.Installation
	switch {
	case a.hook != 0:
		app, ok := active[a.hook]
		if !ok {
			return nil, nil
		}
		return []recipient{{Recipient: app, credential: orgproj.Credential{Viewer: orgproj.Viewer(app.AppSlug + orgdomain.BotSuffix), App: app.AppSlug}}}, nil
	case a.installation != 0:
		in, err := t.Orgs.InstallationByID(ctx, a.installation)
		if err != nil {
			return nil, fmt.Errorf("webhook audience: %w", err)
		}
		ins = []orgproj.Installation{in}
	case a.repo != 0:
		if ins, err = t.Orgs.InstallationsOver(ctx, a.repo); err != nil {
			return nil, fmt.Errorf("webhook audience: %w", err)
		}
		ins = slices.DeleteFunc(ins, func(in orgproj.Installation) bool { return !a.takes(t.event, in) })
	case a.owner != "":
		if ins, err = t.Orgs.OrgInstallations(ctx, a.owner); err != nil {
			return nil, fmt.Errorf("webhook audience: %w", err)
		}
		ins = slices.DeleteFunc(ins, func(in orgproj.Installation) bool { return !a.takes(t.event, in) })
	default:
		return nil, fmt.Errorf("%w: a notice of %s has no audience", ErrRule, t.event)
	}
	var out []recipient
	for _, in := range ins {
		app, ok := active[in.AppID]
		if !ok {
			continue
		}
		c, err := t.Orgs.InstallationCredential(ctx, in.ID)
		if err != nil {
			return nil, fmt.Errorf("webhook audience: %w", err)
		}
		out = append(out, recipient{Recipient: app, installation: &in, credential: c})
	}
	slices.SortStableFunc(out, func(x, y recipient) int { return cmp.Compare(x.AppID, y.AppID) })
	return out, nil
}

// takes reports whether an installation gets the event, by what it holds. A
// suspended one gets none: "the app's access to the GitHub API or webhook events
// is blocked for that account" (GitHub's description of apps/suspend-installation).
func (a Audience) takes(event string, in orgproj.Installation) bool {
	if in.Suspension != nil || a.app != 0 && a.app != in.AppID || !slices.Contains(in.Events, event) {
		return false
	}
	if !a.write {
		return true
	}
	table := orgdomain.WebhookEvents()
	i := slices.IndexFunc(table, func(e orgdomain.WebhookEvent) bool { return e.Name == event })
	return i >= 0 && orgdomain.LevelRank(in.Permissions[table[i].Permission]) >= orgdomain.LevelRank("write")
}
