package pkgdomain

import (
	"fmt"

	"github.com/opencontainers/go-digest"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// ContainerManifestPushed is a manifest published to the container registry: the
// PUT that ends a push. The first to a name makes the package. One that is there
// already may be pushed again, as GitHub is asked again.
type ContainerManifestPushed struct {
	// Package is the owner and the name: "acme/api/web".
	Package string `json:"package"`
	// Tag is what it was pushed as, "" for one pushed by its digest. A tag on
	// another version moves here.
	Tag string `json:"tag,omitempty"`
	// MediaType is the type it was pushed as.
	MediaType string   `json:"media_type"`
	Manifest  blob.Ref `json:"manifest"`
	// Layers are the blobs an image's manifest names, each once, in its order:
	// the config, then the layers. An index has none: what it names are versions
	// of the package, which were pushed before it.
	Layers []blob.Ref `json:"blobs,omitempty"`
}

// EventType implements eventlog.Payload.
func (ContainerManifestPushed) EventType() eventlog.Type { return TypeContainerManifestPushed }

// Blobs implements blob.Namer.
func (p ContainerManifestPushed) Blobs() []blob.Ref {
	return append([]blob.Ref{p.Manifest}, p.Layers...)
}

func (p ContainerManifestPushed) check(d *Domain, ev eventlog.Event) error {
	n, key, err := d.writable(ev, Container, p.Package)
	if err != nil {
		return err
	}
	if p.Tag != "" && !ValidTag(p.Tag) {
		return fmt.Errorf("%w: tag %q", eventlog.ErrInvalid, p.Tag)
	}
	for _, r := range p.Blobs() {
		if err := d.checkBlob(r); err != nil {
			return err
		}
	}
	c, err := Read(p, d.blobs)
	if err != nil {
		return err
	}
	pk := d.packages[key]
	if err := p.checkNames(c, pk); err != nil {
		return err
	}
	if pk != nil && pk.linked {
		return nil
	}
	return d.checkSource(ev, n, c)
}

// checkNames is whether the event has the blobs its manifest names, and pk (nil
// for a new package) the manifests an index does.
func (p ContainerManifestPushed) checkNames(c Contents, pk *pkg) error {
	if !c.Index {
		if len(p.Layers) != len(c.Names) {
			return badManifest("it names %d blobs, and the event %d", len(c.Names), len(p.Layers))
		}
		for i, want := range c.Names {
			if got := p.Layers[i]; got.Digest != want.Digest || got.Size != want.Size {
				return badManifest("it names %s (%d bytes) where the event has %s (%d bytes)", want.Digest, want.Size, got.Digest, got.Size)
			}
		}
		return nil
	}
	if len(p.Layers) != 0 {
		return badManifest("an index names no blobs, and the event has %d", len(p.Layers))
	}
	for _, want := range c.Names {
		var (
			size int64
			ok   bool
		)
		if pk != nil {
			size, ok = pk.versions[want.Digest]
		}
		if !ok {
			return fmt.Errorf("%w: %w: %s, which the index names, isn't a version of %s", eventlog.ErrReference, ErrManifestUnknown, want.Digest, p.Package)
		}
		if size != want.Size {
			return badManifest("it says %s has %d bytes, and it has %d", want.Digest, want.Size, size)
		}
	}
	return nil
}

// checkSource refuses a source label that would link the package to a repository
// in a way nothing documents (docs/packages.md#open-questions, K1). One that names
// no repository there is links nothing.
func (d *Domain) checkSource(ev eventlog.Event, n Name, c Contents) error {
	source, ok := c.SourceRepo()
	if !ok || !d.org.RepoExists(source) {
		return nil
	}
	if !ownedBy(source, n.Owner) {
		return declined("a source label that names another owner's repository, %s (K1)", source)
	}
	if role, _ := d.org.PermissionOf(ev, source); !role.AtLeast(orgdomain.Write) {
		return declined("a source label that names %s, which %q can't write to (K1)", source, ev.Actor)
	}
	return nil
}

func (p ContainerManifestPushed) apply(d *Domain) {
	n, err := ParseName(Container, p.Package)
	if err != nil {
		return // Check refused it
	}
	key, _ := d.keyOf(n)
	pk := d.packages[key]
	if pk == nil {
		pk = &pkg{versions: map[digest.Digest]int64{}}
		d.packages[key] = pk
	}
	pk.versions[p.Manifest.Digest] = p.Manifest.Size
	if pk.linked {
		return
	}
	// Check read the same bytes, so this doesn't fail.
	if c, err := Read(p, d.blobs); err == nil {
		if source, ok := c.SourceRepo(); ok {
			d.link(pk, source)
		}
	}
}
