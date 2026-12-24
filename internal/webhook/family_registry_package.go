package webhook

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// AboutPackage is what a registry_package or a package payload is about: the version that was
// published, by its ID, and the tag it was published under, "" for none.
type AboutPackage struct {
	Package   pkgdomain.Name
	VersionID int64
	Tag       string
}

// Why the twin can't make a registry_package or a package delivery (docs/packages.md#webhooks).
const (
	packageAgain    = "whether publishing the same thing again sends anything isn't documented (open question K6 in docs/packages.md)"
	packageRetagged = "what a tag put on a version that was there already sends, published or updated, isn't documented (open question K17 in docs/packages.md)"
	packageUnlinked = "who hears of a package linked to no repository isn't documented (open question K17 in docs/packages.md)"
)

// registryPackage is the registry_package event: a version published to a
// package's registry. A dist-tag that npm moves is in silent.
func registryPackage() Family { return Family{Event: "registry_package", Causes: packageCauses()} }

// packageCauses are the events that publish a version, for each of the two webhook
// events GitHub has for it.
func packageCauses() map[eventlog.Type]Rule {
	return map[eventlog.Type]Rule{
		pkgdomain.TypeContainerManifestPushed: after(func(ctx context.Context, t *Tick, p pkgdomain.ContainerManifestPushed) error {
			return t.owePublished(ctx, pkgdomain.Container, p.Package, p.Manifest.Digest.String(), p.Tag)
		}),
		// Its payload has no place for a dist-tag.
		pkgdomain.TypeNPMVersionPublished: after(func(ctx context.Context, t *Tick, p pkgdomain.NPMVersionPublished) error {
			return t.owePublished(ctx, pkgdomain.NPM, p.Package, p.Version, "")
		}),
	}
}

// owePublished owes a version's publish to the webhooks on the package's linked
// repository. The renderer withholds it from one that may not be able to read the
// package (K5).
func (t *Tick) owePublished(ctx context.Context, kind pkgdomain.Kind, name, version, tag string) error {
	n, err := pkgdomain.ParseName(kind, name)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	did, err := t.Packages.Published(ctx, n, version, t.Event.Seq)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	notice := Notice{Action: "published", To: Owner(n.Owner), About: AboutPackage{Package: n, VersionID: did.VersionID, Tag: tag}}
	if did.RepoID != nil {
		notice.To = Repository(*did.RepoID)
	}
	switch {
	case !did.New && did.Tagged:
		notice.Action, notice.Withheld = "", packageRetagged
	case !did.New:
		notice.Action, notice.Withheld = "", packageAgain
	case did.RepoID == nil:
		notice.Withheld = packageUnlinked
	}
	return t.Owe(ctx, notice)
}
