package prdomain

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// A release's assets (card 358, docs/domain-releases.md#assets): files that
// who can push uploads to a release, renames, labels and deletes, and that
// who can read the release downloads. The bytes are in the blob store, by
// their digest. Every rule is believed, from GitHub's pinned description and
// pages; nothing of an asset is captured.

// The asset event types.
const (
	TypeReleaseAssetUploaded   eventlog.Type = "release_asset_uploaded"
	TypeReleaseAssetEdited     eventlog.Type = "release_asset_edited"
	TypeReleaseAssetDeleted    eventlog.Type = "release_asset_deleted"
	TypeReleaseAssetDownloaded eventlog.Type = "release_asset_downloaded"
)

func releaseAssetPayloads() []eventlog.Payload {
	return []eventlog.Payload{ReleaseAssetUploaded{}, ReleaseAssetEdited{}, ReleaseAssetDeleted{}, ReleaseAssetDownloaded{}}
}

// GitHub's limits on a release's assets ("Up to 1000 release assets may be
// associated with a single release. Each file included in a release must be
// under 2 GiB").
const (
	MaxReleaseAssets    = 1000
	MaxReleaseAssetSize = 2 << 30
)

// Asset refusals, each wrapped beside the eventlog sentinel that classifies it.
var (
	// ErrReleaseAssetTaken is a name that another asset of the release has:
	// "you'll receive an error and must delete the old file".
	ErrReleaseAssetTaken = errors.New("the release has an asset of this name")
	// ErrReleaseAsset is what can't be an asset: no name, no content type, no
	// bytes that are there.
	ErrReleaseAsset = errors.New("not an asset a release can have")
)

// plainAssetName is a file name that GitHub is believed to keep as it is.
// It "renames asset filenames that have special characters, non-alphanumeric
// characters, and leading or trailing periods", to what no page says, so any
// other name is ErrReleaseUnmodelled.
var plainAssetName = regexp.MustCompile(`^[A-Za-z0-9_-]([A-Za-z0-9._-]*[A-Za-z0-9_-])?$`)

// ReleaseAssetUploaded is someone uploading a file to a release. Its ID is the
// event's sequence, and its uploader the event's actor.
type ReleaseAssetUploaded struct {
	Repo    string `json:"repo"`
	Release int64  `json:"release"`
	Name    string `json:"name"`
	// Label is "an alternate short description of the asset", nil for none.
	Label *string `json:"label,omitempty"`
	// ContentType is the upload's Content-Type header, as it was sent.
	ContentType string `json:"content_type"`
	// File is its bytes.
	File blob.Ref `json:"file"`
}

// ReleaseAssetEdited is someone renaming an asset, or changing its label:
// each that is set changes, and an empty label takes it away.
type ReleaseAssetEdited struct {
	Repo  string  `json:"repo"`
	Asset int64   `json:"asset"`
	Name  *string `json:"name,omitempty"`
	Label *string `json:"label,omitempty"`
}

// ReleaseAssetDeleted is someone deleting an asset. Its name is free again.
type ReleaseAssetDeleted struct {
	Repo  string `json:"repo"`
	Asset int64  `json:"asset"`
}

// ReleaseAssetDownloaded is one download of an asset: the twin sent its
// bytes to somebody who followed a link to them, which counts
// (download_count). GitHub doesn't know who that was, and nor does the twin:
// its actor is the harness.
type ReleaseAssetDownloaded struct {
	Repo  string `json:"repo"`
	Asset int64  `json:"asset"`
}

// EventType implements eventlog.Payload.
func (ReleaseAssetUploaded) EventType() eventlog.Type { return TypeReleaseAssetUploaded }

// EventType implements eventlog.Payload.
func (ReleaseAssetEdited) EventType() eventlog.Type { return TypeReleaseAssetEdited }

// EventType implements eventlog.Payload.
func (ReleaseAssetDeleted) EventType() eventlog.Type { return TypeReleaseAssetDeleted }

// EventType implements eventlog.Payload.
func (ReleaseAssetDownloaded) EventType() eventlog.Type { return TypeReleaseAssetDownloaded }

// Unstepped implements eventlog.Unstepped: a read moves no clock.
func (ReleaseAssetDownloaded) Unstepped() {}

// Blobs implements blob.Namer: the file.
func (p ReleaseAssetUploaded) Blobs() []blob.Ref { return []blob.Ref{p.File} }

// releaseAsset is what the domain knows of one asset.
type releaseAsset struct {
	release int64
	name    string
}

// checkAssetName is the rule for an asset's name in its release: one GitHub
// keeps as it is, that no other asset of the release has.
func (s *releaseState) checkAssetName(release, self int64, name string) error {
	if name == "" {
		return fmt.Errorf("%w: %w: no name", eventlog.ErrInvalid, ErrReleaseAsset)
	}
	if !plainAssetName.MatchString(name) {
		return fmt.Errorf("%w: %w: an asset called %q, which GitHub renames", eventlog.ErrInvalid, ErrReleaseUnmodelled, name)
	}
	for id, a := range s.assets {
		if id != self && a.release == release && a.name == name {
			return fmt.Errorf("%w: %w: %q", eventlog.ErrExists, ErrReleaseAssetTaken, name)
		}
	}
	return nil
}

func (p ReleaseAssetUploaded) check(d *Domain, ev eventlog.Event) error {
	a, _, err := d.releaseAccess(ev, p.Repo, p.Release)
	if err != nil {
		return err
	}
	s := a.rs.rel()
	if err := s.checkAssetName(p.Release, 0, p.Name); err != nil {
		return err
	}
	if p.ContentType == "" {
		return fmt.Errorf("%w: %w: no content type", eventlog.ErrInvalid, ErrReleaseAsset)
	}
	n := 0
	for _, other := range s.assets {
		if other.release == p.Release {
			n++
		}
	}
	switch {
	case n >= MaxReleaseAssets:
		return fmt.Errorf("%w: %w: asset %d of a release, which can have %d", eventlog.ErrInvalid, ErrReleaseUnmodelled, n+1, MaxReleaseAssets)
	case p.File.Size >= MaxReleaseAssetSize:
		return fmt.Errorf("%w: %w: an asset of %d bytes, which must be under 2 GiB", eventlog.ErrInvalid, ErrReleaseUnmodelled, p.File.Size)
	case p.File.Size == 0:
		return fmt.Errorf("%w: %w: an asset of no bytes", eventlog.ErrInvalid, ErrReleaseUnmodelled)
	}
	switch err := d.blobs.Check(p.File); {
	case errors.Is(err, blob.ErrMissing):
		return fmt.Errorf("%w: the asset %q: %w. One of more than %d bytes is put at /_twin/blobs/{digest} first", eventlog.ErrReference, p.Name, err, blob.InlineMax)
	case err != nil:
		return fmt.Errorf("%w: %w: %q: %w", eventlog.ErrInvalid, ErrReleaseAsset, p.Name, err)
	}
	return nil
}

func (p ReleaseAssetUploaded) apply(d *Domain, ev eventlog.Event) {
	s := d.state(p.Repo).rel()
	if s.assets == nil {
		s.assets = map[int64]*releaseAsset{}
	}
	s.assets[ev.Seq] = &releaseAsset{release: p.Release, name: p.Name}
}

// assetAccess is pushAccess for an event on an asset that is there.
func (d *Domain) assetAccess(ev eventlog.Event, repo string, id int64) (access, *releaseAsset, error) {
	a, err := d.pushAccess(ev, repo)
	if err != nil {
		return access{}, nil, err
	}
	asset := a.rs.rel().assets[id]
	if asset == nil {
		return access{}, nil, fmt.Errorf("%w: release asset %d in %s", eventlog.ErrReference, id, repo)
	}
	return a, asset, nil
}

func (p ReleaseAssetEdited) check(d *Domain, ev eventlog.Event) error {
	a, asset, err := d.assetAccess(ev, p.Repo, p.Asset)
	if err != nil {
		return err
	}
	if p.Name == nil && p.Label == nil {
		return fmt.Errorf("%w: an edit of asset %d that changes nothing", eventlog.ErrInvalid, p.Asset)
	}
	if p.Name == nil {
		return nil
	}
	return a.rs.rel().checkAssetName(asset.release, p.Asset, *p.Name)
}

func (p ReleaseAssetEdited) apply(d *Domain, _ eventlog.Event) {
	if p.Name != nil {
		d.state(p.Repo).rel().assets[p.Asset].name = *p.Name
	}
}

func (p ReleaseAssetDeleted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.assetAccess(ev, p.Repo, p.Asset)
	return err
}

func (p ReleaseAssetDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(d.state(p.Repo).rel().assets, p.Asset)
}

// check takes a download from the harness alone, of an asset that is there:
// whether its release may be read was asked as the link was made.
func (p ReleaseAssetDownloaded) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: a download is counted by the twin, not told by %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	rs := d.current(p.Repo)
	if rs == nil || rs.releases == nil || rs.releases.assets[p.Asset] == nil {
		return fmt.Errorf("%w: release asset %d in %s", eventlog.ErrReference, p.Asset, p.Repo)
	}
	return nil
}

func (ReleaseAssetDownloaded) apply(*Domain, eventlog.Event) {}
