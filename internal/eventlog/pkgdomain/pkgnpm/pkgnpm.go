// Package pkgnpm publishes small npm packages (npmpack) to GitHub's registry, as the
// event of each, for stories and tests (docs/packages.md#seeding).
package pkgnpm

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc/npmpack"
)

// What a Package is made of.
type (
	// Field is a member of a package.json.
	Field = npmdoc.Member
	// File is a file of a package, its path from the package's root.
	File = npmpack.File
)

// Package is a version to publish. Its name is with its scope: "@acme/web".
type Package npmpack.Package

// Publish is the publish of the package, as npm's client sends one, with the
// dist-tags given.
func (p Package) Publish(tags ...string) (pkgdomain.NPMVersionPublished, error) {
	packed, err := npmpack.Package(p).Pack("http://npm.pkg.github.com")
	if err != nil {
		return pkgdomain.NPMVersionPublished{}, fmt.Errorf("npm package: %w", err)
	}
	return pkgdomain.NPMVersionPublished{Package: p.Name, Version: p.Version, Manifest: packed.Manifest, Tags: tags, Tarball: blob.NewRef(packed.Tarball)}, nil
}
