package pkgdb

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// deleteFeature is deleting and restoring packages and versions. Their rows stay,
// marked, so a restore brings back what there was.
func deleteFeature() statedb.Feature[rule] {
	f := statedb.Feature[rule]{
		Name: "deletes",
		Writes: map[write.Type]statedb.Change{
			pkgdomain.TypePackageDeleted:           statedb.Checked(checkDeleted, applyDeleted),
			pkgdomain.TypePackageRestored:          statedb.Checked(checkRestored, applyRestored),
			pkgdomain.TypePackageVersionDeleted:    statedb.Checked(checkVersionDeleted, applyVersionDeleted),
			pkgdomain.TypePackageVersionRestored:   statedb.Checked(checkVersionRestored, applyVersionRestored),
			pkgdomain.TypePackageDownloadsRecorded: statedb.Checked(checkDownloadsRecorded, applyDownloadsRecorded),
		},
		Bumps: map[write.Type]rule{},
	}
	for typ := range f.Writes {
		f.Bumps[typ] = bumpsNothing()
	}
	return f
}

// until is the last second in which what a write deletes can be restored.
func until(w write.Write) string {
	return statedb.FormatTime(w.At.Add(pkgdomain.RestoreWindow))
}

func checkDeleted(db statedb.DB, w write.Write, p pkgdomain.PackageDeleted) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	var downloads int64
	db.Get(`SELECT COALESCE(max(downloads), 0) FROM package_versions WHERE package_id = ? AND deleted_at IS NULL`, []any{t.id}, &downloads)
	return t.checkDownloads(p.Package, downloads)
}

// checkDownloads refuses to delete a version too many have downloaded.
func (t target) checkDownloads(named string, downloads int64) error {
	if t.visibility == pkgdomain.Public && downloads > pkgdomain.MaxDeletableDownloads {
		return pkgdomain.Declined("deleting from the public package %s, which has a version with more than %d downloads: GitHub refuses, in words nothing documents (K19)", named, pkgdomain.MaxDeletableDownloads)
	}
	return nil
}

func applyDeleted(_ context.Context, tx statedb.Tx, w write.Write, p pkgdomain.PackageDeleted) error {
	tx.Exec(`UPDATE packages SET deleted_at = ?, restorable_until = ? WHERE id = ?`, ts(w), until(w), live(tx.DB, p.Kind, p.Package))
	return nil
}

func checkRestored(db statedb.DB, w write.Write, p pkgdomain.PackageRestored) error {
	t, err := find(db, w, p.Kind, p.Package, lastDeleted)
	if err != nil {
		return err
	}
	if t.id == 0 {
		return fmt.Errorf("%w: a deleted %s package %q", write.ErrReference, p.Kind, p.Package)
	}
	if err := t.require(db, w, pkgdomain.RoleAdmin); err != nil {
		return err
	}
	var restorable int
	db.Get(`SELECT count(*) FROM packages p JOIN actors o ON o.id = p.owner_id WHERE `+isNamed+` AND p.restorable_until >= ?`, append(packageArgs(t.Name), ts(w)), &restorable)
	switch {
	case !t.deleted:
		return pkgdomain.Declined("restoring %s, which isn't deleted (K19)", p.Package)
	case restorable == 0:
		return pkgdomain.Declined("restoring %s, deleted more than 30 days ago: GitHub refuses, in words nothing documents (K19)", p.Package)
	case live(db, p.Kind, p.Package) != 0:
		return pkgdomain.Declined("restoring %s, whose name another package has now: GitHub refuses, in words nothing documents (K19)", p.Package)
	case restorable > 1:
		return pkgdomain.Declined("restoring one of the %d deleted packages named %s (K31)", restorable, p.Package)
	}
	return nil
}

// applyRestored brings back the one package of the name that can still be: the
// check has refused two.
func applyRestored(_ context.Context, tx statedb.Tx, w write.Write, p pkgdomain.PackageRestored) error {
	n, _ := pkgdomain.ParseName(p.Kind, p.Package)
	tx.Exec(`UPDATE packages SET deleted_at = NULL, restorable_until = NULL
		WHERE owner_id = (SELECT id FROM actors WHERE login_key = ?) AND type = ? AND name = ? AND restorable_until >= ?`, append(packageArgs(n), ts(w))...)
	return nil
}

func checkVersionDeleted(db statedb.DB, w write.Write, p pkgdomain.PackageVersionDeleted) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	id := t.version(db, p.Version)
	if id == 0 {
		return noVersion(p.Package, p.Version)
	}
	var downloads int64
	var only, latest, tagged, others bool
	db.Get(`SELECT downloads, NOT EXISTS (SELECT 1 FROM package_versions WHERE package_id = ?1 AND id <> ?2 AND deleted_at IS NULL),
			EXISTS (SELECT 1 FROM package_tags WHERE version_id = ?2 AND name = ?3), EXISTS (SELECT 1 FROM package_tags WHERE version_id = ?2),
			EXISTS (SELECT 1 FROM package_tags WHERE package_id = ?1 AND version_id <> ?2)
		FROM package_versions WHERE id = ?2`, []any{t.id, id, npmdoc.LatestTag}, &downloads, &only, &latest, &tagged, &others)
	if err := t.checkDownloads(p.Package, downloads); err != nil {
		return err
	}
	switch {
	case only:
		return pkgdomain.Declined("deleting the only version of %s (K3): delete the package", p.Package)
	case p.Kind == pkgdomain.NPM && latest:
		return pkgdomain.Declined("deleting version %s of %s, which %s is on (K36)", p.Version, p.Package, npmdoc.LatestTag)
	case p.Kind == pkgdomain.Container && tagged && !others:
		return pkgdomain.Declined("deleting the last tagged version of %s (K3)", p.Package)
	}
	return nil
}

func applyVersionDeleted(_ context.Context, tx statedb.Tx, w write.Write, p pkgdomain.PackageVersionDeleted) error {
	id := liveVersion(tx.DB, p.Kind, p.Package, p.Version)
	tx.ExecAll(`INSERT INTO deleted_package_tags (version_id, name, set_by) SELECT version_id, name, set_by FROM package_tags WHERE version_id = ?`, id)
	tx.ExecAll(`DELETE FROM package_tags WHERE version_id = ?`, id)
	tx.Exec(`UPDATE package_versions SET deleted_at = ?, restorable_until = ? WHERE id = ?`, ts(w), until(w), id)
	return nil
}

// deletedVersions are the package's deleted versions that a restore may mean: with the name, or
// the one of them with the ID.
func (t target) deletedVersions(db statedb.DB, p pkgdomain.PackageVersionRestored, now string) (found []deletedVersion) {
	return statedb.All(db, func(r *sql.Rows) (v deletedVersion, err error) {
		return v, r.Scan(&v.id, &v.restorable)
	}, `SELECT id, restorable_until >= ? FROM package_versions WHERE package_id = ? AND name = ? AND deleted_at IS NOT NULL AND (? = 0 OR id = ?)`,
		now, t.id, p.Version, p.VersionID, p.VersionID)
}

type deletedVersion struct {
	id         int64
	restorable bool
}

func checkVersionRestored(db statedb.DB, w write.Write, p pkgdomain.PackageVersionRestored) error {
	t, err := administered(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	has := t.version(db, p.Version)
	found := t.deletedVersions(db, p, ts(w))
	switch {
	case len(found) == 0 && has != 0 && (p.VersionID == 0 || p.VersionID == has):
		return pkgdomain.Declined("restoring version %s of %s, which isn't deleted (K19)", p.Version, p.Package)
	case len(found) == 0:
		return noVersion(p.Package, p.Version)
	case len(found) > 1:
		return fmt.Errorf("%w: %d deleted versions of %s are %s: say which by its version_id", write.ErrInvalid, len(found), p.Package, p.Version)
	case !found[0].restorable:
		return pkgdomain.Declined("restoring a version of %s deleted more than 30 days ago: GitHub refuses, in words nothing documents (K19)", p.Package)
	case has != 0:
		return pkgdomain.Declined("restoring version %s of %s, which has been published again: GitHub refuses, in words nothing documents (K19)", p.Version, p.Package)
	}
	var tag, on string
	if db.Get(`SELECT t.name, pv.name FROM deleted_package_tags d JOIN package_tags t ON t.package_id = ? AND t.name = d.name JOIN package_versions pv ON pv.id = t.version_id
		WHERE d.version_id = ? ORDER BY t.name LIMIT 1`, []any{t.id, found[0].id}, &tag, &on) {
		return pkgdomain.Declined("restoring a version of %s whose tag %s is on %s now (K32)", p.Package, tag, on)
	}
	return nil
}

func applyVersionRestored(_ context.Context, tx statedb.Tx, w write.Write, p pkgdomain.PackageVersionRestored) error {
	pkg := live(tx.DB, p.Kind, p.Package)
	id := target{id: pkg}.deletedVersions(tx.DB, p, ts(w))[0].id // the check has refused two
	tx.Exec(`UPDATE package_versions SET deleted_at = NULL, restorable_until = NULL WHERE id = ?`, id)
	tx.ExecAll(`INSERT INTO package_tags (package_id, name, version_id, set_by) SELECT ?, name, version_id, set_by FROM deleted_package_tags WHERE version_id = ?`, pkg, id)
	tx.ExecAll(`DELETE FROM deleted_package_tags WHERE version_id = ?`, id)
	return nil
}

func checkDownloadsRecorded(db statedb.DB, w write.Write, p pkgdomain.PackageDownloadsRecorded) error {
	if w.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) records downloads, not %q", write.ErrNotAllowed, orgdomain.HarnessActor, w.Actor)
	}
	t, err := there(db, w, p.Kind, p.Package)
	if err != nil {
		return err
	}
	id := t.version(db, p.Version)
	if id == 0 {
		return noVersion(p.Package, p.Version)
	}
	var had int64
	db.Get(`SELECT downloads FROM package_versions WHERE id = ?`, []any{id}, &had)
	if p.Downloads <= had {
		return fmt.Errorf("%w: %d downloads of a version that has %d: the total only rises", write.ErrInvalid, p.Downloads, had)
	}
	return nil
}

func applyDownloadsRecorded(_ context.Context, tx statedb.Tx, _ write.Write, p pkgdomain.PackageDownloadsRecorded) error {
	tx.Exec(`UPDATE package_versions SET downloads = ? WHERE id = ?`, p.Downloads, liveVersion(tx.DB, p.Kind, p.Package, p.Version))
	return nil
}
