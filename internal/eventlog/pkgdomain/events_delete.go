package pkgdomain

import (
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
)

// Deleting and restoring (docs/packages.md#deleting-and-restoring). What is
// deleted keeps its bytes in the blob store and all it had here, so a restore
// brings it back whole.

const (
	// RestoreWindow is how long what was deleted can be restored.
	RestoreWindow = 30 * 24 * time.Hour
	// MaxDeletableDownloads is the most a public version may have been downloaded
	// and still be deleted.
	MaxDeletableDownloads = 5000
)

// deletion is when a package or a version was deleted.
type deletion struct{ at time.Time }

func (x deletion) restorable(now time.Time) bool { return !now.After(x.at.Add(RestoreWindow)) }

type deletedPackage struct {
	deletion

	*pkg
}

type deletedVersion struct {
	deletion

	name string
	version
	// tags are the ones it had.
	tags []string
}

// PackageDeleted is an administrator deleting a package with all its versions.
// Its name is free at once: a push there makes another package.
type PackageDeleted struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageDeleted) EventType() eventlog.Type { return TypePackageDeleted }

func (p PackageDeleted) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	for _, v := range pk.versions {
		if err := pk.checkDownloads(p.Package, v); err != nil {
			return err
		}
	}
	return nil
}

func (p PackageDeleted) apply(d *Domain, ev eventlog.Event) {
	n, _ := ParseName(p.Kind, p.Package)
	key, _ := d.keyOf(n)
	if pk := d.packages[key]; pk != nil {
		delete(d.packages, key)
		d.deleted[key] = append(d.deleted[key], deletedPackage{deletion{ev.At}, pk})
	}
}

// checkDownloads refuses to delete a version too many have downloaded.
func (p *pkg) checkDownloads(name string, v version) error {
	if p.visibility == Public && v.downloads > MaxDeletableDownloads {
		return declined("deleting from the public package %s, which has a version with more than %d downloads: GitHub refuses, in words nothing documents (K19)", name, MaxDeletableDownloads)
	}
	return nil
}

// PackageRestored is an administrator of a deleted package undoing that.
type PackageRestored struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
}

// EventType implements eventlog.Payload.
func (PackageRestored) EventType() eventlog.Type { return TypePackageRestored }

func (p PackageRestored) check(d *Domain, ev eventlog.Event) error {
	n, key, err := d.named(p.Kind, p.Package)
	if err != nil {
		return err
	}
	all := d.deleted[key]
	if len(all) == 0 {
		if live := d.packages[key]; live != nil {
			if err := d.require(ev, n, live, RoleAdmin); err != nil {
				return err
			}
			return declined("restoring %s, which isn't deleted (K19)", p.Package)
		}
		return fmt.Errorf("%w: a deleted %s package %q", eventlog.ErrReference, p.Kind, p.Package)
	}
	if err := d.require(ev, n, all[len(all)-1].pkg, RoleAdmin); err != nil {
		return err
	}
	var restorable int
	for _, x := range all {
		if x.restorable(ev.At) {
			restorable++
		}
	}
	switch {
	case restorable == 0:
		return declined("restoring %s, deleted more than 30 days ago: GitHub refuses, in words nothing documents (K19)", p.Package)
	case d.packages[key] != nil:
		return declined("restoring %s, whose name another package has now: GitHub refuses, in words nothing documents (K19)", p.Package)
	case restorable > 1:
		return declined("restoring one of the %d deleted packages named %s (K31)", restorable, p.Package)
	}
	return nil
}

func (p PackageRestored) apply(d *Domain, ev eventlog.Event) {
	n, _ := ParseName(p.Kind, p.Package)
	key, _ := d.keyOf(n)
	all := d.deleted[key]
	i := slices.IndexFunc(all, func(x deletedPackage) bool { return x.restorable(ev.At) })
	if i < 0 {
		return // Check refused it
	}
	d.packages[key] = all[i].pkg
	d.deleted[key] = slices.Delete(all, i, i+1)
}

// PackageVersionDeleted is an administrator deleting one version of a package,
// with the tags it has.
type PackageVersionDeleted struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	// Version is its name: a container's digest, or npm's version.
	Version string `json:"version"`
}

// EventType implements eventlog.Payload.
func (PackageVersionDeleted) EventType() eventlog.Type { return TypePackageVersionDeleted }

func (p PackageVersionDeleted) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	v, ok := pk.versions[p.Version]
	if !ok {
		return noVersion(p.Package, p.Version)
	}
	if err := pk.checkDownloads(p.Package, v); err != nil {
		return err
	}
	tags := pk.tagsOf(p.Version)
	switch {
	case len(pk.versions) == 1:
		return declined("deleting the only version of %s (K3): delete the package", p.Package)
	case p.Kind == NPM && slices.Contains(tags, npmdoc.LatestTag):
		return declined("deleting version %s of %s, which %s is on (K36)", p.Version, p.Package, npmdoc.LatestTag)
	case p.Kind == Container && len(tags) > 0 && len(tags) == len(pk.tags):
		return declined("deleting the last tagged version of %s (K3)", p.Package)
	}
	return nil
}

func (p PackageVersionDeleted) apply(d *Domain, ev eventlog.Event) {
	pk, name := d.find(p.Kind, p.Package), p.Version
	if pk == nil {
		return
	}
	tags := pk.tagsOf(name)
	pk.deleted = append(pk.deleted, deletedVersion{deletion{ev.At}, name, pk.versions[name], tags})
	delete(pk.versions, name)
	for _, tag := range tags {
		delete(pk.tags, tag)
	}
}

// PackageVersionRestored is an administrator undoing that, tags and all.
type PackageVersionRestored struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	Version string `json:"version"`
	// VersionID says which, where several deleted versions have the name: one
	// published again after it was deleted, and deleted again. 0 is the only one.
	VersionID int64 `json:"version_id,omitempty"`
}

// EventType implements eventlog.Payload.
func (PackageVersionRestored) EventType() eventlog.Type { return TypePackageVersionRestored }

// match is whether it is the deleted version the event names.
func (p PackageVersionRestored) match(x deletedVersion) bool {
	return x.name == p.Version && (p.VersionID == 0 || p.VersionID == x.id)
}

func (p PackageVersionRestored) check(d *Domain, ev eventlog.Event) error {
	_, pk, err := d.administered(ev, p.Kind, p.Package)
	if err != nil {
		return err
	}
	live, taken := pk.versions[p.Version]
	var found []deletedVersion
	for _, x := range pk.deleted {
		if p.match(x) {
			found = append(found, x)
		}
	}
	switch {
	case len(found) == 0 && taken && (p.VersionID == 0 || p.VersionID == live.id):
		return declined("restoring version %s of %s, which isn't deleted (K19)", p.Version, p.Package)
	case len(found) == 0:
		return noVersion(p.Package, p.Version)
	case len(found) > 1:
		return fmt.Errorf("%w: %d deleted versions of %s are %s: say which by its version_id", eventlog.ErrInvalid, len(found), p.Package, p.Version)
	case !found[0].restorable(ev.At):
		return declined("restoring a version of %s deleted more than 30 days ago: GitHub refuses, in words nothing documents (K19)", p.Package)
	case taken:
		return declined("restoring version %s of %s, which has been published again: GitHub refuses, in words nothing documents (K19)", p.Version, p.Package)
	}
	for _, tag := range found[0].tags {
		if on, moved := pk.tags[tag]; moved {
			return declined("restoring a version of %s whose tag %s is on %s now (K32)", p.Package, tag, on)
		}
	}
	return nil
}

func (p PackageVersionRestored) apply(d *Domain, _ eventlog.Event) {
	pk := d.find(p.Kind, p.Package)
	if pk == nil {
		return
	}
	i := slices.IndexFunc(pk.deleted, p.match)
	if i < 0 {
		return // Check refused it
	}
	x := pk.deleted[i]
	pk.deleted = slices.Delete(pk.deleted, i, i+1)
	pk.versions[x.name] = x.version
	for _, tag := range x.tags {
		pk.tags[tag] = x.name
	}
}

// PackageDownloadsRecorded is the harness saying how often a version has been
// downloaded in all: the twin counts no pull, and only a delete feels it.
type PackageDownloadsRecorded struct {
	Kind    Kind   `json:"type"`
	Package string `json:"package"`
	Version string `json:"version"`
	// Downloads is the total so far, which only rises.
	Downloads int64 `json:"downloads"`
}

// EventType implements eventlog.Payload.
func (PackageDownloadsRecorded) EventType() eventlog.Type { return TypePackageDownloadsRecorded }

func (p PackageDownloadsRecorded) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) records downloads, not %q", eventlog.ErrNotAllowed, orgdomain.HarnessActor, ev.Actor)
	}
	_, key, err := d.named(p.Kind, p.Package)
	if err != nil {
		return err
	}
	pk := d.packages[key]
	if pk == nil {
		return noPackage(p.Kind, p.Package)
	}
	v, ok := pk.versions[p.Version]
	if !ok {
		return noVersion(p.Package, p.Version)
	}
	if p.Downloads <= v.downloads {
		return fmt.Errorf("%w: %d downloads of a version that has %d: the total only rises", eventlog.ErrInvalid, p.Downloads, v.downloads)
	}
	return nil
}

func (p PackageDownloadsRecorded) apply(d *Domain, _ eventlog.Event) {
	if pk := d.find(p.Kind, p.Package); pk != nil {
		v := pk.versions[p.Version]
		v.downloads = p.Downloads
		pk.versions[p.Version] = v
	}
}

// tagsOf are the tags on a version, in byte order.
func (p *pkg) tagsOf(name string) []string {
	var out []string
	for tag, on := range p.tags {
		if on == name {
			out = append(out, tag)
		}
	}
	slices.Sort(out)
	return out
}

func noPackage(kind Kind, name string) error {
	return fmt.Errorf("%w: %s package %q", eventlog.ErrReference, kind, name)
}

func noVersion(name, version string) error {
	return fmt.Errorf("%w: version %q of package %s", eventlog.ErrReference, version, name)
}
