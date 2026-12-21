package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// GitHub Actions is a built-in App (card 146, docs/domain-checks.md
// "Identifiers"): every world has it without a registration event, as
// GitHub has it in every account. Its slug, ID and owner are believed, from
// GitHub's public App of that slug (GET /apps/github-actions), not captured
// (card 147). Its bot acts only through the seed and the control plane: no
// token can be issued for it and it can't be installed, so no API request
// acts as GitHub Actions.
const (
	// ActionsApp is the built-in App's slug.
	ActionsApp = "github-actions"
	// ActionsAppID is its database ID, which its bot shares (as every
	// App's bot does in the twin; GitHub's github-actions[bot] account has
	// an ID of its own, believed 41898282, which the twin doesn't model).
	ActionsAppID int64 = 15368
	// ActionsBot is its bot's login, the actor of what Actions does.
	ActionsBot = ActionsApp + BotSuffix
)

// ErrBuiltinApp is a write to the built-in App that GitHub doesn't let an
// account make: installing it, changing its permissions or issuing its
// token. It wraps eventlog.ErrNotAllowed.
var ErrBuiltinApp = fmt.Errorf("%w: GitHub Actions is built in", eventlog.ErrNotAllowed)

// builtinApps are the Apps every world has, by slug key.
func builtinApps() map[string]*app {
	return map[string]*app{
		ActionsApp: {slug: ActionsApp, owner: "github", id: ActionsAppID, public: true, builtin: true},
	}
}

// IsActions reports whether login is GitHub Actions' bot.
func IsActions(login string) bool { return fold(login) == ActionsBot }

// refuseBuiltin refuses an App write on the built-in App.
func (d *Domain) refuseBuiltin(slug string) error {
	if a := d.apps[fold(slug)]; a != nil && a.builtin {
		return fmt.Errorf("%w: %s", ErrBuiltinApp, a.slug)
	}
	return nil
}

// reservedActorID refuses an event that would make an account with a
// built-in App's ID: users, organisations and Apps take their event's
// sequence as their ID, which shares the account ID space with the built-in
// App's bot (ids.Database).
func reservedActorID(ev eventlog.Event) error {
	switch ev.Payload.(type) {
	case UserCreated, OrgCreated, AppRegistered:
		if ev.Seq == ActionsAppID {
			return fmt.Errorf("%w: sequence %d is the ID of the built-in %s App; tell another event first", eventlog.ErrInvalid, ev.Seq, ActionsApp)
		}
	}
	return nil
}
