package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutInstallation is what an installation payload has beyond the
// installation: the repositories it covers.
type AboutInstallation struct{ Repos []orgdb.InstalledRepo }

// actionSuspend is the one action a suspended installation is told of: that it
// is. When it is told that it no longer is, it isn't.
const actionSuspend = "suspend"

// installation is the installation event: an App hears of its own
// installations, whatever it subscribed to.
func installation() Family {
	return Family{Event: "installation", Causes: map[write.Type]Rule{
		orgdomain.TypeAppInstalled: after(func(ctx context.Context, c *Cause, p orgdomain.AppInstalled) error {
			return c.oweInstallation(ctx, "created", p.App, p.Org)
		}),
		orgdomain.TypeAppInstallationChanged: before(func(ctx context.Context, c *Cause, p orgdomain.AppInstallationChanged) (After, error) {
			old, err := c.Orgs.AppInstallationOn(ctx, p.App, p.Org)
			if err != nil {
				return nil, fmt.Errorf("installation: %w", err)
			}
			return func(ctx context.Context) error {
				if _, within := orgdomain.Within(p.Permissions, old.Permissions); !within {
					return c.oweInstallation(ctx, "new_permissions_accepted", p.App, p.Org)
				}
				if _, within := orgdomain.Within(old.Permissions, p.Permissions); !within {
					return c.Owe(ctx, Notice{To: Installation(old.ID), Withheld: "what an installation that only loses permissions sends isn't documented (open question W17)"})
				}
				return nil
			}, nil
		}),
		orgdomain.TypeAppInstallationSuspended: after(func(ctx context.Context, c *Cause, p orgdomain.AppInstallationSuspended) error {
			return c.oweInstallation(ctx, actionSuspend, p.App, p.Org)
		}),
		orgdomain.TypeAppInstallationUnsuspended: after(func(ctx context.Context, c *Cause, p orgdomain.AppInstallationUnsuspended) error {
			return c.oweInstallation(ctx, "unsuspend", p.App, p.Org)
		}),
		// Before it is gone: the payload has the installation as it was.
		orgdomain.TypeAppUninstalled: before(func(ctx context.Context, c *Cause, p orgdomain.AppUninstalled) (After, error) {
			return nil, c.oweInstallation(ctx, "deleted", p.App, p.Org)
		}),
	}}
}

// oweInstallation owes an installation notice with the repositories covered.
func (c *Cause) oweInstallation(ctx context.Context, action, app, org string) error {
	in, err := c.Orgs.AppInstallationOn(ctx, app, org)
	if err != nil {
		return fmt.Errorf("installation: %w", err)
	}
	repos, err := c.Orgs.InstalledRepos(ctx, in.ID)
	if err != nil {
		return fmt.Errorf("installation: %w", err)
	}
	return c.Owe(ctx, Notice{Action: action, To: Installation(in.ID), About: AboutInstallation{Repos: repos}})
}
