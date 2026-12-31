package pkgdb

import (
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// npmWrites are what is published to npm's registry, and its dist-tags.
func npmWrites() []statedb.Change {
	return []statedb.Change{
		statedb.Checked(checkNPMPublished, applyNPMPublished),
		statedb.Checked(checkNPMTagSet, func(tx statedb.Tx, w write.Write, p pkgdomain.NPMTagSet) {
			setTag(tx, w, live(tx.DB, pkgdomain.NPM, p.Package), p.Tag, p.Version)
			bumpPublished(tx, w)
		}),
		statedb.Checked(checkNPMTagRemoved, func(tx statedb.Tx, w write.Write, p pkgdomain.NPMTagRemoved) {
			pkg := live(tx.DB, pkgdomain.NPM, p.Package)
			tx.Exec(`DELETE FROM package_tags WHERE package_id = ? AND name = ?`, pkg, p.Tag)
			tx.Exec(`UPDATE packages SET updated_at = ? WHERE id = ?`, ts(w), pkg)
		}),
	}
}

func checkNPMPublished(db statedb.DB, w write.Write, p pkgdomain.NPMVersionPublished) error {
	t, err := publishable(db, w, pkgdomain.NPM, p.Package)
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
	return t.checkSource(db, w, source)
}

// checkUnused is whether the package has never had the version. One that was
// deleted is refused by name: npm's own registry never takes a version twice, and
// GitHub's guide to restoring reads as if it might.
func (t target) checkUnused(db statedb.DB, p pkgdomain.NPMVersionPublished) error {
	if t.version(db, p.Version) != 0 {
		return fmt.Errorf("%w: version %s of %s", write.ErrExists, p.Version, p.Package)
	}
	if db.Has(`SELECT 1 FROM packages p JOIN package_versions pv ON pv.package_id = p.id WHERE p.owner_id = ? AND p.type = ? AND p.name = ? AND pv.name = ?`,
		t.owner, string(t.Kind), t.Name.Name, p.Version) {
		return pkgdomain.Declined("publishing version %s of %s, which was published before and deleted (K35)", p.Version, p.Package)
	}
	return nil
}

func applyNPMPublished(tx statedb.Tx, w write.Write, p pkgdomain.NPMVersionPublished) {
	contents := statedb.Must(pkgdomain.ReadNPM(p.Package, p.Version, p.Manifest))
	// Without the client's own spaces.
	manifest := statedb.Must(json.Marshal(p.Manifest))
	pkg, _ := insertVersion(tx, w, pkgdomain.NPM, p.Package, p.Version, contents.Description, contents.License)
	tx.Exec(`INSERT INTO npm_versions (version_id, manifest, digest, size, shasum, integrity) VALUES (?, ?, ?, ?, ?, ?)`,
		w.Seq, string(manifest), p.Tarball.Digest.String(), p.Tarball.Size, contents.Dist.Shasum, contents.Dist.Integrity)
	for _, tag := range p.PublishTags(pkg == w.Seq) {
		setTag(tx, w, pkg, tag, p.Version)
	}
	source, _ := contents.SourceRepo()
	linkPublished(tx, w, pkg, source)
	bumpPublished(tx, w)
}

func checkNPMTagSet(db statedb.DB, w write.Write, p pkgdomain.NPMTagSet) error {
	t, err := tagged(db, w, p.Package)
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

func checkNPMTagRemoved(db statedb.DB, w write.Write, p pkgdomain.NPMTagRemoved) error {
	t, err := tagged(db, w, p.Package)
	switch {
	case err != nil:
		return err
	case !db.Has(`SELECT 1 FROM package_tags WHERE package_id = ? AND name = ?`, t.id, p.Tag):
		return fmt.Errorf("%w: dist-tag %q of %s", write.ErrReference, p.Tag, p.Package)
	case p.Tag == npmdoc.LatestTag:
		return pkgdomain.Declined("removing %s from %s, which every npm package has (K36)", npmdoc.LatestTag, p.Package)
	}
	return nil
}

// tagged is the npm package whose dist-tags a write changes, if its actor may publish to it.
func tagged(db statedb.DB, w write.Write, name string) (target, error) {
	t, err := there(db, w, pkgdomain.NPM, name)
	if err == nil {
		err = t.require(db, w, pkgdomain.RoleWrite)
	}
	return t, err
}
