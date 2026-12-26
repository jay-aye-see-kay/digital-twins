package pkgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
	source, _ := c.SourceRepo()
	return d.checkSource(ev, n, source)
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
			named version
			ok    bool
		)
		if pk != nil {
			named, ok = pk.versions[want.Digest.String()]
		}
		if !ok {
			return fmt.Errorf("%w: %w: %s, which the index names, isn't a version of %s", eventlog.ErrReference, ErrManifestUnknown, want.Digest, p.Package)
		}
		if named.size != want.Size {
			return badManifest("it says %s has %d bytes, and it has %d", want.Digest, want.Size, named.size)
		}
	}
	return nil
}

func (p ContainerManifestPushed) apply(d *Domain, ev eventlog.Event) {
	pk, owner := d.published(ev, Container, p.Package)
	if pk == nil {
		return // Check refused it
	}
	name := p.Manifest.Digest.String()
	if _, there := pk.versions[name]; !there {
		pk.versions[name] = version{id: ev.Seq, size: p.Manifest.Size}
	}
	if p.Tag != "" {
		pk.tags[p.Tag] = name
	}
	if pk.linked {
		return
	}
	// Check read the same bytes, so this doesn't fail.
	if c, err := Read(p, d.blobs); err == nil {
		source, _ := c.SourceRepo()
		d.linkPublished(ev, pk, owner, source)
	}
}
