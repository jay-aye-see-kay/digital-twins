// Package pkgdomain is what is written to GitHub Packages (docs/packages.md): what was
// published, what a package's settings say, and the rules that need no more than facts given
// to them. The packages, their versions and tags are rows, and so what a write is held to and
// changes is internal/projection/pkgproj's.
//
// A write names an image's bytes by digest (internal/blob), so what it means, its manifest and
// config, is read through a blob.Source (Read). An npm version's manifest is in its write, and
// is read by ReadNPM.
package pkgdomain

import (
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

// Payloads are the content of every type of write of the package domain.
func Payloads() []eventlog.Payload {
	return []eventlog.Payload{
		ContainerManifestPushed{}, NPMVersionPublished{}, NPMTagSet{}, NPMTagRemoved{}, PackageLinked{}, PackageUnlinked{},
		PackageVisibilityChanged{}, PackageAccessGranted{}, PackageAccessRemoved{}, PackageInheritanceChanged{}, OrgPackageSettingsChanged{},
		PackageDeleted{}, PackageRestored{}, PackageVersionDeleted{}, PackageVersionRestored{}, PackageDownloadsRecorded{},
	}
}
