package pkgproj

import (
	"context"
	"fmt"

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
			pkgdomain.TypePackageLinked: projection.Checked(checkLinked, func(_ context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageLinked) error {
				return setRepo(tx, p.Kind, p.Package, p.Repo)
			}),
			pkgdomain.TypePackageUnlinked: projection.Checked(checkUnlinked, func(_ context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageUnlinked) error {
				return setRepo(tx, p.Kind, p.Package, "")
			}),
		},
		Bumps: map[eventlog.Type]rule{pkgdomain.TypePackageLinked: bumpsNothing(), pkgdomain.TypePackageUnlinked: bumpsNothing()},
	}
}

func checkLinked(db projection.DB, ev eventlog.Event, p pkgdomain.PackageLinked) error {
	t, err := administered(db, ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if err := t.checkRepo(db, ev, p.Repo); err != nil {
		return err
	}
	if t.repo != "" {
		return fmt.Errorf("%w: %s is linked to %s", eventlog.ErrExists, p.Package, t.repo)
	}
	return nil
}

func checkUnlinked(db projection.DB, ev eventlog.Event, p pkgdomain.PackageUnlinked) error {
	t, err := administered(db, ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	return t.requireLinked(p.Package)
}

func (t target) requireLinked(named string) error {
	if t.repo == "" {
		return fmt.Errorf("%w: %s is linked to no repository", eventlog.ErrReference, named)
	}
	return nil
}

// setRepo links a package to a repository, or to none for "". Neither gives it
// the repository's access.
func setRepo(tx projection.Tx, kind pkgdomain.Kind, name, repo string) error {
	pkg := live(tx.DB, kind, name)
	tx.Exec(`UPDATE packages SET linked = 1, inherits = 0, repo_id = (SELECT id FROM repos WHERE full_name_key = ?) WHERE id = ?`,
		orgdomain.Fold(repo), pkg)
	settleRoles(tx, pkg)
	return nil
}
