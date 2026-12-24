package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutInstallation is what an installation payload has beyond the
// installation: the repositories it covers.
type AboutInstallation struct{ Repos []orgproj.InstalledRepo }

// actionSuspend is the one action a suspended installation is told of: that it
// is. When it is told that it no longer is, it isn't.
const actionSuspend = "suspend"

// installation is the installation event: an App hears of its own
// installations, whatever it subscribed to.
func installation() Family {
	return Family{Event: "installation", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeAppInstalled: after(func(ctx context.Context, t *Tick, p orgdomain.AppInstalled) error {
			return t.oweInstallation(ctx, "created", p.App, p.Org)
		}),
		orgdomain.TypeAppInstallationChanged: before(func(ctx context.Context, t *Tick, p orgdomain.AppInstallationChanged) (After, error) {
			old, err := t.Orgs.AppInstallationOn(ctx, p.App, p.Org)
			if err != nil {
				return nil, fmt.Errorf("installation: %w", err)
			}
			return func(ctx context.Context) error {
				if _, within := orgdomain.Within(p.Permissions, old.Permissions); !within {
					return t.oweInstallation(ctx, "new_permissions_accepted", p.App, p.Org)
				}
				if _, within := orgdomain.Within(old.Permissions, p.Permissions); !within {
					return t.Owe(ctx, Notice{To: Installation(old.ID), Withheld: "what an installation that only loses permissions sends isn't documented (open question W17)"})
				}
				return nil
			}, nil
		}),
		orgdomain.TypeAppInstallationSuspended: after(func(ctx context.Context, t *Tick, p orgdomain.AppInstallationSuspended) error {
			return t.oweInstallation(ctx, actionSuspend, p.App, p.Org)
		}),
		orgdomain.TypeAppInstallationUnsuspended: after(func(ctx context.Context, t *Tick, p orgdomain.AppInstallationUnsuspended) error {
			return t.oweInstallation(ctx, "unsuspend", p.App, p.Org)
		}),
		// Before it is gone: the payload has the installation as it was.
		orgdomain.TypeAppUninstalled: before(func(ctx context.Context, t *Tick, p orgdomain.AppUninstalled) (After, error) {
			return nil, t.oweInstallation(ctx, "deleted", p.App, p.Org)
		}),
	}}
}

// oweInstallation owes an installation notice with the repositories covered.
func (t *Tick) oweInstallation(ctx context.Context, action, app, org string) error {
	in, err := t.Orgs.AppInstallationOn(ctx, app, org)
	if err != nil {
		return fmt.Errorf("installation: %w", err)
	}
	repos, err := t.Orgs.InstalledRepos(ctx, in.ID)
	if err != nil {
		return fmt.Errorf("installation: %w", err)
	}
	return t.Owe(ctx, Notice{Action: action, To: Installation(in.ID), About: AboutInstallation{Repos: repos}})
}
