// Package pkgdomain is the event log's domain of GitHub Packages
// (docs/packages.md): what was published, and what a package's settings say. The
// packages, their versions and tags are the projection's to derive
// (internal/projection/pkgproj).
//
// An event names an image's bytes by digest (internal/blob), so the domain reads
// what an event means, its manifest and config, through a blob.Source. The
// projection reads the same through Read. An npm version's manifest is in its
// event, and is read by ReadNPM.
package pkgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Sentinel errors, each beside one of the event log's.
var (
	// ErrDeclined means GitHub may well take this and the twin doesn't, as
	// nothing says what it would do or the twin doesn't model it: a registry
	// answers "not implemented", not an error of GitHub's. Beside
	// eventlog.ErrInvalid.
	ErrDeclined = errors.New("not implemented by the twin")
	// ErrManifest means a manifest, a container's or an npm version's, isn't what
	// it is said to be. Beside
	// eventlog.ErrInvalid.
	ErrManifest = errors.New("invalid manifest")
	// ErrManifestUnknown means an index names a manifest its package doesn't
	// have. Beside eventlog.ErrReference, as blob.ErrMissing is for a blob.
	ErrManifestUnknown = errors.New("manifest unknown")
	// ErrTooLarge means a tarball is larger than its registry takes. Beside
	// eventlog.ErrInvalid.
	ErrTooLarge = errors.New("too large for the registry")
)

// Event types.
const (
	TypeContainerManifestPushed eventlog.Type = "container_manifest_pushed"
	TypeNPMVersionPublished     eventlog.Type = "npm_version_published"
	TypeNPMTagSet               eventlog.Type = "npm_tag_set"
	TypeNPMTagRemoved           eventlog.Type = "npm_tag_removed"
	TypePackageLinked           eventlog.Type = "package_linked"
	TypePackageUnlinked         eventlog.Type = "package_unlinked"

	TypePackageVisibilityChanged  eventlog.Type = "package_visibility_changed"
	TypePackageAccessGranted      eventlog.Type = "package_access_granted"
	TypePackageAccessRemoved      eventlog.Type = "package_access_removed"
	TypePackageInheritanceChanged eventlog.Type = "package_inheritance_changed"
	TypeOrgPackageSettingsChanged eventlog.Type = "org_package_settings_changed"

	TypePackageDeleted           eventlog.Type = "package_deleted"
	TypePackageRestored          eventlog.Type = "package_restored"
	TypePackageVersionDeleted    eventlog.Type = "package_version_deleted"
	TypePackageVersionRestored   eventlog.Type = "package_version_restored"
	TypePackageDownloadsRecorded eventlog.Type = "package_downloads_recorded"
)

// Domain is the package domain. Create one with New.
type Domain struct {
	onPublished []func(ev eventlog.Event, repo string)
	org         *orgdomain.Domain
	blobs       blob.Source
	packages    map[packageKey]*pkg
	// deleted are the packages that had each name, in the order they were
	// deleted, those too old to restore included.
	deleted map[packageKey][]deletedPackage
	// settings are the organisations' that changed theirs, by ID.
	settings map[int64]OrgSettings
}

// packageKey is a package's identity: its owner by ID, its kind and its name.
type packageKey struct {
	owner int64
	kind  Kind
	name  string
}

type pkg struct {
	// versions are by name, a container's digest or npm's version, and tags have
	// the version each is on.
	versions map[string]version
	tags     map[string]string
	// deleted are its deleted versions, in the order they were.
	deleted []deletedVersion
	// linked is whether it has ever been linked, after which a publish doesn't
	// link it. repo is the repository, if it still is: its name, and its ID, which
	// tells it from a later one of the same name.
	linked bool
	repo   string
	repoID int64
	// inherits is whether the linked repository's access is the package's, which
	// means nothing while there is none.
	inherits   bool
	visibility Visibility
	// publisher published it first, by login.
	publisher string
	// users and teams are the grants, by ID.
	users, teams map[int64]Role
}

type version struct {
	id int64
	// size is a container's manifest's.
	size      int64
	downloads int64
}

// New returns an empty package domain. It asks org who owns what, and blobs for
// what events name.
func New(org *orgdomain.Domain, blobs blob.Source) *Domain {
	return &Domain{org: org, blobs: blobs, packages: map[packageKey]*pkg{}, deleted: map[packageKey][]deletedPackage{}, settings: map[int64]OrgSettings{}}
}

var _ eventlog.Completer = (*Domain)(nil)

type payload interface {
	eventlog.Payload
	check(d *Domain, ev eventlog.Event) error
	apply(d *Domain, ev eventlog.Event)
}

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{
		ContainerManifestPushed{}, NPMVersionPublished{}, NPMTagSet{}, NPMTagRemoved{}, PackageLinked{}, PackageUnlinked{},
		PackageVisibilityChanged{}, PackageAccessGranted{}, PackageAccessRemoved{}, PackageInheritanceChanged{}, OrgPackageSettingsChanged{},
		PackageDeleted{}, PackageRestored{}, PackageVersionDeleted{}, PackageVersionRestored{}, PackageDownloadsRecorded{},
	}
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	p, ok := ev.Payload.(payload)
	if !ok {
		return fmt.Errorf("%w: %T is not a package event", eventlog.ErrInvalid, ev.Payload)
	}
	if !d.org.ActorExists(ev.Actor) {
		return fmt.Errorf("%w: actor %q", eventlog.ErrReference, ev.Actor)
	}
	if err := d.org.CheckActing(ev); err != nil {
		return err //nolint:wrapcheck // the organisation domain's refusal, already an event log error
	}
	return p.check(d, ev)
}

// Apply implements eventlog.Domain.
func (d *Domain) Apply(ev eventlog.Event) {
	if p, ok := ev.Payload.(payload); ok {
		p.apply(d, ev)
		d.tellPublished(ev)
	}
}

// OnPublished registers f to run as a new version of a package is published that is linked to
// a repository, by the repository's name.
func (d *Domain) OnPublished(f func(ev eventlog.Event, repo string)) *Domain {
	d.onPublished = append(d.onPublished, f)
	return d
}

func (d *Domain) tellPublished(ev eventlog.Event) {
	var pk *pkg
	switch p := ev.Payload.(type) {
	case ContainerManifestPushed:
		pk = d.find(Container, p.Package)
	case NPMVersionPublished:
		pk = d.find(NPM, p.Package)
	}
	if pk == nil || pk.repo == "" {
		return
	}
	for _, v := range pk.versions {
		if v.id == ev.Seq {
			for _, f := range d.onPublished {
				f(ev, pk.repo)
			}
		}
	}
}

// Missing implements eventlog.Completer: the digests of the blobs that aren't in
// the store, with their sizes.
func (d *Domain) Missing(p eventlog.Payload) []string {
	return blob.Missing(d.blobs, p)
}

// checkBlob is whether a blob is there, as an event log error.
func (d *Domain) checkBlob(r blob.Ref) error {
	switch err := d.blobs.Check(r); {
	case err == nil:
		return nil
	case errors.Is(err, blob.ErrMissing):
		return fmt.Errorf("%w: %w", eventlog.ErrReference, err)
	default:
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
}

// keyOf is the key of a name whose owner exists.
func (d *Domain) keyOf(n Name) (packageKey, bool) {
	id, ok := d.org.AccountID(n.Owner)
	return packageKey{owner: id, kind: n.Kind, name: n.Name}, ok
}

// writable is the key of the package a payload publishes to, if the event's actor
// may: with write on one that is there, or by the rule for a new one.
func (d *Domain) writable(ev eventlog.Event, kind Kind, name string) (Name, packageKey, error) {
	n, key, err := d.named(kind, name)
	if err != nil {
		return Name{}, packageKey{}, err
	}
	if p := d.packages[key]; p != nil {
		return n, key, d.require(ev, n, p, RoleWrite)
	}
	return n, key, d.checkNew(ev, n, key.owner)
}

// administered is the package a payload changes the settings of, if it is there
// and the event's actor administers it.
func (d *Domain) administered(ev eventlog.Event, kind Kind, name string) (Name, *pkg, error) {
	n, key, err := d.named(kind, name)
	if err != nil {
		return Name{}, nil, err
	}
	p := d.packages[key]
	if p == nil {
		return Name{}, nil, noPackage(kind, name)
	}
	return n, p, d.require(ev, n, p, RoleAdmin)
}

// named is the name and key of a payload's package, whose owner has to exist.
func (d *Domain) named(kind Kind, name string) (Name, packageKey, error) {
	n, err := ParseName(kind, name)
	if err != nil {
		return Name{}, packageKey{}, err
	}
	key, ok := d.keyOf(n)
	if !ok {
		return Name{}, packageKey{}, fmt.Errorf("%w: package owner %q", eventlog.ErrReference, n.Owner)
	}
	return n, key, nil
}

// find is the package a checked payload names, nil if there is none yet.
func (d *Domain) find(kind Kind, name string) *pkg {
	n, err := ParseName(kind, name)
	if err != nil {
		return nil
	}
	key, _ := d.keyOf(n)
	return d.packages[key]
}

// published is the package a checked payload publishes to, made if it is new, and
// its owner's ID.
func (d *Domain) published(ev eventlog.Event, kind Kind, name string) (p *pkg, owner int64) {
	n, err := ParseName(kind, name)
	if err != nil {
		return nil, 0
	}
	key, _ := d.keyOf(n)
	p = d.packages[key]
	if p == nil {
		p = &pkg{
			versions: map[string]version{}, tags: map[string]string{}, visibility: d.newVisibility(ev), publisher: ev.Actor,
			users: map[int64]Role{}, teams: map[int64]Role{},
		}
		d.packages[key] = p
	}
	return p, key.owner
}

func (d *Domain) newVisibility(ev eventlog.Event) Visibility {
	repo, ok := d.org.JobRepo(ev)
	info, _ := d.org.Repo(repo)
	return NewVisibility(ok, !info.Private)
}

// VersionTags are the versions of a package by name, each with its tags in byte
// order, as the projection has them. A package that isn't there has none.
func (d *Domain) VersionTags(n Name) map[string][]string {
	key, _ := d.keyOf(n)
	p := d.packages[key]
	if p == nil {
		return nil
	}
	out := map[string][]string{}
	for name := range p.versions {
		out[name] = p.tagsOf(name)
	}
	return out
}

// checkSource refuses a publish whose source, "owner/name" or "" for none, would
// link the package to a repository in a way nothing documents
// (docs/packages.md#open-questions, K1). One that names no repository there is
// links nothing.
func (d *Domain) checkSource(ev eventlog.Event, n Name, source string) error {
	if repo, ok := d.org.JobRepo(ev); ok {
		if source != "" && !d.org.RepoExists(source) {
			source = ""
		}
		_, err := JobSource(repo, source)
		return err
	}
	if source == "" || !d.org.RepoExists(source) {
		return nil
	}
	return d.checkRepo(ev, n, source)
}

// linkPublished links a package that never was to the repository its publish
// names, "" for none.
func (d *Domain) linkPublished(ev eventlog.Event, p *pkg, owner int64, source string) {
	if repo, ok := d.org.JobRepo(ev); ok {
		source = repo
	}
	if !p.linked && source != "" {
		d.link(p, source, len(p.users)+len(p.teams) == 0 && d.settingsOf(owner).InheritAccess)
	}
}

// linkedTo is the repository a package is linked to now, "" for none. One that
// was deleted has let it go.
func (d *Domain) linkedTo(p *pkg) string {
	if r, ok := d.org.Repo(p.repo); ok && r.ID == p.repoID {
		return p.repo
	}
	return ""
}

// link links a package to a repository. Only a publish makes it inherit, unless
// the organisation turned that off or somebody has been given access already
// (believed: grants aren't overwritten by a label).
func (d *Domain) link(p *pkg, repo string, inherits bool) {
	if r, ok := d.org.Repo(repo); ok {
		p.linked, p.repo, p.repoID, p.inherits = true, r.FullName, r.ID, inherits
	}
}
