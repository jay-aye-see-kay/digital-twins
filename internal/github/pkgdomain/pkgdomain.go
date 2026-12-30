// Package pkgdomain is what is written to GitHub Packages (docs/packages.md): what was
// published, what a package's settings say, and the rules that need no more than facts given
// to them. The packages, their versions and tags are rows, and so what a write is held to and
// changes is internal/github/pkgdb's.
//
// A write names an image's bytes by digest (internal/blob), so what it means, its manifest and
// config, is read through a blob.Source (Read). An npm version's manifest is in its write, and
// is read by ReadNPM.
package pkgdomain

import (
	"errors"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Sentinel errors, each beside one of package write's.
var (
	// ErrDeclined means GitHub may well take this and the twin doesn't, as
	// nothing says what it would do or the twin doesn't model it: a registry
	// answers "not implemented", not an error of GitHub's. Beside
	// write.ErrInvalid.
	ErrDeclined = errors.New("not implemented by the twin")
	// ErrManifest means a manifest, a container's or an npm version's, isn't what
	// it is said to be. Beside
	// write.ErrInvalid.
	ErrManifest = errors.New("invalid manifest")
	// ErrManifestUnknown means an index names a manifest its package doesn't
	// have. Beside write.ErrReference, as blob.ErrMissing is for a blob.
	ErrManifestUnknown = errors.New("manifest unknown")
	// ErrTooLarge means a tarball is larger than its registry takes. Beside
	// write.ErrInvalid.
	ErrTooLarge = errors.New("too large for the registry")
)

// Write types.
const (
	TypeContainerManifestPushed write.Type = "container_manifest_pushed"
	TypeNPMVersionPublished     write.Type = "npm_version_published"
	TypeNPMTagSet               write.Type = "npm_tag_set"
	TypeNPMTagRemoved           write.Type = "npm_tag_removed"
	TypePackageLinked           write.Type = "package_linked"
	TypePackageUnlinked         write.Type = "package_unlinked"

	TypePackageVisibilityChanged  write.Type = "package_visibility_changed"
	TypePackageAccessGranted      write.Type = "package_access_granted"
	TypePackageAccessRemoved      write.Type = "package_access_removed"
	TypePackageInheritanceChanged write.Type = "package_inheritance_changed"
	TypeOrgPackageSettingsChanged write.Type = "org_package_settings_changed"

	TypePackageDeleted           write.Type = "package_deleted"
	TypePackageRestored          write.Type = "package_restored"
	TypePackageVersionDeleted    write.Type = "package_version_deleted"
	TypePackageVersionRestored   write.Type = "package_version_restored"
	TypePackageDownloadsRecorded write.Type = "package_downloads_recorded"
)

// Payloads are the content of every type of write of the package domain.
func Payloads() []write.Payload {
	return []write.Payload{
		ContainerManifestPushed{}, NPMVersionPublished{}, NPMTagSet{}, NPMTagRemoved{}, PackageLinked{}, PackageUnlinked{},
		PackageVisibilityChanged{}, PackageAccessGranted{}, PackageAccessRemoved{}, PackageInheritanceChanged{}, OrgPackageSettingsChanged{},
		PackageDeleted{}, PackageRestored{}, PackageVersionDeleted{}, PackageVersionRestored{}, PackageDownloadsRecorded{},
	}
}
