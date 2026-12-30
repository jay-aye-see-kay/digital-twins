package pkgproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// linkFeature is the link to a repository, as a package's settings change it.
func linkFeature() projection.Feature[rule] {
	return projection.Feature[rule]{
		Name: "links",
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypePackageLinked: projection.Unchecked(func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageLinked) error {
				return setRepo(ctx, tx, p.Kind, p.Package, p.Repo)
			}),
			pkgdomain.TypePackageUnlinked: projection.Unchecked(func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageUnlinked) error {
				return setRepo(ctx, tx, p.Kind, p.Package, "")
			}),
		},
		Bumps: map[eventlog.Type]rule{pkgdomain.TypePackageLinked: bumpsNothing(), pkgdomain.TypePackageUnlinked: bumpsNothing()},
	}
}

// setRepo links a package to a repository, or to none for "". Neither gives it
// the repository's access.
func setRepo(ctx context.Context, tx projection.Tx, kind pkgdomain.Kind, name, repo string) error {
	return updatePackage(ctx, tx, kind, name, `linked = 1, inherits = 0, repo_id = (SELECT id FROM repos WHERE full_name_key = ?)`, orgdomain.Fold(repo))
}
