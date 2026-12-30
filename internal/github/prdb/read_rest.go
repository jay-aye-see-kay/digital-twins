package prdb

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The reads REST has and GraphQL hasn't (card 019): comment listings that
// sort by update time and filter by `since`, and the repository-wide ones,
// whose rows span pull requests. Visibility is decided as everywhere else:
// through the repository, once.

// CommentSort is how REST orders a list of comments.
type CommentSort string

// The comment orders REST's sort parameter names. Created is by ID, which is
// creation order: IDs come from the write sequence and timestamps never
// decrease as it rises.
const (
	CommentsByCreated CommentSort = "created"
	CommentsByUpdated CommentSort = "updated"
)

// CommentQuery selects and orders a list of comments for REST.
type CommentQuery struct {
	Page       statedb.PageArgs
	Sort       CommentSort
	Descending bool
	// Since keeps comments updated at or after it (observed: inclusive, on
	// updated_at, compared to the second's fraction), if set.
	Since *time.Time
	// PullsOnly keeps the comments of pull requests and leaves out plain
	// issues': what an installation token without issues=read reads (card
	// 089).
	PullsOnly bool
	// byCreated is GraphQL's [createdAt, id] keyset, for the reads card 018
	// made; REST's created order is by ID.
	byCreated bool
}

// sinceArg is Since as a stored timestamp. Stored times are whole seconds,
// so a since with a fraction keeps what is at or after the next second
// (observed: since=…:20.5Z leaves out a comment updated at …:20).
func (q CommentQuery) sinceArg() string {
	t := q.Since.UTC()
	if t.Truncate(time.Second) != t {
		t = t.Truncate(time.Second).Add(time.Second)
	}
	return statedb.FormatTime(t)
}

// key sets a listing's sort key for the query's order: GraphQL's created
// column for byCreated, none (the ID) for REST's created, the updated column
// for updated.
func (q CommentQuery) key(key *string, check *func(string) bool, created, updated string) error {
	switch {
	case q.byCreated:
		*key, *check = created, isTimestamp
	case q.Sort == "" || q.Sort == CommentsByCreated:
	case q.Sort == CommentsByUpdated:
		*key, *check = updated, isTimestamp
	default:
		return fmt.Errorf("%w: %q", orgdb.ErrSort, q.Sort)
	}
	return nil
}

// where adds the since filter to a scope's condition.
func (q CommentQuery) where(sc commentScope) ([]string, []any) {
	conds, args := []string{sc.cond}, sc.args
	if q.Since != nil {
		conds, args = append(conds, `c.updated_at >= ?`), append(args, q.sinceArg())
	}
	if q.PullsOnly {
		conds = append(conds, `EXISTS (SELECT 1 FROM issues pi WHERE pi.id = c.issue_id AND pi.pull_id IS NOT NULL)`)
	}
	return conds, args
}

// IssueCommentsOf lists an issue's comments (by issue ID: a plain issue or a
// pull request's) as REST's /issues/{n}/comments does: by ID, ascending, with
// since.
func (r *Reader) IssueCommentsOf(ctx context.Context, v Viewer, issueID int64, q CommentQuery) (statedb.Paged[IssueComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[IssueComment]{}, err
	}
	ref, err := e.requireIssue(ctx, issueID)
	if err != nil {
		return statedb.Paged[IssueComment]{}, err
	}
	return e.issueCommentsIn(ctx, commentScope{repoID: ref.RepoID, cond: `c.issue_id = ?`, args: []any{issueID}},
		func(int64) (IssueRef, error) { return ref, nil }, q)
}

// RepoIssueComments lists the issue comments of every issue and pull request
// of the repository "owner/name", as REST's /issues/comments does. An unknown
// or hidden repository is ErrNotFound.
func (r *Reader) RepoIssueComments(ctx context.Context, v Viewer, repo string, q CommentQuery) (statedb.Paged[IssueComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[IssueComment]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return statedb.Paged[IssueComment]{}, err
	}
	return e.issueCommentsIn(ctx, commentScope{repoID: repoID, cond: `c.issue_id IN (SELECT id FROM issues WHERE repo_id = ?)`, args: []any{repoID}},
		e.cachedIssueRef(ctx), q)
}

// HasMilestone says whether the repository "owner/name" has a milestone of
// that number, open or closed, for REST's milestone filter (GitHub's 422 for
// one that doesn't exist, observed). An unknown or hidden repository is
// ErrNotFound.
func (r *Reader) HasMilestone(ctx context.Context, v Viewer, repo string, number int64) (bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return false, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return false, err
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int, error) {
		var n int
		return n, scanErr(rows.Scan(&n))
	}, `SELECT COUNT(*) FROM milestones WHERE repo_id = ? AND number = ?`, repoID, number)
	if err != nil {
		return false, err
	}
	return rows[0] > 0, nil
}

// PullReviewComments lists a pull request's review comments as REST's
// /pulls/{n}/comments does: replies and outdated ones included, by ID
// ascending unless sorted, with since. Pending comments are left out, even
// for their author (captured 2026-12-02: bravo's list was empty while its
// comment was pending).
func (r *Reader) PullReviewComments(ctx context.Context, v Viewer, pullID int64, q CommentQuery) (statedb.Paged[ReviewComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[ReviewComment]{}, err
	}
	ref, err := e.requirePull(ctx, pullID)
	if err != nil {
		return statedb.Paged[ReviewComment]{}, err
	}
	return e.reviewCommentsIn(ctx, commentScope{
		repoID: ref.RepoID, cond: `c.pull_id = ? AND ` + published, args: []any{pullID},
		ref: func(int64) (PullRef, error) { return ref, nil },
	}, q)
}

// RepoReviewComments lists the review comments of every pull request of the
// repository "owner/name", as REST's /pulls/comments does, without pending
// ones as PullReviewComments (believed: the same rule). An unknown or hidden
// repository is ErrNotFound.
func (r *Reader) RepoReviewComments(ctx context.Context, v Viewer, repo string, q CommentQuery) (statedb.Paged[ReviewComment], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[ReviewComment]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return statedb.Paged[ReviewComment]{}, err
	}
	return e.reviewCommentsIn(ctx, commentScope{repoID: repoID, cond: `p.repo_id = ? AND ` + published, args: []any{repoID}, ref: e.cachedRef(ctx)}, q)
}

// visibleRepo is the ID of the repository "owner/name" if the viewer can read
// it, or ErrNotFound.
func (e *env) visibleRepo(ctx context.Context, repo string) (int64, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT r.id FROM repos r`+orgdb.ViewerJoin+` WHERE r.full_name_key = ? AND`+orgdb.RepoVisible, orgdb.AccessKey(ctx, e.v), strings.ToLower(repo))
	if err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("%w: repository %q", ErrNotFound, repo)
	}
	return rows[0], nil
}

// cachedIssueRef finds the issue of each row of a listing that spans
// several, reading each once.
func (e *env) cachedIssueRef(ctx context.Context) func(int64) (IssueRef, error) {
	refs := map[int64]IssueRef{}
	return func(id int64) (IssueRef, error) {
		if ref, ok := refs[id]; ok {
			return ref, nil
		}
		ref, err := e.requireIssue(ctx, id)
		if err != nil {
			return IssueRef{}, err
		}
		refs[id] = ref
		return ref, nil
	}
}

// cachedRef finds the pull request of each row of a listing that spans
// several, reading each once.
func (e *env) cachedRef(ctx context.Context) func(int64) (PullRef, error) {
	refs := map[int64]PullRef{}
	return func(id int64) (PullRef, error) {
		if ref, ok := refs[id]; ok {
			return ref, nil
		}
		ref, err := e.requirePull(ctx, id)
		if err != nil {
			return PullRef{}, err
		}
		refs[id] = ref
		return ref, nil
	}
}
