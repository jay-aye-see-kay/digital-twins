package pkgdomain

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Deleting and restoring (docs/packages.md#deleting-and-restoring). What is
// deleted keeps its bytes in the blob store and all it had here, so a restore
// brings it back whole.

const (
	// RestoreWindow is how long what was deleted can be restored.
	RestoreWindow = 30 * 24 * time.Hour
	// MaxDeletableDownloads is the most a public version may have been downloaded
	// and still be deleted.
	MaxDeletableDownloads = 5000
)

// PackageDeleted is an administrator deleting a package with all its versions.
// Its name is free at once: a push there makes another package.
type PackageDeleted struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageDeleted) EventType() eventlog.Type { return TypePackageDeleted }

// PackageRestored is an administrator of a deleted package undoing that.
type PackageRestored struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageRestored) EventType() eventlog.Type { return TypePackageRestored }

// PackageVersionDeleted is an administrator deleting one version of a package,
// with the tags it has.
type PackageVersionDeleted struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// Version is its name: a container's digest, or npm's version.
	Version string `json:"version"`
}

// EventType implements eventlog.Payload.
func (PackageVersionDeleted) EventType() eventlog.Type { return TypePackageVersionDeleted }

// PackageVersionRestored is an administrator undoing that, tags and all.
type PackageVersionRestored struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	Version string `json:"version"`
	// VersionID says which, where several deleted versions have the name: one
	// published again after it was deleted, and deleted again. 0 is the only one.
	VersionID int64 `json:"version_id,omitempty"`
}

// EventType implements eventlog.Payload.
func (PackageVersionRestored) EventType() eventlog.Type { return TypePackageVersionRestored }

// PackageDownloadsRecorded is the harness saying how often a version has been
// downloaded in all: the twin counts no pull, and only a delete feels it.
type PackageDownloadsRecorded struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	Version string `json:"version"`
	// Downloads is the total so far, which only rises.
	Downloads int64 `json:"downloads"`
}

// EventType implements eventlog.Payload.
func (PackageDownloadsRecorded) EventType() eventlog.Type { return TypePackageDownloadsRecorded }
