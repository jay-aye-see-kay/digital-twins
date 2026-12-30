package pkgdomain

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Docker's media types, which image-spec doesn't have.
const (
	DockerManifest     = "application/vnd.docker.distribution.manifest.v2+json"
	DockerManifestList = "application/vnd.docker.distribution.manifest.list.v2+json"
	DockerConfig       = "application/vnd.docker.container.image.v1+json"
	dockerForeignLayer = "application/vnd.docker.image.rootfs.foreign.diff.tar.gzip"
	ociForeignLayer    = "application/vnd.oci.image.layer.nondistributable.v1.tar"
)

// MaxDocument is the largest manifest or config the twin reads, as it holds them
// whole. The distribution spec asks a registry to take manifests of 4 MiB.
const MaxDocument = 4 << 20

// Contents is what a pushed manifest says.
type Contents struct {
	// Index is whether it is an index (a manifest list), which names manifests
	// and not blobs.
	Index bool
	// Names are what it names, each once, in its order: an image's config and
	// then its layers, or an index's manifests.
	Names []v1.Descriptor
	// Layers are an image's as its manifest has them, one that is there twice too.
	// nil for an index, and for what isn't an image (a chart).
	Layers []v1.Descriptor
	// Labels say what the image is, by the keys of image-spec's annotations: the
	// labels of an image's config. An index has none, and nor has what isn't an
	// image (a chart), so theirs are the manifest's own annotations.
	Labels map[string]string
}

// Read reads the manifest an event pushed and, for its labels, the config. The
// event's blobs have to be there. The error is one of the event log's.
func Read(p ContainerManifestPushed, blobs blob.Source) (Contents, error) {
	data, err := document(blobs, p.Manifest)
	if err != nil {
		return Contents{}, err
	}
	c, err := ReadManifest(p.MediaType, data)
	if err != nil || c.Index {
		return c, err
	}
	// The config comes first.
	if t := c.Names[0].MediaType; t == v1.MediaTypeImageConfig || t == DockerConfig {
		c.Labels, err = configLabels(p, c.Names[0], blobs)
		if c.Layers == nil {
			c.Layers = []v1.Descriptor{} // an image of none
		}
	} else {
		c.Layers = nil
	}
	return c, err
}

// ReadManifest reads a manifest by itself, pushed as the media type: a push has
// to find what it names before it is an event. The labels are its own
// annotations, as an image's are in its config (Read).
func ReadManifest(mediaType string, data []byte) (Contents, error) {
	var index bool
	switch mediaType {
	case v1.MediaTypeImageManifest, DockerManifest:
	case v1.MediaTypeImageIndex, DockerManifestList:
		index = true
	default:
		return Contents{}, Declined("a manifest of type %q", mediaType)
	}
	var m struct {
		v1.Manifest

		Config    *v1.Descriptor  `json:"config"`
		Manifests []v1.Descriptor `json:"manifests"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return Contents{}, badManifest("%w", err)
	}
	docker := mediaType == DockerManifest || mediaType == DockerManifestList
	switch {
	case m.SchemaVersion != 2:
		return Contents{}, badManifest("schemaVersion is %d, not 2", m.SchemaVersion)
	case m.MediaType != mediaType && (m.MediaType != "" || docker):
		return Contents{}, badManifest("its mediaType is %q, and it was pushed as %q", m.MediaType, mediaType)
	case index && (m.Config != nil || m.Layers != nil), !index && (m.Config == nil || m.Manifests != nil):
		return Contents{}, badManifest("it doesn't have the members of a %s", mediaType)
	}
	named := m.Manifests
	if !index {
		named = append([]v1.Descriptor{*m.Config}, m.Layers...)
	}
	names, err := once(named)
	if err != nil {
		return Contents{}, err
	}
	return Contents{Index: index, Names: names, Layers: m.Layers, Labels: m.Annotations}, nil
}

// configLabels are the labels in an image's config, which is one of the event's
// blobs.
func configLabels(p ContainerManifestPushed, config v1.Descriptor, blobs blob.Source) (map[string]string, error) {
	for _, r := range p.Layers {
		if r.Digest != config.Digest {
			continue
		}
		data, err := document(blobs, r)
		if err != nil {
			return nil, err
		}
		var image struct {
			Config struct {
				Labels map[string]string `json:"Labels"`
			} `json:"config"`
		}
		if err := json.Unmarshal(data, &image); err != nil {
			return nil, Declined("an image config that can't be read (%w)", err)
		}
		return image.Config.Labels, nil
	}
	return nil, badManifest("the event lacks its config, %s", config.Digest)
}

// document is a manifest or a config, whole.
func document(blobs blob.Source, r blob.Ref) ([]byte, error) {
	if r.Size > MaxDocument {
		return nil, Declined("a manifest or image config of %d bytes, over %d", r.Size, MaxDocument)
	}
	data, err := blobs.Bytes(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", eventlog.ErrReference, err)
	}
	return data, nil
}

// once checks descriptors and drops the repeated ones: an image may have a layer
// twice.
func once(all []v1.Descriptor) ([]v1.Descriptor, error) {
	var out []v1.Descriptor
	sizes := map[digest.Digest]int64{}
	for _, d := range all {
		if err := blob.CheckDigest(d.Digest); err != nil {
			if known := d.Digest.Validate(); known == nil || errors.Is(known, digest.ErrDigestUnsupported) {
				return nil, Declined("%w", err) // a good one, of another algorithm
			}
			return nil, badManifest("%w", err)
		}
		if len(d.URLs) > 0 || d.MediaType == dockerForeignLayer || strings.HasPrefix(d.MediaType, ociForeignLayer) {
			return nil, Declined("a foreign layer (%s), whose bytes are elsewhere", d.Digest)
		}
		size, seen := sizes[d.Digest]
		if seen && size != d.Size {
			return nil, badManifest("%s has two sizes, %d and %d", d.Digest, size, d.Size)
		}
		if !seen {
			sizes[d.Digest] = d.Size
			out = append(out, d)
		}
	}
	return out, nil
}

// SourceRepo is the repository the source label names, "owner/name", or false if
// it names none: it isn't a repository's address on GitHub. It may not exist.
func (c Contents) SourceRepo() (string, bool) {
	u, err := url.Parse(c.Labels[v1.AnnotationSource])
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Host, "github.com") {
		return "", false
	}
	return repoPath(u.Path)
}

// repoPath is the "owner/name" that the path of a repository's address has.
func repoPath(path string) (string, bool) {
	owner, name, ok := strings.Cut(strings.Trim(path, "/"), "/")
	name = strings.TrimSuffix(name, ".git")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return owner + "/" + name, true
}

func badManifest(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, ErrManifest, fmt.Errorf(format, args...)) //nolint:err113 // the reason, beside its sentinels
}

// Declined is the refusal of what nothing documents, or the twin doesn't model: ErrDeclined.
func Declined(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %w", eventlog.ErrInvalid, ErrDeclined, fmt.Errorf(format, args...)) //nolint:err113 // the reason, beside its sentinels
}
