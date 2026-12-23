package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutInstallationRepos is what changed in an installation's repositories.
type AboutInstallationRepos struct{ Added, Removed []orgproj.InstalledRepo }

// installationRepositories is the installation_repositories event: an App hears
// of the repositories its installations gain and lose.
func installationRepositories() Family {
	const madeOrDeleted = "whether a repository made or deleted under an installation is announced isn't documented (open question W19)"
	made := after(func(ctx context.Context, t *Tick, _ eventlog.Payload) error {
		return t.oweCovering(ctx, madeOrDeleted)
	})
	return Family{Event: "installation_repositories", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeAppInstallationChanged: before(reposChanged),
		orgdomain.TypeRepoCreated:            made,
		orgdomain.TypeRepoForked:             made,
		orgdomain.TypeRepoGenerated:          made,
		orgdomain.TypeRepoDeleted: before(func(ctx context.Context, t *Tick, _ orgdomain.RepoDeleted) (After, error) {
			return nil, t.oweCovering(ctx, madeOrDeleted)
		}),
	}}
}

// reposChanged compares the repositories covered before and after. A change
// that adds some and removes others is two notices, added first (believed: the
// schema has an action for each, whose other list is empty).
func reposChanged(ctx context.Context, t *Tick, p orgdomain.AppInstallationChanged) (After, error) {
	in, err := t.Orgs.AppInstallationOn(ctx, p.App, p.Org)
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	old, err := t.Orgs.InstalledRepos(ctx, in.ID)
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	return func(ctx context.Context) error {
		now, err := t.Orgs.InstalledRepos(ctx, in.ID)
		if err != nil {
			return fmt.Errorf("installation: %w", err)
		}
		added, removed := without(now, old), without(old, now)
		if in.Selection != string(p.Selection) && (p.Selection == orgdomain.SelectionSelected || len(added) == 0) {
			return t.Owe(ctx, Notice{To: Installation(in.ID), Withheld: "what a change of the repository selection that adds no repository sends isn't documented (open question W18)"})
		}
		if len(added) > 0 {
			if err := t.Owe(ctx, Notice{Action: "added", To: Installation(in.ID), About: AboutInstallationRepos{Added: added}}); err != nil {
				return err
			}
		}
		if len(removed) > 0 {
			return t.Owe(ctx, Notice{Action: "removed", To: Installation(in.ID), About: AboutInstallationRepos{Removed: removed}})
		}
		return nil
	}, nil
}

// without are the repositories of a that aren't in b.
func without(a, b []orgproj.InstalledRepo) []orgproj.InstalledRepo {
	return slices.DeleteFunc(slices.Clone(a), func(r orgproj.InstalledRepo) bool {
		return slices.ContainsFunc(b, func(o orgproj.InstalledRepo) bool { return o.ID == r.ID })
	})
}

// oweCovering withholds a notice from every installation that covers the
// event's repository now.
func (t *Tick) oweCovering(ctx context.Context, reason string) error {
	name, err := repoOf(t.Event.Payload)
	if err != nil {
		return err
	}
	id, err := t.Orgs.RepoID(ctx, name)
	if err != nil {
		return fmt.Errorf("installation repositories: %w", err)
	}
	over, err := t.Orgs.InstallationsOver(ctx, id)
	if err != nil {
		return fmt.Errorf("installation repositories: %w", err)
	}
	for _, in := range over {
		if err := t.Owe(ctx, Notice{To: Installation(in.ID), Withheld: reason}); err != nil {
			return err
		}
	}
	return nil
}
