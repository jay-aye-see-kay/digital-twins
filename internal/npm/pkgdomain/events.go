package pkgdomain

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// TypeVersionPublished is the event of a publish. The others are in changes.go.
const TypeVersionPublished eventlog.Type = "version_published"

// The most that a publish may have. npm gives no size: it has refused a tarball of 229.9 MB
// (docs/npm.md, Q16), so what is under that is the twin's guess, as is the other.
const (
	MaxTarball  = 200 << 20 // what a tarball has to be smaller than
	MaxManifest = 4 << 20
)

// VersionPublished is a version of a package being published, with its tarball. The first
// of a name makes the package. Its actor is a user.
type VersionPublished struct {
	// Package is the whole name: "@acme/web", or "web".
	Package string `json:"package"`
	Version string `json:"version"`
	// Manifest is the version's package.json as npm's client sent it, with its dist.
	Manifest json.RawMessage `json:"manifest"`
	// Tags are the dist-tags it is published under, none being npmdoc.LatestTag. One that
	// is on another version moves here.
	Tags    []string `json:"tags,omitempty"`
	Tarball blob.Ref `json:"tarball"`
	// Access is what npm publish --access says, "" for nothing: a new package is then
	// Restricted if it has a scope [D13], and one that is there stays as it is [C].
	Access Access `json:"access,omitempty"`
}

// EventType implements eventlog.Payload.
func (VersionPublished) EventType() eventlog.Type { return TypeVersionPublished }

// Blobs implements blob.Namer.
func (p VersionPublished) Blobs() []blob.Ref { return []blob.Ref{p.Tarball} }

// Under are the tags that the publish puts on its version. A package's first version has
// npmdoc.LatestTag whatever it asks for: every package has one [R2].
func (p VersionPublished) Under(first bool) []string {
	if len(p.Tags) == 0 || first && !slices.Contains(p.Tags, npmdoc.LatestTag) {
		return append(slices.Clone(p.Tags), npmdoc.LatestTag)
	}
	return p.Tags
}

// Becomes is the access that the package has after the publish, given what it had, ""
// for a new one.
func (p VersionPublished) Becomes(had Access) Access {
	if name, _ := npmdoc.ParseName(p.Package); had == "" && p.Access == "" && name.Scope == "" {
		return Public
	}
	return cmp.Or(p.Access, had, Restricted)
}

func (p VersionPublished) check(db projection.DB, ev eventlog.Event, tarballs *Tarballs) error {
	if !orgdomain.IsUser(db, ev.Actor) {
		return fmt.Errorf("%w: a version is published by a user, and %q is none", eventlog.ErrReference, ev.Actor)
	}
	if err := MayPublish(db, ev.Actor, p.Package); err != nil {
		return err
	}
	if err := p.checkAccess(db, ev.Actor); err != nil {
		return err
	}
	if err := p.checkVersion(); err != nil {
		return err
	}
	name, _ := npmdoc.ParseName(p.Package)
	if _, there := Published(db, p.Package, p.Version); there {
		return fmt.Errorf("%w: %w: %s@%s", eventlog.ErrExists, ErrPublished, p.Package, p.Version)
	}
	if other := Similar(db, name); other != "" {
		return fmt.Errorf("%w: %w: %s, to %s", eventlog.ErrNotAllowed, ErrSimilar, name, other)
	}
	return p.checkContents(db, tarballs)
}

func (p VersionPublished) checkAccess(db projection.DB, user string) error {
	switch p.Access {
	case "", Public, Restricted:
	default:
		return fmt.Errorf("%w: the access %q is neither public nor restricted", eventlog.ErrInvalid, p.Access)
	}
	name, _ := npmdoc.ParseName(p.Package)
	had := accessOf(db, p.Package)
	becomes := p.Becomes(had)
	switch {
	case becomes == had:
		return nil
	case name.Scope == "" && becomes == Restricted:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrUnscoped, name)
	case had != "" && user != name.Scope && orgdomain.RoleOf(db, name.Scope, user) != orgdomain.Owner:
		// "You must be the owner of the user account or organization" [D19].
		return fmt.Errorf("%w: %w: making %s %s takes an owner of %q", eventlog.ErrNotAllowed, ErrPermission, name, becomes, name.Scope)
	case becomes == Restricted && !orgdomain.Pays(db, name.Scope):
		return fmt.Errorf("%w: %w: %q", eventlog.ErrNotAllowed, ErrPlan, name.Scope)
	}
	return nil
}

func (p VersionPublished) checkVersion() error {
	switch npmdoc.CheckVersion(p.Version) {
	case npmdoc.VersionGood:
	case npmdoc.VersionBuild:
		return fmt.Errorf("%w: %w: a version with build metadata, %q, which npm's client takes off", eventlog.ErrInvalid, ErrNotImplemented, p.Version)
	case npmdoc.VersionNumber, npmdoc.VersionNotSemantic:
		return fmt.Errorf("%w: %q is no semantic version", eventlog.ErrInvalid, p.Version)
	}
	for i, tag := range p.Tags {
		if err := checkTag(tag); err != nil {
			return err
		}
		if slices.Contains(p.Tags[:i], tag) {
			return fmt.Errorf("%w: the tag %q is given twice", eventlog.ErrInvalid, tag)
		}
	}
	return nil
}

// checkContents holds the manifest and the tarball against each other.
func (p VersionPublished) checkContents(db projection.DB, tarballs *Tarballs) error {
	if len(p.Manifest) > MaxManifest {
		return fmt.Errorf("%w: %w: a manifest of %d bytes", eventlog.ErrInvalid, ErrTooLarge, len(p.Manifest))
	}
	m, refused := npmdoc.ReadManifest(p.Manifest, p.Package, p.Version)
	if refused != nil {
		return manifestRefusal(*refused)
	}
	dist, refused := m.Dist()
	if refused != nil {
		return manifestRefusal(*refused)
	}
	if p.Tarball.Size >= MaxTarball {
		return fmt.Errorf("%w: %w: %d bytes", eventlog.ErrInvalid, ErrTooLarge, p.Tarball.Size)
	}
	contents, err := tarballs.Read(blob.In(db), p.Tarball)
	if err != nil {
		return err
	}
	if contents.Dist != dist {
		return fmt.Errorf("%w: %w: its tarball is %s and %s, and its dist says %s and %s", eventlog.ErrInvalid, ErrManifest,
			contents.Shasum, contents.Integrity, dist.Shasum, dist.Integrity)
	}
	return nil
}

func manifestRefusal(r npmdoc.ManifestRefusal) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrManifest, fmt.Sprintf(format, args...))
	}
	// npm's client always sends both hashes. What npm does without them isn't known.
	unknown := func(what string) error {
		return fmt.Errorf("%w: %w: a publish whose manifest has %s", eventlog.ErrInvalid, ErrNotImplemented, what)
	}
	switch r.Reason {
	case npmdoc.ManifestNotUTF8:
		return bad("it isn't UTF-8")
	case npmdoc.ManifestNull:
		return bad("%s isn't an object", r.Got)
	case npmdoc.ManifestOther:
		return bad("its %s is %s, and it is published as %q", r.Member, cmp.Or(r.Got, "null"), r.Want)
	case npmdoc.ManifestNoDist:
		return unknown("no dist")
	case npmdoc.ManifestNoHash:
		return unknown("a dist without its shasum or its integrity")
	case npmdoc.ManifestIntegrity:
		return unknown("an integrity that isn't one sha512")
	case npmdoc.ManifestShasum:
		return bad("its shasum %q isn't a SHA-1", r.Got)
	case npmdoc.ManifestIntegrityHash:
		return bad("its integrity %q isn't a SHA-512", r.Got)
	case npmdoc.ManifestMalformed, npmdoc.ManifestNotText, npmdoc.ManifestRepository: // the last two aren't asked for
	}
	return bad("%v", r.Err)
}

// apply writes the version, and the package if it is the first.
func (p VersionPublished) apply(tx projection.Tx, ev eventlog.Event, tarballs *Tarballs) error {
	contents, err := tarballs.Read(blob.In(tx.DB), p.Tarball)
	if err != nil {
		return err
	}
	had, id := accessOf(tx.DB, p.Package), ev.Seq
	if had == "" {
		p.newPackage(tx, ev)
	} else {
		id = touch(tx, ev, p.Package)
		tx.Exec(`UPDATE packages SET access = ? WHERE id = ?`, string(p.Becomes(had)), id)
	}
	tags := p.Under(had == "")
	f := facts{contents: contents, latest: slices.Contains(tags, npmdoc.LatestTag)}
	tx.Get(`SELECT name, email FROM users WHERE name = ?`, []any{ev.Actor}, &f.publisher.Name, &f.publisher.Email)
	people, err := PeopleOf(tx.Context(), tx, id)
	if err != nil {
		return err
	}
	f.maintainers = Maintainers(people)
	manifest, readme, err := shown(p, f)
	if err != nil {
		return err
	}
	full, short, err := pieces(manifest)
	if err != nil {
		return err
	}
	tx.Exec(`INSERT INTO versions (id, package_id, version, published_at, changed, full_text, full_at, short_text, short_at, readme, deprecated, digest, md5)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.Seq, id, p.Version, projection.FormatTime(ev.At), ev.Seq, full.Text, full.At, short.Text, short.At, readme, deprecation(p.Manifest), p.Tarball.Digest.String(), contents.MD5)
	for _, tag := range tags {
		putTag(tx, id, tag, p.Version)
	}
	return nil
}

func (p VersionPublished) newPackage(tx projection.Tx, ev eventlog.Event) {
	at := projection.FormatTime(ev.At)
	name, _ := npmdoc.ParseName(p.Package)
	var alike any
	if name.Scope == "" {
		alike = bare(name)
	}
	tx.Exec(`INSERT INTO packages (id, name, scope, bare, access, created_at, modified_at, rev, changes, changed) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`,
		ev.Seq, p.Package, name.Scope, alike, string(p.Becomes("")), at, at, revision("", p.Package, 1, ev), ev.Seq)
	if orgdomain.IsOrg(tx.DB, name.Scope) { // an organisation's new package is its developers' [D15]
		orgdomain.SetAccess(tx, name.Scope, orgdomain.Developers, p.Package, orgdomain.ReadWrite)
		return
	}
	tx.Exec(`INSERT INTO package_users (package_id, user_id, permission) SELECT ?, id, ? FROM users WHERE name = ?`, ev.Seq, string(orgdomain.ReadWrite), ev.Actor)
}
