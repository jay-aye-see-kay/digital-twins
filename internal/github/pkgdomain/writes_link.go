package pkgdomain

import "github.com/jay-aye-see-kay/digital-twins/internal/write"

// PackageLinked is a package linked to a repository in its settings. A publish
// that links one says so in its labels instead. It gives no access: the package
// inherits the repository's only once its settings say so
// (PackageInheritanceChanged).
type PackageLinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// Repo is "owner/name", of the package's owner.
	Repo string `json:"repo"`
}

// WriteType implements write.Payload.
func (PackageLinked) WriteType() write.Type { return TypePackageLinked }

// PackageUnlinked is a package's link removed in its settings, and with it the
// access it inherited. Later publishes don't make it again.
type PackageUnlinked struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// WriteType implements write.Payload.
func (PackageUnlinked) WriteType() write.Type { return TypePackageUnlinked }
