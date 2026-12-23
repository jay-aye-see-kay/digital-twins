// Package pkgimage makes small container images, as the push of each, for
// stories and tests (docs/packages.md#seeding). An image is a function of what
// is asked for: every date in one is Epoch, and its layers are uncompressed, so
// its digests are the same on every machine and in every run.
package pkgimage

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// Epoch is when every image was made, and every file in one last changed.
func Epoch() time.Time { return time.Unix(0, 0).UTC() }

// Image is an image to push.
type Image struct {
	Platform v1.Platform
	Labels   map[string]string
	// Layers are tars (Layer makes one). One may be there twice.
	Layers [][]byte
}

// Push is the push of the image to a package, "" for no tag.
func (i Image) Push(name, tag string) (pkgdomain.ContainerManifestPushed, error) {
	made := Epoch()
	config := v1.Image{
		Created: &made, Platform: i.Platform,
		Config: v1.ImageConfig{Labels: i.Labels},
		RootFS: v1.RootFS{Type: "layers", DiffIDs: []digest.Digest{}},
	}
	m := v1.Manifest{
		SchemaVersion: 2, MediaType: v1.MediaTypeImageManifest,
		Layers: []v1.Descriptor{},
	}
	var blobs []blob.Ref
	for _, l := range i.Layers {
		r := blob.NewRef(l)
		config.RootFS.DiffIDs = append(config.RootFS.DiffIDs, r.Digest)
		m.Layers = append(m.Layers, Descriptor(v1.MediaTypeImageLayer, r))
		if !slices.ContainsFunc(blobs, func(b blob.Ref) bool { return b.Digest == r.Digest }) {
			blobs = append(blobs, r)
		}
	}
	data, err := json.Marshal(config)
	if err != nil {
		return pkgdomain.ContainerManifestPushed{}, fmt.Errorf("image config: %w", err)
	}
	c := blob.NewRef(data)
	m.Config = Descriptor(v1.MediaTypeImageConfig, c)
	return Push(name, tag, m.MediaType, m, append([]blob.Ref{c}, blobs...)...)
}

// Index is the push of an index of manifests, which are versions of the package
// already.
func Index(name, tag string, annotations map[string]string, manifests ...v1.Descriptor) (pkgdomain.ContainerManifestPushed, error) {
	ix := v1.Index{
		SchemaVersion: 2, MediaType: v1.MediaTypeImageIndex,
		Manifests: append([]v1.Descriptor{}, manifests...), Annotations: annotations,
	}
	return Push(name, tag, ix.MediaType, ix)
}

// Push is the push of any document as a manifest, with the blobs it names.
func Push(name, tag, mediaType string, manifest any, blobs ...blob.Ref) (pkgdomain.ContainerManifestPushed, error) {
	data, err := json.Marshal(manifest)
	if err != nil {
		return pkgdomain.ContainerManifestPushed{}, fmt.Errorf("manifest: %w", err)
	}
	return pkgdomain.ContainerManifestPushed{Package: name, Tag: tag, MediaType: mediaType, Manifest: blob.NewRef(data), Layers: blobs}, nil
}

// Descriptor is how a manifest names a blob, or an index a manifest.
func Descriptor(mediaType string, r blob.Ref) v1.Descriptor {
	return v1.Descriptor{MediaType: mediaType, Digest: r.Digest, Size: r.Size}
}

// Layer is a layer with one file: an uncompressed tar, as what gzip writes may
// change between versions of Go.
func Layer(path, content string) ([]byte, error) {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	if err := w.WriteHeader(&tar.Header{
		Typeflag: tar.TypeReg, Name: path, Size: int64(len(content)), Mode: 0o644,
		ModTime: Epoch(), Format: tar.FormatUSTAR,
	}); err != nil {
		return nil, fmt.Errorf("layer with %q: %w", path, err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		return nil, fmt.Errorf("layer with %q: %w", path, err)
	}
	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("layer with %q: %w", path, err)
	}
	return b.Bytes(), nil
}
