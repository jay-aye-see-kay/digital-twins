package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The issue link reads (card 097, docs/domain-issues.md#sub-issues-dependencies-and-pins):
// an issue's sub-issues and parent, the issues that block it and those it
// blocks, its summaries, and a repository's pinned issues. A list holds only
// the issues the viewer can read (a sub-issue may be in another repository);
// a summary counts every link, whoever asks (believed).

// IssueLinks are the counts behind an issue's two summaries.
type IssueLinks struct {
	// SubTotal and SubCompleted are the sub-issues, and those that are
	// closed.
	SubTotal, SubCompleted int
	// BlockedBy and Blocking count the open issues that block it and the
	// open issues it blocks (GraphQL: "Count of issues this issue is
	// blocked by"; captured: a closed issue it blocked wasn't counted,
	// issues-rest 238); TotalBlockedBy and TotalBlocking count both open and
	// closed.
	BlockedBy, Blocking, TotalBlockedBy, TotalBlocking int
}

// LinkedIssue is the issue, or a pull request's, that something else names by its database
// ID: ErrNotFound where the viewer isn't shown it, by their token's permissions too.
func (r *Reader) LinkedIssue(ctx context.Context, v Viewer, issueID int64) (Issue, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Issue{}, err
	}
	found, err := e.visibleIssues(ctx, []int64{issueID})
	if err != nil {
		return Issue{}, err
	}
	if len(found) == 0 {
		return Issue{}, fmt.Errorf("%w: issue %d", ErrNotFound, issueID)
	}
	return found[0], nil
}

// PercentCompleted is the share of the sub-issues that are closed, rounded
// (believed: the captures have 1 of 1 and 1 of 2; 0 with none).
func (l IssueLinks) PercentCompleted() int {
	if l.SubTotal == 0 {
		return 0
	}
	return int(math.Round(100 * float64(l.SubCompleted) / float64(l.SubTotal)))
}

// IssueLinks reads the counts for an issue the viewer can read.
func (r *Reader) IssueLinks(ctx context.Context, v Viewer, issueID int64) (IssueLinks, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return IssueLinks{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return IssueLinks{}, err
	}
	var l IssueLinks
	row := e.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM sub_issues WHERE parent_id = ?1),
		(SELECT COUNT(*) FROM sub_issues s JOIN issues c ON c.id = s.issue_id WHERE s.parent_id = ?1 AND c.state <> 'open'),
		(SELECT COUNT(*) FROM issue_blocks b JOIN issues c ON c.id = b.blocking_id WHERE b.issue_id = ?1 AND c.state = 'open'),
		(SELECT COUNT(*) FROM issue_blocks b JOIN issues c ON c.id = b.issue_id WHERE b.blocking_id = ?1 AND c.state = 'open'),
		(SELECT COUNT(*) FROM issue_blocks WHERE issue_id = ?1),
		(SELECT COUNT(*) FROM issue_blocks WHERE blocking_id = ?1)`, issueID)
	if err := row.Scan(&l.SubTotal, &l.SubCompleted, &l.BlockedBy, &l.Blocking, &l.TotalBlockedBy, &l.TotalBlocking); err != nil {
		return IssueLinks{}, fmt.Errorf("%w: issue links: %w", projection.ErrDatabase, err)
	}
	return l, nil
}

// visibleIssues reads the issues with these IDs, in the order given, that the
// viewer can read, by their token's permissions too (issuesShown): they are named by
// something else, which may be in another repository.
func (e *env) visibleIssues(ctx context.Context, issueIDs []int64) ([]Issue, error) {
	var out []Issue
	for _, id := range issueIDs {
		rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (issueRow, error) { return scanIssue(rows.Scan) },
			`SELECT `+issueColumns+` `+issueFrom+` WHERE `+orgproj.RepoVisible+` AND `+issuesShown(ctx, e.v)+` AND i.id = ?`, orgproj.AccessKey(ctx, e.v), id)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			continue
		}
		is, err := e.issue(ctx, rows[0])
		if err != nil {
			return nil, err
		}
		out = append(out, is)
	}
	return out, nil
}

// linkedIssues is the visible issues a query of one column of IDs names.
func (e *env) linkedIssues(ctx context.Context, issueID int64, query string) ([]Issue, error) {
	linked, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, query, issueID)
	if err != nil {
		return nil, err
	}
	return e.visibleIssues(ctx, linked)
}

// SubIssues lists an issue's sub-issues in priority order (captured:
// issues-rest 226 and 232, the second after a reprioritize), by position.
func (r *Reader) SubIssues(ctx context.Context, v Viewer, issueID int64, page projection.PageArgs) (projection.Paged[Issue], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Issue]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[Issue]{}, err
	}
	all, err := e.linkedIssues(ctx, issueID, `SELECT issue_id FROM sub_issues WHERE parent_id = ? ORDER BY rank`)
	if err != nil {
		return projection.Paged[Issue]{}, err
	}
	return paginatePositions(all, page)
}

// ParentIssue is the issue's parent, ErrNotFound when it has none or the
// viewer can't read it (captured: issues-rest 228 and 229).
func (r *Reader) ParentIssue(ctx context.Context, v Viewer, issueID int64) (Issue, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Issue{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return Issue{}, err
	}
	all, err := e.linkedIssues(ctx, issueID, `SELECT parent_id FROM sub_issues WHERE issue_id = ?`)
	if err != nil {
		return Issue{}, err
	}
	if len(all) == 0 {
		return Issue{}, fmt.Errorf("%w: parent of issue %d", ErrNotFound, issueID)
	}
	return all[0], nil
}

// DependencyOrder is how a list of an issue's dependencies is ordered:
// GraphQL's IssueDependencyOrder.
type DependencyOrder struct {
	// ByCreated orders by the other issue's creation time instead of when
	// the dependency was added.
	ByCreated bool
	// Ascending is oldest first; the default is newest first (GraphQL's
	// default is {field: DEPENDENCY_ADDED_AT, direction: DESC}).
	Ascending bool
}

// Blockers lists the issues that block the issue, in the order, by position.
func (r *Reader) Blockers(ctx context.Context, v Viewer, issueID int64, order DependencyOrder, page projection.PageArgs) (projection.Paged[Issue], error) {
	return r.dependencies(ctx, v, issueID, `SELECT blocking_id FROM issue_blocks WHERE issue_id = ?`, "blocking_id", order, page)
}

// Blocking lists the issues the issue blocks, in the order, by position.
func (r *Reader) Blocking(ctx context.Context, v Viewer, issueID int64, order DependencyOrder, page projection.PageArgs) (projection.Paged[Issue], error) {
	return r.dependencies(ctx, v, issueID, `SELECT issue_id FROM issue_blocks WHERE blocking_id = ?`, "issue_id", order, page)
}

func (r *Reader) dependencies(ctx context.Context, v Viewer, issueID int64, query, other string, order DependencyOrder, page projection.PageArgs) (projection.Paged[Issue], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[Issue]{}, err
	}
	if _, err := e.requireIssue(ctx, issueID); err != nil {
		return projection.Paged[Issue]{}, err
	}
	key := "seq"
	if order.ByCreated {
		key = "(SELECT created_at FROM issues WHERE id = " + other + "), seq"
	}
	dir := " DESC"
	if order.Ascending {
		dir = ""
	}
	// key and other are this package's constants, never a caller's.
	all, err := e.linkedIssues(ctx, issueID, query+` ORDER BY `+key+dir)
	if err != nil {
		return projection.Paged[Issue]{}, err
	}
	return paginatePositions(all, page)
}

// PinnedIssue is an issue pinned to its repository.
type PinnedIssue struct {
	// ID is the sequence of the event that pinned it.
	ID       int64
	RepoID   int64
	Issue    Issue
	PinnedBy orgproj.Account
	PinnedAt time.Time
}

// NodeID is the pinned issue's node ID (believed: no capture read one).
func (p PinnedIssue) NodeID() string { return ids.NodeInRepo(ids.PinnedIssue, p.RepoID, p.ID) }

type pinRow struct {
	id, issueID, by int64
	at              string
}

func (e *env) pinned(ctx context.Context, cond string, args ...any) ([]PinnedIssue, error) {
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (pinRow, error) {
		var p pinRow
		return p, scanErr(rows.Scan(&p.id, &p.issueID, &p.by, &p.at))
	}, `SELECT p.id, p.issue_id, p.pinned_by, p.pinned_at FROM pinned_issues p JOIN issues i ON i.id = p.issue_id WHERE `+cond+` ORDER BY p.id`, args...)
	if err != nil {
		return nil, err
	}
	var out []PinnedIssue
	for _, p := range rows {
		is, err := e.visibleIssues(ctx, []int64{p.issueID})
		if err != nil {
			return nil, err
		}
		if len(is) == 0 {
			continue
		}
		by, err := e.account(ctx, p.by)
		if err != nil {
			return nil, err
		}
		at, err := parseTime(p.at, "pinned_at", p.id)
		if err != nil {
			return nil, err
		}
		out = append(out, PinnedIssue{ID: p.id, RepoID: is[0].RepoID, Issue: is[0], PinnedBy: by, PinnedAt: at})
	}
	return out, nil
}

// PinnedIssues lists a repository's pinned issues in the order they were
// pinned (believed), by position. The repository is visible to the viewer or
// ErrNotFound.
func (r *Reader) PinnedIssues(ctx context.Context, v Viewer, repoID int64, page projection.PageArgs) (projection.Paged[PinnedIssue], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return projection.Paged[PinnedIssue]{}, err
	}
	all, err := e.pinned(ctx, `i.repo_id = ?`, repoID)
	if err != nil {
		return projection.Paged[PinnedIssue]{}, err
	}
	return paginatePositions(all, page)
}

// PinOf is the issue's pin, ok false when it isn't pinned.
func (r *Reader) PinOf(ctx context.Context, v Viewer, issueID int64) (PinnedIssue, bool, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return PinnedIssue{}, false, err
	}
	all, err := e.pinned(ctx, `p.issue_id = ?`, issueID)
	if err != nil || len(all) == 0 {
		return PinnedIssue{}, false, err
	}
	return all[0], true, nil
}
