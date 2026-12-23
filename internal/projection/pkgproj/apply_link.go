package pkgproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// linkFeature is the link to a repository, as a package's settings change it.
func linkFeature() projection.Feature[rule] {
	none := rule{
		Bumps: "nothing", Status: projection.Believed, Source: "docs/packages.md: a publish or a tag moves updated_at"}
	return projection.Feature[rule]{
		Name: "links",
		Handlers: map[eventlog.Type]projection.Handler{
			pkgdomain.TypePackageLinked: handle(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pkgdomain.PackageLinked) error {
				return setRepo(ctx, tx, p.Kind, p.Package, p.Repo)
			}),
			pkgdomain.TypePackageUnlinked: handle(func(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p pkgdomain.PackageUnlinked) error {
				return setRepo(ctx, tx, p.Kind, p.Package, "")
			}),
		},
		Bumps: map[eventlog.Type]rule{pkgdomain.TypePackageLinked: none, pkgdomain.TypePackageUnlinked: none},
	}
}

// setRepo links a package to a repository, or to none for "".
func setRepo(ctx context.Context, tx *sql.Tx, kind pkgdomain.Kind, name, repo string) error {
	n, err := parseName(kind, name)
	if err != nil {
		return err
	}
	changed, err := exec(ctx, tx, `UPDATE packages SET linked = 1, repo_id = (SELECT id FROM repos WHERE full_name_key = ?) WHERE id = `+packageIDOf,
		slices.Concat([]any{orgdomain.Fold(repo)}, packageArgs(n))...)
	if err != nil {
		return err
	}
	if changed != 1 {
		return fmt.Errorf("%w: package %s: changed %d rows, not 1", projection.ErrApply, n, changed)
	}
	return nil
}
