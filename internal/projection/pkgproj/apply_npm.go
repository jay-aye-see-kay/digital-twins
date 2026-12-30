package pkgproj

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// npmFeature is what is published to npm's registry, and its dist-tags.
func npmFeature() projection.Feature[rule] {
	believed := func(bumps string, bump func(tx projection.Tx, ev eventlog.Event)) rule {
		return rule{
			Bumps: bumps, Status: projection.Believed, Source: "docs/packages.md, npm's model",
			bump: bump,
		}
	}
	return projection.Feature[rule]{
		Name:   "npm",
		Tables: npmTables(),
		Writes: map[eventlog.Type]projection.Write{
			pkgdomain.TypeNPMVersionPublished: projection.Checked(checkNPMPublished, applyNPMPublished),
			pkgdomain.TypeNPMTagSet: projection.Checked(checkNPMTagSet, func(_ context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.NPMTagSet) error {
				setTag(tx, ev, live(tx.DB, pkgdomain.NPM, p.Package), p.Tag, p.Version)
				return nil
			}),
			pkgdomain.TypeNPMTagRemoved: projection.Checked(checkNPMTagRemoved, func(_ context.Context, tx projection.Tx, _ eventlog.Event, p pkgdomain.NPMTagRemoved) error {
				tx.Exec(`DELETE FROM package_tags WHERE package_id = ? AND name = ?`, live(tx.DB, pkgdomain.NPM, p.Package), p.Tag)
				return nil
			}),
		},
		Bumps: map[eventlog.Type]rule{
			pkgdomain.TypeNPMVersionPublished: believed("the package and the version", bumpPublished),
			pkgdomain.TypeNPMTagSet:           believed("the package and the version, if the tag moved; nothing if it was there (K6)", bumpPublished),
			pkgdomain.TypeNPMTagRemoved: believed("the package", func(tx projection.Tx, ev eventlog.Event) {
				p := ev.Payload.(pkgdomain.NPMTagRemoved) //nolint:forcetypeassert // it is the type's rule
				tx.Exec(`UPDATE packages SET updated_at = ? WHERE id = ?`, ts(ev), live(tx.DB, pkgdomain.NPM, p.Package))
			}),
		},
	}
}

func checkNPMPublished(db projection.DB, ev eventlog.Event, p pkgdomain.NPMVersionPublished) error {
	t, err := publishable(db, ev, pkgdomain.NPM, p.Package)
	if err != nil {
		return err
	}
	if err := p.Valid(); err != nil {
		return err
	}
	if err := t.checkUnused(db, p); err != nil {
		return err
	}
	c, err := p.Read(blob.In(db))
	if err != nil {
		return err
	}
	source, _ := c.SourceRepo()
	return t.checkSource(db, ev, source)
}

// checkUnused is whether the package has never had the version. One that was
// deleted is refused by name: npm's own registry never takes a version twice, and
// GitHub's guide to restoring reads as if it might.
func (t target) checkUnused(db projection.DB, p pkgdomain.NPMVersionPublished) error {
	if t.version(db, p.Version) != 0 {
		return fmt.Errorf("%w: version %s of %s", eventlog.ErrExists, p.Version, p.Package)
	}
	if db.Has(`SELECT 1 FROM packages p JOIN package_versions pv ON pv.package_id = p.id WHERE p.owner_id = ? AND p.type = ? AND p.name = ? AND pv.name = ?`,
		t.owner, string(t.Kind), t.Name.Name, p.Version) {
		return pkgdomain.Declined("publishing version %s of %s, which was published before and deleted (K35)", p.Version, p.Package)
	}
	return nil
}

func applyNPMPublished(_ context.Context, tx projection.Tx, ev eventlog.Event, p pkgdomain.NPMVersionPublished) error {
	contents, err := pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest)
	if err != nil {
		return err
	}
	// Without the client's own spaces.
	manifest, err := json.Marshal(p.Manifest)
	if err != nil {
		return fmt.Errorf("npm manifest: %w", err)
	}
	pkg, _ := insertVersion(tx, ev, pkgdomain.NPM, p.Package, p.Version, contents.Description, contents.License)
	tx.Exec(`INSERT INTO npm_versions (version_id, manifest, digest, size, shasum, integrity) VALUES (?, ?, ?, ?, ?, ?)`,
		ev.Seq, string(manifest), p.Tarball.Digest.String(), p.Tarball.Size, contents.Dist.Shasum, contents.Dist.Integrity)
	for _, tag := range p.PublishTags(pkg == ev.Seq) {
		setTag(tx, ev, pkg, tag, p.Version)
	}
	source, _ := contents.SourceRepo()
	linkPublished(tx, ev, pkg, source)
	return nil
}

func checkNPMTagSet(db projection.DB, ev eventlog.Event, p pkgdomain.NPMTagSet) error {
	t, err := tagged(db, ev, p.Package)
	if err != nil {
		return err
	}
	if err := pkgdomain.CheckDistTag(p.Tag); err != nil {
		return err
	}
	if t.version(db, p.Version) == 0 {
		return noVersion(p.Package, p.Version)
	}
	return nil
}

func checkNPMTagRemoved(db projection.DB, ev eventlog.Event, p pkgdomain.NPMTagRemoved) error {
	t, err := tagged(db, ev, p.Package)
	switch {
	case err != nil:
		return err
	case !db.Has(`SELECT 1 FROM package_tags WHERE package_id = ? AND name = ?`, t.id, p.Tag):
		return fmt.Errorf("%w: dist-tag %q of %s", eventlog.ErrReference, p.Tag, p.Package)
	case p.Tag == npmdoc.LatestTag:
		return pkgdomain.Declined("removing %s from %s, which every npm package has (K36)", npmdoc.LatestTag, p.Package)
	}
	return nil
}

// tagged is the npm package whose dist-tags a write changes, if its actor may publish to it.
func tagged(db projection.DB, ev eventlog.Event, name string) (target, error) {
	t, err := there(db, ev, pkgdomain.NPM, name)
	if err == nil {
		err = t.require(db, ev, pkgdomain.RoleWrite)
	}
	return t, err
}
