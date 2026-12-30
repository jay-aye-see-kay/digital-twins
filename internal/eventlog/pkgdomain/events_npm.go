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

func (p NPMVersionPublished) check(d *Domain, ev eventlog.Event) error {
	n, key, err := d.writable(ev, NPM, p.Package)
	if err != nil {
		return err
	}
	if err := checkVersion(p.Version); err != nil {
		return err
	}
	for i, tag := range p.Tags {
		if err := checkDistTag(tag); err != nil {
			return err
		}
		if slices.Contains(p.Tags[:i], tag) {
			return fmt.Errorf("%w: dist-tag %q twice", eventlog.ErrInvalid, tag)
		}
	}
	if err := d.checkUnused(key, p); err != nil {
		return err
	}
	if p.Tarball.Size >= MaxTarball {
		return fmt.Errorf("%w: %w: a tarball of %d bytes (want under %d)", eventlog.ErrInvalid, ErrTooLarge, p.Tarball.Size, MaxTarball)
	}
	if err := d.checkBlob(p.Tarball); err != nil {
		return err
	}
	c, err := ReadNPM(p.Package, p.Version, p.Manifest)
	if err != nil {
		return err
	}
	// A larger tarball was hashed as it came in, if it came by the registry: it is
	// too much to read here.
	if p.Tarball.Brought() {
		h := npmdoc.NewDistHash()
		_, _ = h.Write(p.Tarball.Data)
		if err := CheckDist(c.Dist, h.Dist()); err != nil {
			return err
		}
	}
	if pk := d.packages[key]; pk != nil && pk.linked {
		return nil
	}
	source, _ := c.SourceRepo()
	return d.checkSource(ev, n, source)
}

// checkUnused is whether the package has never had the version. One that was
// deleted is refused by name: npm's own registry never takes a version twice, and
// GitHub's guide to restoring reads as if it might.
func (d *Domain) checkUnused(key packageKey, p NPMVersionPublished) error {
	var had bool
	see := func(pk *pkg) {
		_, there := pk.versions[p.Version]
		had = had || there || slices.ContainsFunc(pk.deleted, func(x deletedVersion) bool { return x.name == p.Version })
	}
	if pk := d.packages[key]; pk != nil {
		if _, there := pk.versions[p.Version]; there {
			return fmt.Errorf("%w: version %s of %s", eventlog.ErrExists, p.Version, p.Package)
		}
		see(pk)
	}
	for _, x := range d.deleted[key] {
		see(x.pkg)
	}
	if had {
		return declined("publishing version %s of %s, which was published before and deleted (K35)", p.Version, p.Package)
	}
	return nil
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

func (p NPMVersionPublished) apply(d *Domain, ev eventlog.Event) {
	pk, owner := d.published(ev, NPM, p.Package)
	if pk == nil {
		return // Check refused it
	}
	for _, tag := range p.PublishTags(len(pk.versions) == 0) {
		pk.tags[tag] = p.Version
	}
	pk.versions[p.Version] = version{id: ev.Seq}
	if c, err := ReadNPM(p.Package, p.Version, p.Manifest); err == nil {
		source, _ := c.SourceRepo()
		d.linkPublished(ev, pk, owner, source)
	}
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

func (p NPMTagSet) check(d *Domain, ev eventlog.Event) error {
	pk, err := d.tagged(ev, p.Package)
	if err != nil {
		return err
	}
	if err := checkDistTag(p.Tag); err != nil {
		return err
	}
	if _, ok := pk.versions[p.Version]; !ok {
		return noVersion(p.Package, p.Version)
	}
	return nil
}

func (p NPMTagSet) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(NPM, p.Package); pk != nil {
		pk.tags[p.Tag] = p.Version
	}
}

// NPMTagRemoved is a dist-tag taken off its version, which stays.
type NPMTagRemoved struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
}

// EventType implements eventlog.Payload.
func (NPMTagRemoved) EventType() eventlog.Type { return TypeNPMTagRemoved }

func (p NPMTagRemoved) check(d *Domain, ev eventlog.Event) error {
	pk, err := d.tagged(ev, p.Package)
	if err != nil {
		return err
	}
	if _, ok := pk.tags[p.Tag]; !ok {
		return fmt.Errorf("%w: dist-tag %q of %s", eventlog.ErrReference, p.Tag, p.Package)
	}
	if p.Tag == npmdoc.LatestTag {
		return declined("removing %s from %s, which every npm package has (K36)", npmdoc.LatestTag, p.Package)
	}
	return nil
}

func (p NPMTagRemoved) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(NPM, p.Package); pk != nil {
		delete(pk.tags, p.Tag)
	}
}

// tagged is the npm package whose dist-tags a payload changes, if it is there and
// the event's actor may publish to it.
func (d *Domain) tagged(ev eventlog.Event, name string) (*pkg, error) {
	n, key, err := d.named(NPM, name)
	if err != nil {
		return nil, err
	}
	pk := d.packages[key]
	if pk == nil {
		return nil, noPackage(NPM, name)
	}
	return pk, d.require(ev, n, pk, RoleWrite)
}
