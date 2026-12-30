package prproj

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Card 125: the files of a pull request a reader marked viewed
// (markFileAsViewed, unmarkFileAsViewed), read as a changed file's
// viewerViewedState. A mark keeps the file's blob when it was made, so a
// later push that changes the file makes it DISMISSED ("The file has new
// changes since last viewed") without any event of its own: believed, from
// the schema's words; no capture shows the states.

func fileViewTables() []string {
	return []string{
		`CREATE TABLE pull_file_views (
		pull_id INTEGER NOT NULL REFERENCES pulls (id) ON DELETE CASCADE,
		user_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION,
		-- path is the file's path at the head, as the changed files list it
		path TEXT NOT NULL,
		-- blob_sha is the file's blob when it was marked (fileBlobSHA)
		blob_sha TEXT NOT NULL,
		PRIMARY KEY (pull_id, user_id, path)
	) STRICT, WITHOUT ROWID`,
	}
}

// fileBlobSHA is a changed file f's blob in pull request p at head and
// mergeBase (SQL expressions): at the head, or for a removed file at the
// merge base, and a submodule's the commit it pins (Files' rule).
func fileBlobSHA(head, mergeBase string) string {
	return `COALESCE((SELECT CASE g.mode WHEN '160000' THEN (SELECT b.content FROM git_blobs b WHERE b.sha = g.blob_sha) ELSE g.blob_sha END
		FROM git_files g WHERE g.repo_id = p.repo_id AND g.path = f.path
		AND g.sha = CASE f.status WHEN 'removed' THEN ` + mergeBase + ` ELSE ` + head + ` END), '')`
}

// applyFileViewed records the actor's mark on the file, at what the file is
// at the pull request's head now (prdomain.PRFileViewed). The domain checked
// the path is a changed file; marking again moves the mark to now's blob.
func applyFileViewed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRFileViewed) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO pull_file_views (pull_id, user_id, path, blob_sha)
		SELECT f.pull_id, ?, f.path, `+fileBlobSHA("p.head_sha", "p.merge_base_sha")+`
		FROM pull_files f JOIN pulls p ON p.id = f.pull_id WHERE f.pull_id = ? AND f.path = ?
		ON CONFLICT (pull_id, user_id, path) DO UPDATE SET blob_sha = excluded.blob_sha`, user, id, p.Path)
}

// applyFileUnviewed takes the actor's mark on the file away
// (prdomain.PRFileUnviewed); there may be none (the domain keeps no marks).
func applyFileUnviewed(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.PRFileUnviewed) error {
	id, err := pullIDOf(ctx, tx, p.Repo, p.Number)
	if err != nil {
		return err
	}
	user, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return exec(ctx, tx, `DELETE FROM pull_file_views WHERE pull_id = ? AND user_id = ? AND path = ?`, id, user, p.Path)
}

// fileViewFeature is card 125's: the files a reader marked viewed.
func fileViewFeature() feature {
	return feature{
		Name:   "file views",
		Tables: fileViewTables(),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypePRFileViewed:   projection.Checked(checkPRFileViewed, applyFileViewed),
			prdomain.TypePRFileUnviewed: projection.Checked(checkPRFileUnviewed, applyFileUnviewed),
		},
		Bumps: fileViewBumpRules(),
	}
}

// fileViewBumpRules are card 125's rules: a file's viewed
// mark is the reader's own and moves nothing (believed: no capture shows
// one; it isn't a change to the pull request).
func fileViewBumpRules() map[eventlog.Type]rule {
	const why = "domain-pull-requests.md updatedAt: a file marked viewed is the reader's"
	return map[eventlog.Type]rule{
		prdomain.TypePRFileViewed:   none(projection.Believed, why),
		prdomain.TypePRFileUnviewed: none(projection.Believed, why),
	}
}
