package prdb

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// Card 092's reads: a repository's label and milestone by database ID (what a
// mutation's labelIds and milestoneId name). Each starts from the repository as the viewer sees it
// (visibleRepo, which binds orgdb.AccessKey), so a hidden repository's are
// ErrNotFound.

// RepoLabelByID is the label with the database ID in the repository
// "owner/name" the viewer can read, or ErrNotFound.
func (r *Reader) RepoLabelByID(ctx context.Context, v Viewer, repo string, id int64) (Label, error) {
	e := r.env(ctx, v)
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Label{}, err
	}
	rp, err := e.repo(ctx, repoID)
	if err != nil {
		return Label{}, err
	}
	all := e.labels(ctx, repoID, rp.FullName(), `FROM labels l WHERE l.repo_id = ? AND l.id = ? AND l.deleted = 0`, repoID, id)
	if len(all) == 0 {
		return Label{}, fmt.Errorf("%w: label %d in %s", ErrNotFound, id, repo)
	}
	return all[0], nil
}

// RepoMilestoneByID is the milestone with the database ID in the repository
// the viewer can read, or ErrNotFound.
func (r *Reader) RepoMilestoneByID(ctx context.Context, v Viewer, repo string, id int64) (Milestone, error) {
	e := r.env(ctx, v)
	repoID, err := e.visibleRepo(ctx, repo)
	if err != nil {
		return Milestone{}, err
	}
	found := statedb.All(e.db, statedb.Column[int64], `SELECT id FROM milestones WHERE repo_id = ? AND id = ?`, repoID, id)
	if len(found) == 0 {
		return Milestone{}, fmt.Errorf("%w: milestone %d in %s", ErrNotFound, id, repo)
	}
	return e.milestone(ctx, id), nil
}
