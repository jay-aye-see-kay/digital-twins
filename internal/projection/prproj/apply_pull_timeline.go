package prproj

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// The pull request events card 128 adds to those the projection writes for
// each cause (docs/domain-pull-requests.md#the-timeline): a base branch
// changed by an edit, and a head or base branch force-pushed. All believed:
// no capture has a pull request's timeline or these events' REST shapes.

// preMove reads the tip of the branch a cause is about to move.
func preMove(ctx context.Context, tx projection.Tx, repo, branch string) (movedBranch, error) {
	repoID, err := repoIDOf(ctx, tx, repo)
	if err != nil {
		return movedBranch{}, err
	}
	m := movedBranch{repoID: repoID, branch: branch}
	err = tx.QueryRowContext(ctx, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, branch).Scan(&m.tip)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return movedBranch{}, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	return m, nil
}

// baseChanged writes base_ref_changed when an edit moved the pull request to
// another base: the old branch in prev and the new in name.
func (r *eventRecorder) baseChanged(base *string) error {
	if base == nil || *base == r.pre.base {
		return nil
	}
	row := r.own(evBaseRefChanged)
	row.prev, row.name = r.pre.base, *base
	return r.add(row)
}

// forcePushes writes head_ref_force_pushed on each open pull request whose
// head is a branch a cause moved to a commit its old tip isn't an ancestor
// of, and base_ref_force_pushed on each whose base it is: the old tip in
// prev, the new in commit_sha, the branch in name. Believed: only open pull
// requests get one (a closed one's head no longer moves it, docs), a branch
// made or deleted is no force push, and the pusher is the actor.
func (r *eventRecorder) forcePushes() (bool, error) {
	m := r.pre.moved
	if m.branch == "" || m.tip == "" {
		return false, nil
	}
	var tip string
	err := r.tx.QueryRowContext(r.ctx, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, m.repoID, m.branch).Scan(&tip)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && tip == m.tip) {
		return true, nil
	}
	if err != nil {
		return true, fmt.Errorf("%w: %w", projection.ErrDatabase, err)
	}
	type affected struct {
		issue int64
		kind  string
	}
	rows, err := queryAll(r.ctx, r.tx, func(rows *sql.Rows) (affected, error) {
		var a affected
		return a, scanErr(rows.Scan(&a.issue, &a.kind))
	}, `SELECT i.id, CASE WHEN pulls.head_repo_id = ?1 AND pulls.head_branch = ?2 THEN '`+evHeadRefForcePushed+`' ELSE '`+evBaseRefForcePushed+`' END
		FROM pulls JOIN issues i ON i.pull_id = pulls.id
		WHERE `+pullIsOpen+` AND ((pulls.head_repo_id = ?1 AND pulls.head_branch = ?2) OR (pulls.repo_id = ?1 AND pulls.base_branch = ?2))
		ORDER BY i.id`, m.repoID, m.branch)
	if err != nil || len(rows) == 0 {
		return true, err
	}
	ancestor, err := one[int](r.ctx, r.tx, `WITH RECURSIVE anc(sha) AS (SELECT ?2 UNION SELECT p.parent_sha FROM git_parents p JOIN anc ON p.sha = anc.sha WHERE p.repo_id = ?1)
		SELECT EXISTS (SELECT 1 FROM anc WHERE sha = ?3)`, m.repoID, tip, m.tip)
	if err != nil || ancestor == 1 {
		return true, err
	}
	for _, a := range rows {
		if err := r.add(issueEventRow{issueID: a.issue, kind: a.kind, prev: m.tip, sha: tip, name: m.branch}); err != nil {
			return true, err
		}
	}
	return true, nil
}
