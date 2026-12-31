package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// outdatedPosition is what GitHub reads for the position of an outdated
// comment on both of its APIs: 1 (observed 2026-11-29, 8 of 8 outdated
// comments; GitHub's docs call the field closing down).
const outdatedPosition = 1

// filePosition is a file-level comment's position and original position.
const filePosition = 1

// place fills a review comment's diffHunk, position and originalPosition from
// the diff, which is derived from git and never stored (docs/
// domain-pull-requests.md "Review threads and comments"):
//
//   - originalPosition is the line's place in the file's diff of the commit
//     the comment was made on against the pull request's merge base, counted
//     as GitHub does: the first line after the first "@@" header is 1, and
//     every later hunk's header counts as a line;
//   - diffHunk is the hunk containing that line, from its header to the
//     line (the header keeps the whole hunk's counts), as observed;
//   - position is the same at the head while the comment is current, and 1
//     when outdated.
//
// The original diff is against the merge base the thread was made against
// (originalMergeBase), and the current one against the pull request's now
// (mergeBase, frozen once it closes): believed, as GitHub's originalPosition
// is the comment's place in the diff it was written on, which a base change
// (card 132) or merging the base into the head moves. A comment in no diff
// is a fault: one is refused as it is made, and the threads system marks one outdated whose
// line has left the current diff, so it is a bug, and the twin says so rather than invent a hunk.
//
// A file-level comment has no hunk and reads position and originalPosition 1
// (captured 2026-12-02, review-extras: diff_hunk "", both positions 1).
func (e *env) place(ctx context.Context, c *ReviewComment, originalMergeBase, mergeBase, head string) {
	if c.SubjectType == prdomain.OnFile {
		c.DiffHunk, c.Position, c.OriginalPosition = "", filePosition, filePosition
		return
	}
	right := c.Side == "RIGHT"
	fd := fileDiff(e.db, c.RepoID, originalMergeBase, c.OriginalCommitSHA, c.Path)
	pos, hunk, ok := locate(fd, right, c.OriginalLine)
	if !ok {
		panic(fmt.Sprintf("review comment %d on %s line %d is in no diff of %s", c.ID, c.Path, c.OriginalLine, c.OriginalCommitSHA))
	}
	c.OriginalPosition, c.DiffHunk = pos, hunk
	c.Position = outdatedPosition
	if c.Outdated || c.Line == nil {
		return
	}
	now := fileDiff(e.db, c.RepoID, mergeBase, head, c.Path)
	if p, _, ok := locate(now, right, *c.Line); ok {
		c.Position = p
		return
	}
	panic(fmt.Sprintf("current review comment %d on %s line %d is in no diff of %s", c.ID, c.Path, *c.Line, head))
}

// fileDiff is one file's diff between two commits, empty if it doesn't differ.
func fileDiff(db statedb.DB, repoID int64, from, to, path string) gitmodel.FileDiff {
	was, is := map[string]string{}, map[string]string{}
	if content, ok := fileAt(db, repoID, from, path); ok {
		was[path] = content
	}
	if content, ok := fileAt(db, repoID, to, path); ok {
		is[path] = content
	}
	for _, d := range gitmodel.DiffTrees(was, is) {
		if d.Path == path {
			return d
		}
	}
	return gitmodel.FileDiff{Path: path}
}

// locate finds a line of the file (on the new side if right, else the old) in
// the diff, and returns its position and the hunk's text up to it.
func locate(fd gitmodel.FileDiff, right bool, line int) (position int, hunk string, ok bool) {
	p, ok := fd.PlaceOf(line, right)
	if !ok {
		return 0, "", false
	}
	return p.Position, fd.HunkTo(p), true
}

// DiffPlaceAt is the line a diff position names in a file of a pull
// request's diff as of commit (from its merge base to commit, one of its
// commits, or to its head if commit is ""), as a review comment by position
// is placed (cards 134 and 134b; gitmodel.FileDiff.AtPosition): false if
// the position names no line of it.
func (r *Reader) DiffPlaceAt(ctx context.Context, v Viewer, pullID int64, commit, path string, position int) (gitmodel.DiffPlace, bool, error) {
	e := r.env(ctx, v)
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return gitmodel.DiffPlace{}, false, err
	}
	var mergeBase, head sql.NullString
	e.db.Row(`SELECT merge_base_sha, head_sha FROM pulls WHERE id = ?`, []any{pullID}, &mergeBase, &head)
	to := head.String
	if commit != "" {
		to = commit
	}
	fd := fileDiff(e.db, ref.RepoID, mergeBase.String, to, path)
	p, ok := fd.AtPosition(position)
	return p, ok, nil
}

// PullHasCommit reports whether sha (a full SHA, any case) is one of a pull
// request's commits now, as a review on an earlier commit needs (card
// 134b): the commits it has, not those a read lagging a push still shows.
// It answers the SHA in lower case, as the event names it.
func (r *Reader) PullHasCommit(ctx context.Context, v Viewer, pullID int64, sha string) (string, bool, error) {
	e := r.env(ctx, v)
	if _, err := e.requirePull(ctx, pullID); err != nil {
		return "", false, err
	}
	sha = strings.ToLower(sha)
	var n int
	e.db.Row(`SELECT count(*) FROM pull_commits WHERE pull_id = ? AND sha = ?`, []any{pullID, sha}, &n)
	return sha, n > 0, nil
}
