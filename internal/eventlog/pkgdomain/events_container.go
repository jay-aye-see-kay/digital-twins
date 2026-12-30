package pkgdomain

import (
	"errors"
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

// Read is what its manifest says, once its tag is one and its blobs are there.
func (p ContainerManifestPushed) Read(blobs blob.Source) (Contents, error) {
	if p.Tag != "" && !ValidTag(p.Tag) {
		return Contents{}, fmt.Errorf("%w: tag %q", eventlog.ErrInvalid, p.Tag)
	}
	for _, r := range p.Blobs() {
		if err := checkBlob(blobs, r); err != nil {
			return Contents{}, err
		}
	}
	return Read(p, blobs)
}

// Fits is whether the write has the blobs its manifest names, and its package the manifests an
// index does: size is that of the package's version of the digest, false for none.
func (p ContainerManifestPushed) Fits(c Contents, size func(version string) (int64, bool)) error {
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
		has, ok := size(want.Digest.String())
		if !ok {
			return fmt.Errorf("%w: %w: %s, which the index names, isn't a version of %s", eventlog.ErrReference, ErrManifestUnknown, want.Digest, p.Package)
		}
		if has != want.Size {
			return badManifest("it says %s has %d bytes, and it has %d", want.Digest, want.Size, has)
		}
	}
	return nil
}

// checkBlob is whether a blob is there.
func checkBlob(blobs blob.Source, r blob.Ref) error {
	switch err := blobs.Check(r); {
	case err == nil:
		return nil
	case errors.Is(err, blob.ErrMissing):
		return fmt.Errorf("%w: %w", eventlog.ErrReference, err)
	default:
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, err)
	}
}
