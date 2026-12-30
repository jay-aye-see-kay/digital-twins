package pkgproj

import (
	"context"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// deleteFeature is deleting and restoring packages and versions. Their rows stay,
// marked, so a restore brings back what there was.
func deleteFeature() projection.Feature[rule] {
	f := projection.Feature[rule]{
		Name: "deletes",
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypePackageDeleted: projection.Unchecked(func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.PackageDeleted) error {
				return updatePackage(ctx, tx, p.Kind, p.Package, `deleted_at = ?, restorable_until = ?`, ts(ev), until(ev))
			}),
			pkgdomain.TypePackageRestored:        projection.Unchecked(applyRestored),
			pkgdomain.TypePackageVersionDeleted:  projection.Unchecked(applyVersionDeleted),
			pkgdomain.TypePackageVersionRestored: projection.Unchecked(applyVersionRestored),
			pkgdomain.TypePackageDownloadsRecorded: projection.Unchecked(func(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageDownloadsRecorded) error {
				return updateVersion(ctx, tx, p.Kind, p.Package, p.Version, `downloads = ?`, p.Downloads)
			}),
		},
		Bumps: map[eventlog.Type]rule{},
	}
	for typ := range f.Writes {
		f.Bumps[typ] = bumpsNothing()
	}
	return f
}

// until is the last second in which what an event deletes can be restored.
func until(ev eventlog.Event) string {
	return projection.FormatTime(ev.At.Add(pkgdomain.RestoreWindow))
}

// applyRestored brings back the one package of the name that can still be: the
// domain has refused two.
func applyRestored(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.PackageRestored) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	return changeOne(ctx, tx, n, `UPDATE packages SET deleted_at = NULL, restorable_until = NULL
		WHERE owner_id = (SELECT id FROM actors WHERE login_key = ?) AND type = ? AND name = ? AND restorable_until >= ?`,
		append(packageArgs(n), ts(ev))...)
}

// updateVersion sets columns of the version an event names, which isn't deleted.
func updateVersion(ctx context.Context, tx projection.Tx, kind pkgdomain.Kind, name, version, set string, args ...any) error {
	n, err := parseName(kind, name)
	if err != nil {
		return err
	}
	return changeOne(ctx, tx, n, `UPDATE package_versions SET `+set+` WHERE package_id = `+packageIDOf+` AND name = ? AND deleted_at IS NULL`,
		slices.Concat(args, packageArgs(n), []any{version})...)
}

func applyVersionDeleted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.PackageVersionDeleted) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	const its = `version_id = (SELECT id FROM package_versions WHERE package_id = ` + packageIDOf + ` AND name = ? AND deleted_at IS NULL)`
	for _, query := range []string{
		`INSERT INTO deleted_package_tags (version_id, name, set_by) SELECT version_id, name, set_by FROM package_tags WHERE ` + its,
		`DELETE FROM package_tags WHERE ` + its,
	} {
		if _, err := exec(ctx, tx, query, append(packageArgs(n), p.Version)...); err != nil {
			return err
		}
	}
	return updateVersion(ctx, tx, p.Kind, p.Package, p.Version, `deleted_at = ?, restorable_until = ?`, ts(ev), until(ev))
}

func applyVersionRestored(ctx context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.PackageVersionRestored) error {
	n, err := parseName(p.Kind, p.Package)
	if err != nil {
		return err
	}
	// The one deleted version with the name, or the one with the ID.
	args := append(packageArgs(n), p.Version, p.VersionID, p.VersionID)
	if err := changeOne(ctx, tx, n, `UPDATE package_versions SET deleted_at = NULL, restorable_until = NULL
		WHERE package_id = `+packageIDOf+` AND name = ? AND deleted_at IS NOT NULL AND (? = 0 OR id = ?)`, args...); err != nil {
		return err
	}
	const back = `SELECT id FROM package_versions WHERE package_id = ` + packageIDOf + ` AND name = ? AND deleted_at IS NULL`
	for _, query := range []string{
		`INSERT INTO package_tags (package_id, name, version_id, set_by) SELECT pv.package_id, t.name, t.version_id, t.set_by
			FROM deleted_package_tags t JOIN package_versions pv ON pv.id = t.version_id WHERE t.version_id = (` + back + `)`,
		`DELETE FROM deleted_package_tags WHERE version_id = (` + back + `)`,
	} {
		if _, err := exec(ctx, tx, query, append(packageArgs(n), p.Version)...); err != nil {
			return err
		}
	}
	return nil
}
