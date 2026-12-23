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
	// Withheld says why the twin can't make it, naming the open question if
	// there is one. The deliveries are then listed and never sent.
	Withheld string
}

// Audience is which Apps a notice goes to: always only ones whose webhook is
// active. Make one with Repository, Owner, Installation or Hook.
type Audience struct {
	repo, installation, hook int64
	owner                    string
	app                      int64
	write                    bool
}

// Repository is every App subscribed to the event, or that gets it
// automatically, with an installation that covers the repository and holds the
// event's permission.
func Repository(id int64) Audience { return Audience{repo: id} }

// Owner is every App that gets the event with an installation on the account,
// whichever repositories it covers: for what is about no repository.
func Owner(login string) Audience { return Audience{owner: login} }

// Only narrows a Repository audience to one App: the one a check belongs to.
func (a Audience) Only(app int64) Audience { a.app = app; return a }

// Writing narrows a Repository audience to installations that hold the event's
// permission at write.
func (a Audience) Writing() Audience { a.write = true; return a }

// Installation is the App of the installation, whatever it subscribed to.
func Installation(id int64) Audience { return Audience{installation: id} }

// Hook is the App itself, about its webhook.
func Hook(app int64) Audience { return Audience{hook: app} }

type recipient struct {
	app          orgproj.HookedApp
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
	to, err := t.recipients(ctx, n.To)
	if err != nil {
		return err
	}
	made := notice{family: t.family}
	for _, r := range to {
		d := draft{withheld: n.Withheld, payload: Payload{
			Event: t.event, Action: n.Action, Seq: t.Event.Seq, At: t.Event.At, Sender: t.Event.Actor,
			App: r.app, Installation: r.installation, Credential: r.credential, Repo: n.To.repo, About: n.About,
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

// recipients are the audience, by App ID.
func (t *Tick) recipients(ctx context.Context, a Audience) ([]recipient, error) {
	apps, err := t.Orgs.HookedApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("webhook audience: %w", err)
	}
	active := map[int64]orgproj.HookedApp{}
	for _, app := range apps {
		if app.Hook.Active {
			active[app.AppID] = app
		}
	}
	var ins []orgproj.Installation
	switch {
	case a.hook != 0:
		app, ok := active[a.hook]
		if !ok {
			return nil, nil
		}
		return []recipient{{app: app, credential: orgproj.Credential{Viewer: orgproj.Viewer(app.Slug + orgdomain.BotSuffix), App: app.Slug}}}, nil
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
		out = append(out, recipient{app: app, installation: &in, credential: c})
	}
	slices.SortStableFunc(out, func(x, y recipient) int { return cmp.Compare(x.app.AppID, y.app.AppID) })
	return out, nil
}

// takes reports whether an installation gets the event, by what it holds.
func (a Audience) takes(event string, in orgproj.Installation) bool {
	if a.app != 0 && a.app != in.AppID || !slices.Contains(in.Events, event) {
		return false
	}
	if !a.write {
		return true
	}
	table := orgdomain.WebhookEvents()
	i := slices.IndexFunc(table, func(e orgdomain.WebhookEvent) bool { return e.Name == event })
	return i >= 0 && orgdomain.LevelRank(in.Permissions[table[i].Permission]) >= orgdomain.LevelRank("write")
}
