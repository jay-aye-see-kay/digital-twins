package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/pkgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// containerHost is GitHub's container registry. A payload names it whatever the
// twin's own origin, as nothing asks a client to follow it (docs/packages.md#origins).
const containerHost = "ghcr.io"

// registryPackagePayload is registry_package's and package's, whose schemas differ in
// an npm manifest's members alone (npmMembers): a published version in its package, in a shape of the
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
	b := newObj().
		set("id", pkg.ID).set("name", pkg.Name).set("namespace", pkg.Owner.Login).
		set("html_url", packagePage(o, pkg.FullName())).
		set("created_at", timestamp(pkg.CreatedAt)).set("updated_at", timestamp(pkg.UpdatedAt)).
		set("owner", x.simpleUser(pkg.Owner))
	version := x.packageVersionPayload(o, pkg, v)
	if pkg.Kind == pkgdomain.NPM {
		err = s.npmVersionPayload(ctx, x, version, pkg, v, p.Event)
	} else {
		b.set("registry", containerRegistry(pkg.Owner.Login))
		err = s.containerVersionPayload(ctx, x, version, pkg, v, about.Tag)
	}
	if err != nil {
		return nil, err
	}
	return newObj().set(p.Event, b.set("package_version", version)), nil
}

// packageVersionPayload is what a payload's package_version has of any kind.
func (x *exchange) packageVersionPayload(o ownerPaths, pkg pkgproj.Package, v pkgproj.Version) *obj {
	b := newObj().set("id", v.ID).set("version", v.Name).set("name", v.Name)
	if v.Description != nil {
		b.set("description", *v.Description)
	}
	return b.set("html_url", x.versionObj(o, pkg.FullName(), v).vals["html_url"]).
		set("created_at", timestamp(v.CreatedAt)).set("updated_at", timestamp(v.UpdatedAt)).
		set("author", x.simpleUser(v.Publisher))
}

// What follows for a container is from the sample octokit/webhooks publishes
// ([sample] in docs/packages.md): somebody else's, of one image.

// containerRegistry is the registry a container's package is in.
func containerRegistry(owner string) *obj {
	return newObj().
		set("about_url", "https://docs.github.com/packages/learn-github-packages/introduction-to-github-packages").
		set("name", "GitHub CONTAINER registry").set("type", "CONTAINER").
		set("url", "https://CONTAINER.pkg.github.com/"+owner).set("vendor", "GitHub Inc")
}

// containerVersionPayload adds a container's own members to its version. One
// pushed by its digest has a tag with no name, and is named as if it had one.
func (s *service) containerVersionPayload(ctx context.Context, x *exchange, b *obj, pkg pkgproj.Package, v pkgproj.Version, tag string) error {
	if v.Description != nil {
		b.set("summary", *v.Description)
	}
	image := containerHost + "/" + orgdomain.Fold(pkg.Owner.Login) + "/" + pkg.Name + ":" + tag
	container := newObj().set("tag", newObj().set("name", tag).set("digest", v.Name))
	switch about, err := s.packages.Image(ctx, x.viewer, pkg.FullName(), v.ID); {
	case err != nil:
		return fmt.Errorf("payload image: %w", err)
	case about != nil && v.Container != nil:
		layers := make([]*obj, len(about.Layers))
		for i, l := range about.Layers {
			layers[i] = descriptorPayload(l)
		}
		if len(about.Labels) > 0 {
			container.set("labels", labelsPayload(about.Labels))
		}
		container.set("manifest", newObj().
			set("digest", v.Name).set("media_type", v.Container.MediaType).
			set("uri", "repositories/"+pkg.Owner.Login+"/"+pkg.Name+"/manifests/"+v.Name).
			set("size", v.Container.Size).
			set("config", descriptorPayload(about.Config)).
			set("layers", layers))
	}
	b.set("manifest", "").set("metadata", []any{}).set("container_metadata", container).
		set("package_files", []any{}).
		set("installation_command", "docker pull "+image).set("package_url", image)
	return nil
}

func descriptorPayload(d v1.Descriptor) *obj {
	return newObj().set("digest", d.Digest.String()).set("media_type", d.MediaType).set("size", d.Size)
}

// labelsPayload are an image's labels: those GitHub has a name for, of the ones
// it has, and all of them. The sample's revision is "" though the image has that
// label, so it is left out (K34).
func labelsPayload(labels map[string]string) *obj {
	b := newObj()
	for f := range strings.FieldsSeq(`description source image_url=url licenses`) {
		member, label, renamed := strings.Cut(f, "=")
		if !renamed {
			label = member
		}
		if value, ok := labels["org.opencontainers.image."+label]; ok {
			b.set(member, value)
		}
	}
	return b.set("all_labels", labels)
}
