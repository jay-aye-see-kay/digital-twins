package prproj

import (
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a write of a release, of its assets and of a reaction to it is held to
// (docs/domain-releases.md).

// checkRelease is the rules a release must keep after any write, in the order GitHub is believed
// to ask them.
func checkRelease(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess, w prdomain.ReleaseWrite) error {
	if err := w.TagFits(); err != nil {
		return err
	}
	var draft bool
	if db.Get(`SELECT draft FROM releases WHERE repo_id = ? AND tag_name = ? AND id <> ?`, []any{a.ID, w.Tag, w.Self}, &draft) {
		return w.Beside(a.FullName, draft)
	}
	store, err := loadStore(db.Context(), db, a.ID)
	if err != nil {
		return err
	}
	c, tagged, err := prdomain.ReleaseCommit(store, a.DefaultBranch, w.Tag, w.Target)
	if err != nil {
		return err
	}
	if !w.Draft && !tagged {
		// Publishing makes the tag, as whoever publishes would by a push.
		if err := checkRefCreated(db, ev, prdomain.RefCreated{Repo: a.FullName, Ref: gitmodel.TagsPrefix + w.Tag, SHA: c.SHA}); err != nil {
			return err
		}
	}
	var latest int64
	db.Get(`SELECT id FROM releases WHERE repo_id = ? AND is_latest`, []any{a.ID}, &latest)
	return w.LatestFits(latest)
}

// releaseIn is pushAccess for a write to a release that is there, and the release as it is.
func releaseIn(db projection.DB, ev eventlog.Event, repo string, id int64) (orgproj.RepoAccess, prdomain.ReleaseWrite, error) {
	was := prdomain.ReleaseWrite{Self: id}
	a, err := pushAccess(db, ev, repo)
	if err == nil && !db.Get(`SELECT tag_name, IIF(target_given, target_commitish, ''), draft, prerelease FROM releases WHERE repo_id = ? AND id = ?`,
		[]any{a.ID, id}, &was.Tag, &was.Target, &was.Draft, &was.Prerelease) {
		err = fmt.Errorf("%w: release %d in %s", eventlog.ErrReference, id, repo)
	}
	return a, was, err
}

func checkReleaseCreated(db projection.DB, ev eventlog.Event, p prdomain.ReleaseCreated) error {
	a, err := pushAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	return checkRelease(db, ev, a, p.Written())
}

func checkReleaseEdited(db projection.DB, ev eventlog.Event, p prdomain.ReleaseEdited) error {
	a, was, err := releaseIn(db, ev, p.Repo, p.Release)
	if err != nil {
		return err
	}
	w, err := p.Written(was)
	if err != nil {
		return err
	}
	return checkRelease(db, ev, a, w)
}

func checkReleasePublished(db projection.DB, ev eventlog.Event, p prdomain.ReleasePublished) error {
	a, was, err := releaseIn(db, ev, p.Repo, p.Release)
	if err != nil {
		return err
	}
	w, err := p.Written(was)
	if err != nil {
		return err
	}
	return checkRelease(db, ev, a, w)
}

func checkReleaseDeleted(db projection.DB, ev eventlog.Event, p prdomain.ReleaseDeleted) error {
	_, _, err := releaseIn(db, ev, p.Repo, p.Release)
	return err
}

// checkAssetName is the rule for an asset's name in its release: one GitHub keeps as it is, that no
// other asset of the release has.
func checkAssetName(db projection.DB, release, self int64, name string) error {
	if err := prdomain.AssetNameFits(name); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM release_assets WHERE release_id = ? AND name = ? AND id <> ?`, release, name, self) {
		return fmt.Errorf("%w: %w: %q", eventlog.ErrExists, prdomain.ErrReleaseAssetTaken, name)
	}
	return nil
}

func checkReleaseAssetUploaded(db projection.DB, ev eventlog.Event, p prdomain.ReleaseAssetUploaded) error {
	if _, _, err := releaseIn(db, ev, p.Repo, p.Release); err != nil {
		return err
	}
	if err := checkAssetName(db, p.Release, 0, p.Name); err != nil {
		return err
	}
	var assets int
	db.Get(`SELECT count(*) FROM release_assets WHERE release_id = ?`, []any{p.Release}, &assets)
	return p.Fits(blob.In(db), assets)
}

// assetIn is pushAccess for a write to an asset that is there, and the release it is of.
func assetIn(db projection.DB, ev eventlog.Event, repo string, id int64) (release int64, err error) {
	a, err := pushAccess(db, ev, repo)
	if err == nil && !db.Get(`SELECT release_id FROM release_assets WHERE repo_id = ? AND id = ?`, []any{a.ID, id}, &release) {
		err = fmt.Errorf("%w: release asset %d in %s", eventlog.ErrReference, id, repo)
	}
	return release, err
}

func checkReleaseAssetEdited(db projection.DB, ev eventlog.Event, p prdomain.ReleaseAssetEdited) error {
	release, err := assetIn(db, ev, p.Repo, p.Asset)
	switch {
	case err != nil:
		return err
	case p.Name == nil && p.Label == nil:
		return fmt.Errorf("%w: an edit of asset %d that changes nothing", eventlog.ErrInvalid, p.Asset)
	case p.Name == nil:
		return nil
	}
	return checkAssetName(db, release, p.Asset, *p.Name)
}

func checkReleaseAssetDeleted(db projection.DB, ev eventlog.Event, p prdomain.ReleaseAssetDeleted) error {
	_, err := assetIn(db, ev, p.Repo, p.Asset)
	return err
}

// checkReleaseAssetDownloaded takes a download from the harness alone, of an asset that is there:
// whether its release may be read was asked as the link was made.
func checkReleaseAssetDownloaded(db projection.DB, ev eventlog.Event, p prdomain.ReleaseAssetDownloaded) error {
	if ev.Actor != orgdomain.HarnessActor {
		return fmt.Errorf("%w: a download is counted by the twin, not told by %q", eventlog.ErrNotAllowed, ev.Actor)
	}
	if !db.Has(`SELECT 1 FROM release_assets a JOIN repos r ON r.id = a.repo_id WHERE r.full_name_key = ? AND a.id = ?`, key(p.Repo), p.Asset) {
		return fmt.Errorf("%w: release asset %d in %s", eventlog.ErrReference, p.Asset, p.Repo)
	}
	return nil
}

// checkReleaseReaction is checkCommitCommentReaction for one to a published release.
func checkReleaseReaction(db projection.DB, ev eventlog.Event, repo string, id int64, content prdomain.Content, adds bool) error {
	a, err := repoAccess(db, ev, repo, orgdomain.Read)
	if err != nil {
		return err
	}
	if !slices.Contains(prdomain.ReleaseContents(), content) {
		return fmt.Errorf("%w: reaction %q to a release (want +1, laugh, heart, hooray, rocket or eyes)", eventlog.ErrInvalid, content)
	}
	var draft bool
	if !db.Get(`SELECT draft FROM releases WHERE repo_id = ? AND id = ?`, []any{a.ID, id}, &draft) {
		return fmt.Errorf("%w: release %d in %s", eventlog.ErrReference, id, repo)
	}
	if draft {
		return fmt.Errorf("%w: release %d in %s", prdomain.ErrDraftReaction, id, repo)
	}
	return reactsOnce(ev, content, adds, db.Has(`SELECT 1 FROM release_reactions WHERE release_id = ? AND user_id = ? AND content = ?`, id, a.By.ID, string(content)))
}
