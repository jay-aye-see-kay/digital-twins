// Package pkgdomain is the event log's domain of GitHub Packages
// (docs/packages.md): what was published, and what a package's settings say. The
// packages, their versions and tags are the projection's to derive
// (internal/projection/pkgproj).
//
// An event names an image's bytes by digest (internal/blob), so the domain reads
// what an event means, its manifest and config, through a blob.Source. The
// projection reads the same through Read.
package pkgdomain

import (
	"errors"
	"fmt"

	"github.com/opencontainers/go-digest"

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
	// ErrManifest means a manifest isn't what it is said to be. Beside
	// eventlog.ErrInvalid.
	ErrManifest = errors.New("invalid manifest")
	// ErrManifestUnknown means an index names a manifest its package doesn't
	// have. Beside eventlog.ErrReference, as blob.ErrMissing is for a blob.
	ErrManifestUnknown = errors.New("manifest unknown")
)

// Event types.
const (
	TypeContainerManifestPushed eventlog.Type = "container_manifest_pushed"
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
	org      *orgdomain.Domain
	blobs    blob.Source
	packages map[packageKey]*pkg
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
	// versions are a container's manifests, and tags the version each is on.
	versions map[digest.Digest]version
	tags     map[string]digest.Digest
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
	id, size  int64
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
		ContainerManifestPushed{}, PackageLinked{}, PackageUnlinked{},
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
	}
}

// Missing implements eventlog.Completer: the digests of the blobs that aren't in
// the store, with their sizes.
func (d *Domain) Missing(p eventlog.Payload) []string {
	n, ok := p.(blob.Namer)
	if !ok {
		return nil
	}
	var out []string
	for _, r := range n.Blobs() {
		if errors.Is(d.blobs.Check(r), blob.ErrMissing) {
			out = append(out, fmt.Sprintf("%s (%d bytes)", r.Digest, r.Size))
		}
	}
	return out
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
