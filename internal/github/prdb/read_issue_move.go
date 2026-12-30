package prdb

import (
	"context"
	"database/sql"
	"fmt"
)

// Card 092's reads: a repository's label and milestone by database ID (what a
// mutation's labelIds and milestoneId name). Each starts from the repository as the viewer sees it
// (visibleRepo, which binds orgdb.AccessKey), so a hidden repository's are
// ErrNotFound.

// RepoLabelByID is the label with the database ID in the repository
// "owner/name" the viewer can read, or ErrNotFound.
func (r *Reader) RepoLabelByID(ctx context.Context, v Viewer, repo string, id int64) (Label, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Label{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Label{}, err
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return Label{}, err
	}
	all, err := e.labels(ctx, repoID, rp.FullName(), `FROM labels l WHERE l.repo_id = ? AND l.id = ? AND l.deleted = 0`, repoID, id)
	if err != nil {
		return Label{}, err
	}
	if len(all) == 0 {
		return Label{}, fmt.Errorf("%w: label %d in %s", ErrNotFound, id, repo)
	}
	return all[0], nil
}

// RepoMilestoneByID is the milestone with the database ID in the repository
// the viewer can read, or ErrNotFound.
func (r *Reader) RepoMilestoneByID(ctx context.Context, v Viewer, repo string, id int64) (Milestone, error) {
	e, err := r.env(ctx, v)
	if err != nil {
		return Milestone{}, err
	}
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Milestone{}, err
	}
	found, err := queryAll(ctx, e.db, func(rows *sql.Rows) (int64, error) {
		var n int64
		return n, scanErr(rows.Scan(&n))
	}, `SELECT id FROM milestones WHERE repo_id = ? AND id = ?`, repoID, id)
	if err != nil {
		return Milestone{}, err
	}
	if len(found) == 0 {
		return Milestone{}, fmt.Errorf("%w: milestone %d in %s", ErrNotFound, id, repo)
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return Milestone{}, err
	}
	m, err := e.milestone(ctx, IssueRef{RepoID: repoID, Repo: rp.FullName()}, id)
	if err != nil {
		return Milestone{}, err
	}
	return *m, nil
}
