// Package pkgtest makes the images the package tests push: the payloads, with
// what a client would have uploaded for them.
package pkgtest

import (
	"bytes"
	"encoding/json"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
)

// Image is the push of an image with the labels and layers.
func Image(name, tag string, labels map[string]string, layers ...[]byte) pkgdomain.ContainerManifestPushed {
	config := blob.NewRef(encode(v1.Image{
		Architecture: "amd64", OS: "linux",
		Config: v1.ImageConfig{Labels: labels},
		RootFS: v1.RootFS{Type: "layers"},
	}))
	m := v1.Manifest{
		SchemaVersion: 2, MediaType: v1.MediaTypeImageManifest,
		Config: Descriptor(v1.MediaTypeImageConfig, config), Layers: []v1.Descriptor{},
	}
	p := pkgdomain.ContainerManifestPushed{Package: name, Tag: tag, MediaType: m.MediaType, Layers: []blob.Ref{config}}
	seen := map[string]bool{}
	for _, l := range layers {
		r := blob.NewRef(l)
		m.Layers = append(m.Layers, Descriptor(v1.MediaTypeImageLayer, r))
		if !seen[string(l)] {
			seen[string(l)] = true
			p.Layers = append(p.Layers, r)
		}
	}
	p.Manifest = blob.NewRef(encode(m))
	return p
}

// Index is the push of an index of images pushed before it.
func Index(name, tag string, annotations map[string]string, images ...pkgdomain.ContainerManifestPushed) pkgdomain.ContainerManifestPushed {
	ix := v1.Index{
		SchemaVersion: 2, MediaType: v1.MediaTypeImageIndex,
		Manifests: []v1.Descriptor{}, Annotations: annotations,
	}
	for _, p := range images {
		ix.Manifests = append(ix.Manifests, Descriptor(p.MediaType, p.Manifest))
	}
	return Push(name, tag, ix.MediaType, ix)
}

// Push is the push of any document as a manifest, with the blobs given.
func Push(name, tag, mediaType string, manifest any, blobs ...blob.Ref) pkgdomain.ContainerManifestPushed {
	return pkgdomain.ContainerManifestPushed{Package: name, Tag: tag, MediaType: mediaType, Manifest: blob.NewRef(encode(manifest)), Layers: blobs}
}

// Descriptor is how a manifest names a blob.
func Descriptor(mediaType string, r blob.Ref) v1.Descriptor {
	return v1.Descriptor{MediaType: mediaType, Digest: r.Digest, Size: r.Size}
}

// Large is a layer too large for its event, of the byte given.
func Large(b byte) []byte { return bytes.Repeat([]byte{b}, blob.InlineMax+1) }

func encode(v any) []byte {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // the tests' own values
	}
	return data
}
