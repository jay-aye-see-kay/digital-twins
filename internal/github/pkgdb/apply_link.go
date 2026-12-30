package pkgdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// linkFeature is the link to a repository, as a package's settings change it.
func linkFeature() statedb.Feature[rule] {
	return statedb.Feature[rule]{
		Name: "links",
		Writes: map[write.Type]statedb.Change{
			pkgdomain.TypePackageLinked: statedb.Checked(checkLinked, func(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageLinked) error {
				return setRepo(tx, p.Kind, p.Package, p.Repo)
			}),
			pkgdomain.TypePackageUnlinked: statedb.Checked(checkUnlinked, func(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageUnlinked) error {
				return setRepo(tx, p.Kind, p.Package, "")
			}),
		},
		Bumps: map[write.Type]rule{pkgdomain.TypePackageLinked: bumpsNothing(), pkgdomain.TypePackageUnlinked: bumpsNothing()},
	}
}

func checkLinked(db statedb.DB, w write.Write, p pkgdomain.PackageLinked) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	if err := t.checkRepo(db, w, p.Repo); err != nil {
		return err
	}
	if t.repo != "" {
		return fmt.Errorf("%w: %s is linked to %s", write.ErrExists, p.Package, t.repo)
	}
	return nil
}

func checkUnlinked(db statedb.DB, w write.Write, p pkgdomain.PackageUnlinked) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	return t.requireLinked(p.Package)
}

func (t target) requireLinked(named string) error {
	if t.repo == "" {
		return fmt.Errorf("%w: %s is linked to no repository", write.ErrReference, named)
	}
	return nil
}

// setRepo links a package to a repository, or to none for "". Neither gives it
// the repository's access.
func setRepo(tx statedb.Tx, kind pkgdomain.Kind, name, repo string) error {
	pkg := live(tx.DB, kind, name)
	tx.Exec(`UPDATE packages SET linked = 1, inherits = 0, repo_id = (SELECT id FROM repos WHERE full_name_key = ?) WHERE id = ?`,
		orgdomain.Fold(repo), pkg)
	settleRoles(tx, pkg)
	return nil
}
