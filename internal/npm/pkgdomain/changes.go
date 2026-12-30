package pkgdomain

import (
	"crypto/md5" //nolint:gosec // G501: the form of a revision, and nothing rests on it
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npmdoc"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

func (p DistTagSet) check(db projection.DB, ev eventlog.Event) error {
	if err := mayChange(db, ev, p.Package); err != nil {
		return err
	}
	if err := checkTag(p.Tag); err != nil {
		return err
	}
	_, there := Published(db, p.Package, p.Version)
	switch {
	case !there:
		return fmt.Errorf("%w: %w: %s@%s", eventlog.ErrReference, ErrNoVersion, p.Package, p.Version)
	case tagged(db, p.Package, p.Tag) == p.Version:
		return fmt.Errorf("%w: %w: %q is on %s", eventlog.ErrInvalid, ErrUnchanged, p.Tag, p.Version)
	}
	return nil
}

func (p DistTagSet) apply(tx projection.Tx, ev eventlog.Event) error {
	putTag(tx, touch(tx, ev, p.Package), p.Tag, p.Version)
	return nil
}

func putTag(tx projection.Tx, id int64, tag, version string) {
	tx.Exec(`INSERT INTO dist_tags (package_id, name, version_id) SELECT package_id, ?, id FROM versions WHERE package_id = ? AND version = ?
		ON CONFLICT (package_id, name) DO UPDATE SET version_id = excluded.version_id`, tag, id, version)
}

// tagged is the version that a dist-tag is on, "" for none.
func tagged(db projection.DB, name, tag string) (version string) {
	db.Get(`SELECT v.version FROM dist_tags t JOIN versions v ON v.id = t.version_id JOIN packages p ON p.id = t.package_id WHERE p.name = ? AND t.name = ?`,
		[]any{name, tag}, &version)
	return version
}

// touch is a package having changed by a command: its _rev, its modified, and what is kept
// of it. It is the package's id.
func touch(tx projection.Tx, ev eventlog.Event, name string) (id int64) {
	var changes int64
	var rev string
	tx.Get(`SELECT id, rev, changes FROM packages WHERE name = ?`, []any{name}, &id, &rev, &changes)
	changes++
	tx.Exec(`UPDATE packages SET modified_at = ?, rev = ?, changes = ?, changed = ? WHERE id = ?`,
		projection.FormatTime(ev.At), revision(rev, name, changes, ev), changes, ev.Seq, id)
	return id
}

// revision is the hash of a _rev, made from the one before it and the change. The event's
// sequence isn't in it: an event of another package's moves that.
func revision(before, name string, changes int64, ev eventlog.Event) string {
	sum := md5.Sum(fmt.Appendf(nil, "%s %s %d %s %s", before, name, changes, ev.Type(), projection.FormatTime(ev.At))) //nolint:gosec // G401: as above
	return hex.EncodeToString(sum[:])
}

// DistTagRemoved is a dist-tag being taken off. A package always has npmdoc.LatestTag.
type DistTagRemoved struct {
	Package string `json:"package"`
	Tag     string `json:"tag"`
}

// EventType implements eventlog.Payload.
func (DistTagRemoved) EventType() eventlog.Type { return TypeDistTagRemoved }

func (p DistTagRemoved) check(db projection.DB, ev eventlog.Event) error {
	if err := mayChange(db, ev, p.Package); err != nil {
		return err
	}
	switch {
	case p.Tag == npmdoc.LatestTag:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrLatest, p.Package)
	case tagged(db, p.Package, p.Tag) == "":
		return fmt.Errorf("%w: %w: %s has no tag %q", eventlog.ErrReference, ErrUnchanged, p.Package, p.Tag)
	}
	return nil
}

func (p DistTagRemoved) apply(tx projection.Tx, ev eventlog.Event) error {
	tx.Exec(`DELETE FROM dist_tags WHERE package_id = ? AND name = ?`, touch(tx, ev, p.Package), p.Tag)
	return nil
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

func (p VersionsDeprecated) check(db projection.DB, ev eventlog.Event) error {
	if err := mayChange(db, ev, p.Package); err != nil {
		return err
	}
	changes := false
	for _, number := range slices.Sorted(maps.Keys(p.Versions)) {
		var said string
		if !db.Get(`SELECT v.deprecated FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?`, []any{p.Package, number}, &said) {
			return fmt.Errorf("%w: %w: %s@%s", eventlog.ErrReference, ErrNoVersion, p.Package, number)
		}
		changes = changes || said != p.Versions[number]
	}
	if !changes {
		return fmt.Errorf("%w: %w: what %s says of its versions is what they have", eventlog.ErrInvalid, ErrUnchanged, p.Package)
	}
	return nil
}

// apply writes again the versions that are deprecated, or no longer are, in both forms.
func (p VersionsDeprecated) apply(tx projection.Tx, ev eventlog.Event) error {
	id := touch(tx, ev, p.Package)
	for _, number := range slices.Sorted(maps.Keys(p.Versions)) {
		var text string
		tx.Get(`SELECT full_text FROM versions WHERE package_id = ? AND version = ?`, []any{id, number}, &text)
		manifest, err := npmdoc.ReadObject(json.RawMessage(text))
		if err != nil {
			return fmt.Errorf("version %s of %s: %w", number, p.Package, err)
		}
		full, short, err := pieces(saying(manifest, p.Versions[number]))
		if err != nil {
			return err
		}
		tx.Exec(`UPDATE versions SET changed = ?, full_text = ?, full_at = ?, short_text = ?, short_at = ?, deprecated = ? WHERE package_id = ? AND version = ?`,
			ev.Seq, full.Text, full.At, short.Text, short.At, p.Versions[number], id, number)
	}
	return nil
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
