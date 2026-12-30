package pkgdomain

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// NPMVersionPublished is a version published to npm's registry with its tarball.
// The first of a name makes the package.
type NPMVersionPublished struct {
	// Package is the scope, its owner, and the name: "@acme/web".
	Package string `json:"package"`
	Version string `json:"version"`
	// Manifest is the version's package.json as the client sent it, with dist.
	Manifest json.RawMessage `json:"manifest,omitempty"`
	// Tags are the dist-tags the publish asks for, none being npmdoc.LatestTag. One on
	// another version moves here.
	Tags    []string `json:"tags,omitempty"`
	Tarball blob.Ref `json:"tarball"`
}

// EventType implements eventlog.Payload.
func (NPMVersionPublished) EventType() eventlog.Type { return TypeNPMVersionPublished }

// Blobs implements blob.Namer.
func (p NPMVersionPublished) Blobs() []blob.Ref { return []blob.Ref{p.Tarball} }

// Valid refuses a version or a dist-tag that isn't one.
func (p NPMVersionPublished) Valid() error {
	if err := checkVersion(p.Version); err != nil {
		return err
	}
	for i, tag := range p.Tags {
		if err := CheckDistTag(tag); err != nil {
			return err
		}
		if slices.Contains(p.Tags[:i], tag) {
			return fmt.Errorf("%w: dist-tag %q twice", eventlog.ErrInvalid, tag)
		}
	}
	return nil
}

// Read is what its manifest says, once its tarball is there, and is the one that the manifest
// names.
func (p NPMVersionPublished) Read(blobs blob.Source) (NPMContents, error) {
	if p.Tarball.Size >= MaxTarball {
		return NPMContents{}, fmt.Errorf("%w: %w: a tarball of %d bytes (want under %d)", eventlog.ErrInvalid, ErrTooLarge, p.Tarball.Size, MaxTarball)
	}
	if err := checkBlob(blobs, p.Tarball); err != nil {
		return NPMContents{}, err
	}
	c, err := ReadNPM(p.Package, p.Version, p.Manifest)
	if err != nil {
		return NPMContents{}, err
	}
	// A larger tarball was hashed as it came in, if it came by the registry: it is
	// too much to read here.
	if p.Tarball.Brought() {
		h := npmdoc.NewDistHash()
		_, _ = h.Write(p.Tarball.Data)
		if err := CheckDist(c.Dist, h.Dist()); err != nil {
			return NPMContents{}, err
		}
	}
	return c, nil
}

// PublishTags are the tags a publish puts on its version: those it asks for, or
// npmdoc.LatestTag, which a package's first version has whatever it asks for (believed:
// npm's registry says every package has it).
func (p NPMVersionPublished) PublishTags(first bool) []string {
	if len(p.Tags) == 0 || first && !slices.Contains(p.Tags, npmdoc.LatestTag) {
		return append(slices.Clone(p.Tags), npmdoc.LatestTag)
	}
	return p.Tags
}

// NPMTagSet is a dist-tag put on a version, from another if it was on one. One
// that is there already may be set again, as GitHub is asked again.
type NPMTagSet struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
	Version string `json:"version"`
}

// EventType implements eventlog.Payload.
func (NPMTagSet) EventType() eventlog.Type { return TypeNPMTagSet }

// NPMTagRemoved is a dist-tag taken off its version, which stays.
type NPMTagRemoved struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
}

// EventType implements eventlog.Payload.
func (NPMTagRemoved) EventType() eventlog.Type { return TypeNPMTagRemoved }
