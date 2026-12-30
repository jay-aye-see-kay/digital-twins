package pkgdb

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// containerFeature is the packages, and what is pushed to the container registry.
func containerFeature() statedb.Feature[rule] {
	return statedb.Feature[rule]{
		Name:   "containers",
		Tables: slices.Concat(packageTables(), containerTables()),
		Writes: map[write.Type]statedb.Change{
			pkgdomain.TypeContainerManifestPushed: statedb.Checked(checkManifestPushed, applyManifestPushed),
		},
		Bumps: map[write.Type]rule{
			pkgdomain.TypeContainerManifestPushed: {
				BumpRule: statedb.BumpRule{
					Bumps:  "the package and the version, if the version or its tag is new; nothing if it was pushed as it is (K6)",
					Status: statedb.Believed, Source: "docs/packages.md, What REST shows",
				},
				bump: bumpPublished,
			},
		},
	}
}

func checkManifestPushed(db statedb.DB, w write.Write, p pkgdomain.ContainerManifestPushed) error {
	t, err := publishable(db, w, pkgdomain.Container, p.Package)
	if err != nil {
		return err
	}
	c, err := p.Read(blob.In(db))
	if err != nil {
		return err
	}
	if err := p.Fits(c, func(version string) (size int64, ok bool) {
		ok = db.Get(`SELECT cm.size FROM package_versions pv JOIN container_manifests cm ON cm.version_id = pv.id WHERE pv.package_id = ? AND pv.name = ? AND pv.deleted_at IS NULL`,
			[]any{t.id, version}, &size)
		return size, ok
	}); err != nil {
		return err
	}
	source, _ := c.SourceRepo()
	return t.checkSource(db, w, source)
}

func applyManifestPushed(_ context.Context, tx statedb.Tx, w write.Write, p pkgdomain.ContainerManifestPushed) error {
	contents, err := pkgdomain.Read(p, blob.In(tx.DB))
	if err != nil {
		return err
	}
	name := p.Manifest.Digest.String()
	pkg, created := insertVersion(tx, w, pkgdomain.Container, p.Package, name, contents.Labels[v1.AnnotationDescription], contents.Labels[v1.AnnotationLicenses])
	if created {
		if err := insertManifest(tx, w.Seq, p, contents); err != nil {
			return err
		}
	}
	if p.Tag != "" {
		setTag(tx, w, pkg, p.Tag, name)
	}
	source, _ := contents.SourceRepo()
	linkPublished(tx, w, pkg, source)
	return nil
}

// insertVersion adds a version that isn't there, and its package if it is the first, which is
// private unless a job published it (pkgdomain.NewVisibility). created is whether it wasn't.
func insertVersion(tx statedb.Tx, w write.Write, kind pkgdomain.Kind, in, name, description, license string) (pkg int64, created bool) {
	var publisher int64
	tx.Get(`SELECT id FROM actors WHERE login_key = ?`, []any{orgdomain.Fold(w.Actor)}, &publisher)
	if pkg = live(tx.DB, kind, in); pkg == 0 {
		pkg = w.Seq
		repo, public := jobRepo(tx.DB, w)
		n, _ := pkgdomain.ParseName(kind, in)
		tx.Exec(`INSERT INTO packages (id, owner_id, type, name, publisher_id, visibility, created_at, updated_at) VALUES (?, (SELECT id FROM actors WHERE login_key = ?), ?, ?, ?, ?, ?, ?)`,
			append(append([]any{pkg}, packageArgs(n)...), publisher, string(pkgdomain.NewVisibility(repo != "", public)), ts(w), ts(w))...)
		settleRoles(tx, pkg)
	}
	return pkg, tx.ExecAll(`INSERT INTO package_versions (id, package_id, name, description, license, publisher_id, created_at, updated_at) VALUES (?, ?, ?, NULLIF(?, ''), NULLIF(?, ''), ?, ?, ?)
		ON CONFLICT (package_id, name) WHERE deleted_at IS NULL DO NOTHING`, w.Seq, pkg, name, description, license, publisher, ts(w), ts(w)) == 1
}

// setTag puts a tag on a version, and does nothing to one that is there already.
func setTag(tx statedb.Tx, w write.Write, pkg int64, tag, version string) {
	tx.ExecAll(`INSERT INTO package_tags (package_id, name, version_id, set_by) VALUES (?, ?, ?, ?)
		ON CONFLICT (package_id, name) DO UPDATE SET version_id = excluded.version_id, set_by = excluded.set_by
			WHERE version_id != excluded.version_id`, pkg, tag, target{id: pkg}.version(tx.DB, version), w.Seq)
}

// linkPublished links a package that never was to the repository its publish
// names, if that is there, and gives it that repository's access, unless its
// organisation turned that off or somebody has been given access already (believed: a label
// overwrites no grants). What a job publishes is linked to its own repository, whatever it names.
func linkPublished(tx statedb.Tx, w write.Write, pkg int64, source string) {
	own, _ := jobRepo(tx.DB, w)
	var repo int64
	var owner string
	if !tx.Get(`SELECT r.id, o.login FROM repos r JOIN actors o ON o.id = r.owner_id WHERE r.full_name_key = ?`, []any{orgdomain.Fold(cmp.Or(own, source))}, &repo, &owner) {
		return
	}
	// The check has refused another owner's.
	if tx.ExecAll(`UPDATE packages SET linked = 1, repo_id = ?1, inherits = ?2
			AND NOT EXISTS (SELECT 1 FROM package_user_grants g WHERE g.package_id = ?3)
			AND NOT EXISTS (SELECT 1 FROM package_team_grants g WHERE g.package_id = ?3)
		WHERE id = ?3 AND linked = 0`, repo, orgSettings(tx.DB, owner).InheritAccess, pkg) == 1 {
		settleRoles(tx, pkg)
	}
}

func insertManifest(tx statedb.Tx, version int64, p pkgdomain.ContainerManifestPushed, contents pkgdomain.Contents) error {
	var image any
	if contents.Layers != nil {
		data, err := json.Marshal(Image{Config: contents.Names[0], Layers: contents.Layers, Labels: contents.Labels})
		if err != nil {
			return fmt.Errorf("image: %w", err)
		}
		image = string(data)
	}
	tx.Exec(`INSERT INTO container_manifests (version_id, media_type, size, image) VALUES (?, ?, ?, ?)`, version, p.MediaType, p.Manifest.Size, image)
	kind := "blob"
	if contents.Index {
		kind = "manifest"
	}
	for i, d := range contents.Names {
		tx.Exec(`INSERT INTO container_names (version_id, position, kind, digest, media_type, size) VALUES (?, ?, ?, ?, ?, ?)`,
			version, i, kind, d.Digest.String(), d.MediaType, d.Size)
	}
	return nil
}

// bumpPublished moves the version a write made or tagged, and its package. The
// version a tag leaves keeps its time (believed).
func bumpPublished(tx statedb.Tx, w write.Write) {
	const touched = `(SELECT id FROM package_versions WHERE id = ?2 UNION SELECT version_id FROM package_tags WHERE set_by = ?2)`
	tx.ExecAll(`UPDATE package_versions SET updated_at = ?1 WHERE id IN `+touched, ts(w), w.Seq)
	tx.ExecAll(`UPDATE packages SET updated_at = ?1 WHERE id IN (SELECT package_id FROM package_versions WHERE id IN `+touched+`)`, ts(w), w.Seq)
}
