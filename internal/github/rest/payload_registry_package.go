package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// containerHost is GitHub's container registry. A payload names it whatever the
// twin's own origin, as nothing asks a client to follow it (docs/packages.md#origins).
const containerHost = "ghcr.io"

// registryPackagePayload is a published version in its package, in a shape of the
// webhook's own: what it shares with REST has REST's values. What no document
// gives a value for is left out (webhooktest/omitted.txt, open question K34).
func registryPackagePayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutPackage)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	n := about.Package
	pkg, err := s.packages.Package(ctx, x.viewer, n)
	if errors.Is(err, pkgdomain.ErrDeclined) {
		return nil, x.notImplemented("whether an App hears of a package that doesn't inherit its repository's access (K5 in docs/packages.md)")
	}
	if err != nil {
		return nil, fmt.Errorf("payload package: %w", err)
	}
	v, err := s.packages.VersionByID(ctx, x.viewer, n, about.VersionID)
	if err != nil {
		return nil, fmt.Errorf("payload package version: %w", err)
	}
	o := ownerPaths{login: pkg.Owner.Login, api: packagesPath(pkg.Owner.Kind, pkg.Owner.Login)}
	version, err := x.packageVersionPayload(o, pkg, v, about.Tag)
	if err != nil {
		return nil, err
	}
	return newObj().set("registry_package", newObj().
		set("id", pkg.ID).set("name", pkg.Name).set("namespace", pkg.Owner.Login).
		set("html_url", packagePage(o, pkg.FullName())).
		set("created_at", timestamp(pkg.CreatedAt)).set("updated_at", timestamp(pkg.UpdatedAt)).
		set("owner", x.simpleUser(pkg.Owner)).
		set("package_version", version)), nil
}

// packageVersionPayload is a payload's package_version. Card 216 adds npm's kind,
// with npm_metadata for container_metadata.
func (x *exchange) packageVersionPayload(o ownerPaths, pkg pkgproj.Package, v pkgproj.Version, tag string) (*obj, error) {
	if pkg.Kind != pkgdomain.Container {
		return nil, x.notImplemented(fmt.Sprintf("a webhook for a package of type %q", pkg.Kind))
	}
	image := containerHost + "/" + orgdomain.Fold(pkg.Owner.Login) + "/" + pkg.Name
	container := newObj()
	if tag == "" {
		image += "@" + v.Name
	} else {
		image += ":" + tag
		container.set("tag", newObj().set("name", tag).set("digest", v.Name))
	}
	rest := x.versionObj(o, pkg.FullName(), v)
	b := newObj().set("id", v.ID).set("version", v.Name).set("name", v.Name)
	if v.Description != nil {
		b.set("description", *v.Description)
	}
	return b.set("html_url", rest.vals["html_url"]).
		set("created_at", timestamp(v.CreatedAt)).set("updated_at", timestamp(v.UpdatedAt)).
		set("author", x.simpleUser(v.Publisher)).
		set("container_metadata", container).
		set("installation_command", "docker pull "+image).
		set("package_url", image), nil
}
