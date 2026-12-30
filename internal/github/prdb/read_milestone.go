package prdb

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Card 095's milestone reads: a repository's milestones, one by number, and
// the labels of the issues in one. Each starts from the repository as the
// viewer sees it (visibleRepo, which binds orgdb.AccessKey), so a hidden
// repository's are ErrNotFound.

// MilestoneSort is how a repository's milestones are ordered.
type MilestoneSort string

// Milestone orders: REST's two (due_on, the default, and completeness) and
// GraphQL's four (MilestoneOrderField).
const (
	MilestonesByDue          MilestoneSort = "due_on"
	MilestonesByCompleteness MilestoneSort = "completeness"
	MilestonesByCreated      MilestoneSort = "created_at"
	MilestonesByUpdated      MilestoneSort = "updated_at"
	MilestonesByNumber       MilestoneSort = "number"
)

// MilestoneQuery is a repository's milestones as asked for: which states, and
// in what order.
type MilestoneQuery struct {
	// Open and Closed say which states are kept; neither keeps every one.
	Open, Closed bool
	Sort         MilestoneSort
	Descending   bool
}

// RepoMilestones lists the milestones of the repository "owner/name" the
// viewer can read, by position, ordered as q says (REST pages by offset, and
// GraphQL's cursors are positions). Ties break by number, and a descending
// order reverses the whole key, ties too (captured: issues-rest 268, two open
// milestones with no issues, completeness descending, came number 2, then 1).
// Milestones with no due date come first ascending, as the database sorts a
// null (captured: 267 and 269). An unknown or hidden repository is
// ErrNotFound.
func (r *Reader) RepoMilestones(ctx context.Context, v Viewer, repo string, q MilestoneQuery, page statedb.PageArgs) (statedb.Paged[Milestone], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[Milestone]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return statedb.Paged[Milestone]{}, err
	}
	all, err := e.repoMilestones(ctx, repoID, q)
	if err != nil {
		return statedb.Paged[Milestone]{}, err
	}
	return paginatePositions(sortMilestones(all, q), page)
}

// repoMilestones are the repository's milestones in the states q keeps.
func (e *env) repoMilestones(ctx context.Context, repoID int64, q MilestoneQuery) ([]Milestone, error) {
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return nil, err
	}
	ids, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT id FROM milestones WHERE repo_id = ? AND (? = '' OR state = ?) ORDER BY number`, repoID, stateWanted(q), stateWanted(q))
	if err != nil {
		return nil, err
	}
	out := make([]Milestone, 0, len(ids))
	for _, id := range ids {
		m, err := e.milestone(ctx, IssueRef{RepoID: repoID, Repo: rp.FullName()}, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, nil
}

// stateWanted is the one state q keeps, "" for either.
func stateWanted(q MilestoneQuery) string {
	switch {
	case q.Open && !q.Closed:
		return "open"
	case q.Closed && !q.Open:
		return "closed"
	}
	return ""
}

// completeness is the share of a milestone's issues that are closed, 0 for
// one with none, in parts of ten thousand so that no division is compared.
func (m Milestone) completeness() int {
	total := m.OpenIssues + m.ClosedIssues
	if total == 0 {
		return 0
	}
	return m.ClosedIssues * 10000 / total
}

// sortMilestones orders by q.Sort, then number, in q's direction.
func sortMilestones(all []Milestone, q MilestoneQuery) []Milestone {
	slices.SortFunc(all, func(a, b Milestone) int {
		var c int
		switch q.Sort {
		case MilestonesByCompleteness:
			c = cmp.Compare(a.completeness(), b.completeness())
		case MilestonesByCreated:
			c = a.CreatedAt.Compare(b.CreatedAt)
		case MilestonesByUpdated:
			c = a.UpdatedAt.Compare(b.UpdatedAt)
		case MilestonesByNumber:
		case MilestonesByDue:
			c = compareDue(a, b)
		default:
			c = compareDue(a, b)
		}
		if c == 0 {
			c = cmp.Compare(a.Number, b.Number)
		}
		if q.Descending {
			return -c
		}
		return c
	})
	return all
}

// compareDue puts a milestone with no due date before one with.
func compareDue(a, b Milestone) int {
	switch {
	case a.DueOn == nil && b.DueOn == nil:
		return 0
	case a.DueOn == nil:
		return -1
	case b.DueOn == nil:
		return 1
	}
	return a.DueOn.Compare(*b.DueOn)
}

// RepoMilestone is the repository's milestone of that number, which the
// viewer can read. An unknown or hidden repository, or no such milestone, is
// ErrNotFound.
func (r *Reader) RepoMilestone(ctx context.Context, v Viewer, repo string, number int64) (Milestone, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Milestone{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Milestone{}, err
	}
	return e.milestoneByNumber(ctx, repoID, repo, number)
}

func (e *env) milestoneByNumber(ctx context.Context, repoID int64, repo string, number int64) (Milestone, error) {
	ids, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var id int64
		return id, scanErr(rows.Scan(&id))
	}, `SELECT id FROM milestones WHERE repo_id = ? AND number = ?`, repoID, number)
	if err != nil {
		return Milestone{}, err
	}
	if len(ids) == 0 {
		return Milestone{}, fmt.Errorf("%w: milestone %d in %s", ErrNotFound, number, repo)
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return Milestone{}, err
	}
	m, err := e.milestone(ctx, IssueRef{RepoID: repoID, Repo: rp.FullName()}, ids[0])
	if err != nil {
		return Milestone{}, err
	}
	return *m, nil
}

// MilestoneLabels lists the labels of the issues and pull requests in a
// milestone, each once, by name (believed: the order of REST's list isn't
// recorded, only an empty one), by position. A milestone the repository
// lacks is ErrNotFound.
func (r *Reader) MilestoneLabels(ctx context.Context, v Viewer, repo string, number int64, page statedb.PageArgs) (statedb.Paged[Label], error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return statedb.Paged[Label]{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return statedb.Paged[Label]{}, err
	}
	m, err := e.milestoneByNumber(ctx, repoID, repo, number)
	if err != nil {
		return statedb.Paged[Label]{}, err
	}
	all, err := e.labels(ctx, repoID, m.Repo, `FROM labels l WHERE l.repo_id = ? AND l.id IN (
		SELECT il.label_id FROM issue_labels il JOIN issues i ON i.id = il.issue_id WHERE i.milestone_id = ?)`, repoID, m.ID)
	if err != nil {
		return statedb.Paged[Label]{}, err
	}
	return paginatePositions(sortLabels(all, LabelsByName, false), page)
}
