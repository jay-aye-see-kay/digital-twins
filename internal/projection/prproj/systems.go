package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// runPullGit recomputes, for the open pull requests the event can have changed, the commits it spans (its
// head, base and merge base), its commits, its changed files and the counts
// that come from them. A closed or merged pull request keeps what it had when it
// closed (frozen_head_sha, frozen_merge_base_sha), as GitHub's does, and is
// not touched: so a push to the head, or a merge that moves the base, can't
// change a finished pull request's files. Which pull requests the event can
// have changed is gitScope's answer, so a comment or a label costs nothing and
// a push costs the pull requests on that branch. With the push lag on (lag.go)
// a push keeps what each read before it, for reads until it arrives.
func runPullGit(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	scope, ok, err := gitScope(ctx, tx, ev)
	if err != nil || !ok {
		return err
	}
	type openPull struct {
		id, repoID                             int64
		base, head                             string
		frozenMergeBse, baseSHA, headSHA, over sql.NullString
	}
	pulls, err := queryAll(ctx, tx, func(r *sql.Rows) (openPull, error) {
		var x openPull
		return x, scanErr(r.Scan(&x.id, &x.repoID, &x.base, &x.head, &x.frozenMergeBse, &x.baseSHA, &x.headSHA, &x.over))
	}, `SELECT id, repo_id, base_branch, head_branch, frozen_merge_base_sha, base_sha, head_sha, merge_base_sha FROM pulls
		WHERE `+pullIsOpen+` AND `+scope.where+` ORDER BY id`, scope.args...)
	if err != nil {
		return err
	}
	lag, err := pushLag(ctx, tx, ev)
	if err != nil {
		return err
	}
	stores := map[int64]*gitmodel.Store{}
	for _, p := range pulls {
		store := stores[p.repoID]
		if store == nil {
			if store, err = loadStore(ctx, tx, p.repoID); err != nil {
				return err
			}
			stores[p.repoID] = store
		}
		if lag > 0 {
			if err := holdBefore(ctx, tx, p.id, ev, ev.At.Add(lag)); err != nil {
				return err
			}
		}
		frozenHead, err := crossHead(ctx, tx, p.id)
		if err != nil {
			return err
		}
		head, mergeBase, ok := store.PullRange(p.base, p.head, frozenHead, p.frozenMergeBse.String)
		if !ok {
			return fmt.Errorf("%w: pull request %d has no head or base commit", projection.ErrFault, p.id)
		}
		var baseSHA string
		if tip, ok := store.Tip(p.base); ok {
			baseSHA = tip.SHA
		}
		if err := recordMoves(ctx, tx, ev, p.id, store, mergeBase, head); err != nil {
			return err
		}
		if p.baseSHA.Valid && p.headSHA.String == head && p.over.Valid && p.over.String == mergeBase && !everywhere(ctx) {
			continue // the commits and files are those from the merge base to the head: a base that moved on leaves them
		}
		if err := writePullGit(ctx, tx, ev, p.id, store, baseSHA, mergeBase, head); err != nil {
			return err
		}
	}
	return nil
}

func writePullGit(ctx context.Context, tx projection.Tx, ev eventlog.Event, id int64, store *gitmodel.Store, baseSHA, mergeBase, head string) error {
	commits := store.Between(mergeBase, head)
	files := store.DiffRange(mergeBase, head)
	var additions, deletions int
	for _, f := range files {
		additions += f.Additions
		deletions += f.Deletions
	}
	if err := exec(ctx, tx, `UPDATE pulls SET head_sha = ?, base_sha = COALESCE(base_sha, ?), merge_base_sha = ?, additions = ?, deletions = ?, changed_files = ?, commit_count = ? WHERE id = ?`,
		head, null(baseSHA), null(mergeBase), additions, deletions, len(files), len(commits), id); err != nil {
		return err
	}
	if err := exec(ctx, tx, `DELETE FROM pull_commits WHERE pull_id = ?`, id); err != nil {
		return err
	}
	for i, sha := range commits {
		if err := exec(ctx, tx, `INSERT INTO pull_commits (pull_id, pos, sha) VALUES (?, ?, ?)`, id, i, sha); err != nil {
			return err
		}
		if err := exec(ctx, tx, `INSERT OR IGNORE INTO pull_commit_arrivals (pull_id, sha, seq, created_at) VALUES (?, ?, ?, ?)`, id, sha, ev.Seq, ts(ev)); err != nil {
			return err
		}
	}
	if err := exec(ctx, tx, `DELETE FROM pull_files WHERE pull_id = ?`, id); err != nil {
		return err
	}
	for _, f := range files {
		if err := exec(ctx, tx, `INSERT INTO pull_files (pull_id, path, status, previous_path, additions, deletions, patch) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			id, f.Path, string(f.Status), null(f.PreviousPath), f.Additions, f.Deletions, shownPatch(f)); err != nil {
			return err
		}
	}
	return nil
}

// GitHub shows a changed file's patch only under both caps: fewer than 3000
// changed lines (additions and deletions) and fewer than 100 KiB of patch.
// Past either the file has its counts and no patch (observed 2026-12-01 in
// the diffs and diff-lines captures: 2999 changes and 102,399 bytes shown,
// 3000 and 102,400 not; docs/diffs.md).
const (
	maxShownChanges    = 3000
	maxShownPatchBytes = 100 << 10
)

// shownPatch is a file's patch as GitHub shows it: none for a binary file or
// one over a cap.
func shownPatch(f gitmodel.FileDiff) string {
	if f.Additions+f.Deletions >= maxShownChanges {
		return ""
	}
	if p := f.Patch(); len(p) < maxShownPatchBytes {
		return p
	}
	return ""
}

// rowQuerier is a projection.Tx or a read-only database handle.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// fileAt is a file's content in a commit.
func fileAt(ctx context.Context, q rowQuerier, repoID int64, sha, path string) (content string, ok bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT b.content FROM git_files f JOIN git_blobs b ON b.sha = f.blob_sha
		WHERE f.repo_id = ? AND f.sha = ? AND f.path = ?`, repoID, sha, path).Scan(&content)
	switch {
	case err == nil:
		return content, true, nil
	case errors.Is(err, sql.ErrNoRows):
		return "", false, nil
	}
	return "", false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
}

// runThreads recomputes, for every open pull request's review threads,
// whether they are outdated and the lines they sit on now.
//
// believed (docs/domain-pull-requests.md "Review threads and comments"): a
// thread on the new side (RIGHT) follows its line through the changes between
// the commit it was made on and the head, and is outdated when the line was
// changed or removed, or the file is no longer in the pull request; a thread
// on the old side (LEFT), or on the whole file (card 034), is outdated only
// when its file leaves the pull request. The line of an outdated thread is
// NULL (observed). GitHub's own rule
// is not documented, so this is the simplest one that fits what was observed.
func runThreads(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	scope, ok, err := gitScope(ctx, tx, ev)
	if err != nil || !ok {
		return err
	}
	return refreshThreads(ctx, tx, `EXISTS (SELECT 1 FROM issues oi WHERE oi.pull_id = p.id AND oi.state = 'open') AND `+scope.where, scope.args)
}

// refreshThreads places the review threads where (on t and p) holds at their
// pull requests' heads: runThreads's work, and a new thread's made on an
// earlier commit (card 134b).
func refreshThreads(ctx context.Context, tx projection.Tx, where string, args []any) error {
	type threadRow struct {
		id, pullID, repoID, line int64
		path, side, origin, head string
		mergeBase, startSide     sql.NullString
		startLine                sql.NullInt64
		inDiff, wholeFile        bool
	}
	threads, err := queryAll(ctx, tx, func(r *sql.Rows) (threadRow, error) {
		var x threadRow
		var inDiff int
		var subject string
		err := r.Scan(&x.id, &x.pullID, &x.repoID, &x.path, &subject, &x.side, &x.line, &x.startLine, &x.startSide, &x.origin, &x.head, &inDiff, &x.mergeBase)
		x.inDiff, x.wholeFile = inDiff == 1, subject == string(prdomain.OnFile)
		return x, scanErr(err)
	}, `SELECT t.id, t.pull_id, p.repo_id, t.path, t.subject_type, t.side, t.line, t.start_line, t.start_side, t.original_commit_sha, p.head_sha,
			EXISTS (SELECT 1 FROM pull_files f WHERE f.pull_id = p.id AND f.path = t.path), p.merge_base_sha
		FROM review_threads t JOIN pulls p ON p.id = t.pull_id WHERE `+where+` ORDER BY t.id`, args...)
	if err != nil {
		return err
	}
	for _, t := range threads {
		outdated, line, start, err := threadNow(ctx, tx, t.repoID, t.path, t.side, t.startSide.String, t.origin, t.head, int(t.line), t.startLine, t.inDiff, t.wholeFile)
		if err != nil {
			return err
		}
		if !outdated && !t.wholeFile {
			// A line that has left the current diff (a base change, card
			// 132, can take the lines around it into the base) is outdated
			// too (believed: GitHub shows a comment only where its line is
			// in the diff, else as outdated).
			if outdated, err = leftDiff(ctx, tx, t.repoID, t.mergeBase.String, t.head, t.path, t.side, t.startSide.String, line, start); err != nil {
				return err
			}
			if outdated {
				line, start = nil, nil
			}
		}
		if err := exec(ctx, tx, `UPDATE review_threads SET is_outdated = ?, current_line = ?, current_start_line = ? WHERE id = ?`,
			b2i(outdated), line, start, t.id); err != nil {
			return err
		}
	}
	return nil
}

// leftDiff reports whether a thread's current line, or its start line (on
// startSide, a range's own), is in no hunk of its file's diff from the merge
// base to the head.
func leftDiff(ctx context.Context, tx projection.Tx, repoID int64, mergeBase, head, path, side, startSide string, line, start any) (bool, error) {
	fd, err := fileDiffOf(ctx, tx, repoID, mergeBase, head, path)
	if err != nil {
		return false, err
	}
	for i, l := range []any{line, start} {
		n, ok := l.(int)
		if !ok {
			if n64, ok64 := l.(int64); ok64 {
				n, ok = int(n64), true
			}
		}
		if !ok {
			continue
		}
		s := side
		if i == 1 && startSide != "" {
			s = startSide
		}
		if _, _, in := locate(fd, s == string(prdomain.Right), n); !in {
			return true, nil
		}
	}
	return false, nil
}

// threadNow works out where a thread is at the head: whether it is outdated
// and the line and start line it sits on, NULL if outdated (or unset). A
// file-level thread (wholeFile) keeps its line while its file is in the diff.
// Each end of a range is placed by its own side (startSide is a range's
// start's, card 134): a line on the old side (LEFT) stays, one on the new
// side (RIGHT) follows its line from the commit it was made on to the head,
// and the thread is outdated if that line changed or went.
func threadNow(ctx context.Context, tx projection.Tx, repoID int64, path, side, startSide, origin, head string, line int, startLine sql.NullInt64, inDiff, wholeFile bool) (outdated bool, curLine, curStart any, err error) {
	if !inDiff {
		return true, nil, nil, nil
	}
	if startSide == "" {
		startSide = side
	}
	if wholeFile || origin == head || (side == string(prdomain.Left) && startSide == side) {
		var start any
		if startLine.Valid {
			start = startLine.Int64
		}
		return false, line, start, nil
	}
	was, okWas, err := fileAt(ctx, tx, repoID, origin, path)
	if err != nil {
		return false, nil, nil, err
	}
	now, okNow, err := fileAt(ctx, tx, repoID, head, path)
	if err != nil {
		return false, nil, nil, err
	}
	// follow is where a line on side s is now, false if it went.
	follow := func(s string, n int) (int, bool) {
		if s == string(prdomain.Left) {
			return n, true
		}
		if !okWas || !okNow {
			return 0, false
		}
		return gitmodel.MapLine(was, now, n)
	}
	mapped, ok := follow(side, line)
	if !ok {
		return true, nil, nil, nil
	}
	var start any
	if startLine.Valid {
		s, ok := follow(startSide, int(startLine.Int64))
		if !ok {
			return true, nil, nil, nil
		}
		start = s
	}
	return false, mapped, start, nil
}

// scope is which open pull requests of a repository an event can have changed:
// a where clause on pulls (p. columns are not used, so it works on the table
// alone or aliased p in the one place that needs it).
type scope struct {
	where string
	args  []any
}

// gitScope says which open pull requests' git state an event can have
// changed, and false if it can't have changed any. Pushes change the pull
// requests whose base is the branch, or whose head is (in this repository,
// or as a fork for another's); a merge moves its base; opening,
// reopening, a base edit and a head deletion change the one pull request (and
// whatever shares its branches); nothing else (a comment, a label, a review)
// touches git, so those events cost nothing here.
func gitScope(ctx context.Context, tx projection.Tx, ev eventlog.Event) (scope, bool, error) {
	var repo string
	var number int
	var branch string
	switch p := ev.Payload.(type) {
	case prdomain.BranchMove:
		var ok bool
		if repo, branch, ok = prdomain.MovedBranchOf(p); !ok {
			return scope{}, false, nil
		}
	case prdomain.PROpened:
		repo, number = p.Repo, -1 // the new pull request is the repository's latest
	case prdomain.PRReopened:
		repo, number = p.Repo, p.Number
	case prdomain.PREdited:
		repo, number = p.Repo, p.Number
	case prdomain.PRMerged:
		repo, number = p.Repo, p.Number
	case prdomain.MergeGroupMerged:
		repo, branch = p.Repo, p.Branch
	case prdomain.HeadRefDeleted:
		repo, number = p.Repo, p.Number
	default:
		return scope{}, false, nil
	}
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return scope{}, false, err
	}
	if number == -1 {
		if number, err = one[int](ctx, tx, `SELECT MAX(number) FROM pulls WHERE repo_id = ?`, repoID); err != nil {
			return scope{}, false, err
		}
	}
	if branch == "" {
		// The branches a pull request's own change can move: its head and base.
		var head, base string
		if err := tx.QueryRowContext(ctx, `SELECT head_branch, base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repoID, number).Scan(&head, &base); err != nil {
			return scope{}, false, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
		}
		// A merge into a fork's branch moves the pull requests from it too.
		return scope{where: `((repo_id = ? AND (number = ? OR head_branch IN (?, ?) OR base_branch IN (?, ?))) OR (head_repo_id = ? AND head_branch = ?))`,
			args: []any{repoID, number, head, base, head, base, repoID, base}}, true, nil
	}
	return scope{where: `((repo_id = ? AND base_branch = ?) OR (head_repo_id = ? AND head_branch = ?))`, args: []any{repoID, branch, repoID, branch}}, true, nil
}

// eventRepo is the repository a pull request event is about, for the
// systems that only need to look there.
func eventRepo(ev eventlog.Event) (string, bool) {
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		return p.Repo, true
	case prdomain.IssueOpened:
		return p.Repo, true
	case prdomain.MergeGroupMerged:
		return p.Repo, true
	case prdomain.IssueEvent:
		repo, _ := p.Issue()
		return repo, true
	}
	return "", false
}

// runCounts recomputes the comment counts of the event's repository's issues,
// the review counts of its pull requests, and its open_issues (its open
// issues and pull requests, as GitHub's: a column of the organisation
// module's table that only this system writes). Only the event's repository
// can have changed, so only it is touched.
func runCounts(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	if _, _, _, lands := prdomain.LandedOn(ev.Payload); lands {
		if err := exec(ctx, tx, countReached, ev.Seq); err != nil {
			return err
		}
	}
	repo, ok := eventRepo(ev)
	if !ok {
		return nil
	}
	where, args := countedIssues(ctx, ev)
	if t, ok := ev.Payload.(prdomain.IssueTransferred); ok { // card 092: the issue's new repository too
		if err := countRepo(ctx, tx, t.To, where, args); err != nil {
			return err
		}
	}
	return countRepo(ctx, tx, repo, where, args)
}

// countRepo is runCounts for one repository, and those of its issues for which where holds.
func countRepo(ctx context.Context, tx projection.Tx, repo, where string, args []any) error {
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE repos SET open_issues = (SELECT COUNT(*) FROM issues i WHERE i.repo_id = repos.id AND i.state = 'open') WHERE id = ?`, repoID); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE issues SET comment_count = (SELECT COUNT(*) FROM issue_comments c WHERE c.issue_id = issues.id) WHERE repo_id = ?1`+where, append([]any{repoID}, args...)...); err != nil {
		return err
	}
	return exec(ctx, tx, `UPDATE pulls SET
		review_comment_count = (SELECT COUNT(*) FROM review_comments c WHERE c.pull_id = pulls.id AND `+published+`),
		review_count = (SELECT COUNT(*) FROM reviews r WHERE r.pull_id = pulls.id AND r.state <> 'pending')
		WHERE repo_id = ?1`+where, append([]any{repoID}, args...)...)
}

// published is the condition that review comment c is published: a pending
// review's comments count for nobody, its author included (captured
// 2026-12-02, review-extras: bravo's review_comments read 0 while its comment
// was pending, and admin's pending comment never counted; one read of alpha's
// counted bravo's, a declared divergence).
const published = `c.published_at IS NOT NULL`

// totalComments is the count GraphQL's totalCommentsCount gives once
// recounted, set on an issues row: issue comments, and a pull request's
// review comments and reviews with a body (none for a plain issue, whose
// pull_id is NULL).
const totalComments = `total_comment_count = (SELECT COUNT(*) FROM issue_comments c WHERE c.issue_id = issues.id)
	+ (SELECT COUNT(*) FROM review_comments c WHERE c.pull_id = issues.pull_id AND ` + published + `)
	+ (SELECT COUNT(*) FROM reviews r WHERE r.pull_id = issues.pull_id AND r.state <> 'pending' AND COALESCE(r.body, '') <> '')`

// runTotalComments is the totalComments system (card 027). GitHub's
// totalCommentsCount is a stored count that only some events recount
// (captured in pr-bumps and review-decision, 2026-11-29): an issue comment
// posted or deleted, a review with comments (a reply too), a review comment
// deleted, a dismissal and a push to the head recount it; a review of a body
// alone, an approval, a close and the other events leave it as it was, so a
// change request with a body can go uncounted until the next recount
// (review-decision's #1 read 3 against 4 to the end). A pending review's
// submission recounts when it holds comments (captured 2026-12-02,
// review-extras); starting and deleting one change nothing counted. believed: the events
// not seen either way (an edit, a merge) don't recount.
func runTotalComments(ctx context.Context, tx projection.Tx, ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case prdomain.BranchMove:
		repo, branch, ok := prdomain.MovedBranchOf(p)
		if !ok {
			return nil
		}
		return exec(ctx, tx, `UPDATE issues SET `+totalComments+` WHERE pull_id IN (SELECT id FROM pulls WHERE `+headPullsWhere+`)`, branch, key(repo))
	case prdomain.ReviewSubmitted:
		n := len(p.Comments)
		if p.Review != 0 {
			var err error
			if n, err = one[int](ctx, tx, `SELECT COUNT(*) FROM review_comments WHERE review_id = ?`, p.Review); err != nil {
				return err
			}
		}
		if n == 0 {
			return nil
		}
		return recountPull(ctx, tx, p.Repo, p.Number)
	case prdomain.IssueCommentPosted, prdomain.IssueCommentDeleted, prdomain.ReviewCommentDeleted, prdomain.ReviewDismissed:
		repo, number := p.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // each case is an IssueEvent (issue_event.go)
		return recountPull(ctx, tx, repo, number)
	}
	return nil
}

func recountPull(ctx context.Context, tx projection.Tx, repo string, number int) error {
	id, err := issueIDOf(ctx, tx, repo, number)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE issues SET `+totalComments+` WHERE id = ?`, id)
}
