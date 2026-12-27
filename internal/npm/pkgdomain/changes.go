package pkgdomain

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// What changes in a package once its versions are there. Each is by a user who may write
// it, or by the harness.
const (
	TypeDistTagSet         eventlog.Type = "dist_tag_set"
	TypeDistTagRemoved     eventlog.Type = "dist_tag_removed"
	TypeVersionsDeprecated eventlog.Type = "versions_deprecated"
)

// DistTagSet is a dist-tag being put on a version, from another if it was on one.
type DistTagSet struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
	Version string `json:"version"`
}

// EventType implements eventlog.Payload.
func (DistTagSet) EventType() eventlog.Type { return TypeDistTagSet }

func (p DistTagSet) check(d *Domain, ev eventlog.Event) error {
	there, err := d.changed(ev, p.Package)
	if err != nil {
		return err
	}
	if err := checkTag(p.Tag); err != nil {
		return err
	}
	switch {
	case there.versions[p.Version] == nil:
		return fmt.Errorf("%w: %w: %s@%s", eventlog.ErrReference, ErrNoVersion, p.Package, p.Version)
	case there.tags[p.Tag] == p.Version:
		return fmt.Errorf("%w: %w: %q is on %s", eventlog.ErrInvalid, ErrUnchanged, p.Tag, p.Version)
	}
	return nil
}

func (p DistTagSet) apply(d *Domain, _ eventlog.Event) { d.packages[p.Package].tags[p.Tag] = p.Version }

// DistTagRemoved is a dist-tag being taken off. A package always has npmdoc.LatestTag.
type DistTagRemoved struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
}

// EventType implements eventlog.Payload.
func (DistTagRemoved) EventType() eventlog.Type { return TypeDistTagRemoved }

func (p DistTagRemoved) check(d *Domain, ev eventlog.Event) error {
	there, err := d.changed(ev, p.Package)
	switch {
	case err != nil:
		return err
	case p.Tag == npmdoc.LatestTag:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrLatest, p.Package)
	case there.tags[p.Tag] == "":
		return fmt.Errorf("%w: %w: %s has no tag %q", eventlog.ErrReference, ErrUnchanged, p.Package, p.Tag)
	}
	return nil
}

func (p DistTagRemoved) apply(d *Domain, _ eventlog.Event) {
	delete(d.packages[p.Package].tags, p.Tag)
}

func checkTag(tag string) error {
	if npmdoc.ValidDistTag(tag) {
		return nil
	}
	return fmt.Errorf("%w: %w: %q can't be in an address, or could be a range of versions", eventlog.ErrInvalid, ErrTag, tag)
}

// VersionsDeprecated is somebody saying that versions are deprecated, or no longer are.
type VersionsDeprecated struct {
	Package string `json:"package"`
	// Versions are what is said of each, "" to undo it. npm deprecate says one thing of all
	// that are in a range. Another client may say several at once.
	Versions map[string]string `json:"versions"`
}

// EventType implements eventlog.Payload.
func (VersionsDeprecated) EventType() eventlog.Type { return TypeVersionsDeprecated }

func (p VersionsDeprecated) check(d *Domain, ev eventlog.Event) error {
	there, err := d.changed(ev, p.Package)
	if err != nil {
		return err
	}
	changes := false
	for _, number := range slices.Sorted(maps.Keys(p.Versions)) {
		v := there.versions[number]
		if v == nil {
			return fmt.Errorf("%w: %w: %s@%s", eventlog.ErrReference, ErrNoVersion, p.Package, number)
		}
		changes = changes || v.deprecated != p.Versions[number]
	}
	if !changes {
		return fmt.Errorf("%w: %w: what %s says of its versions is what they have", eventlog.ErrInvalid, ErrUnchanged, p.Package)
	}
	return nil
}

func (p VersionsDeprecated) apply(d *Domain, _ eventlog.Event) {
	for number, message := range p.Versions {
		d.packages[p.Package].versions[number].deprecated = message
	}
}

// deprecation is what a version says of itself as it is published: its package.json may
// have the member.
func deprecation(manifest json.RawMessage) string {
	o, err := npmdoc.ReadObject(manifest)
	if err != nil {
		return "" // a publish's Check has refused it
	}
	var message string
	_ = json.Unmarshal(o.Get("deprecated"), &message) // false, say, is none
	return message
}
