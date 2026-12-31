package prdb

import (
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The pull request events card 128 adds to those the state writes for
// each cause (docs/domain-pull-requests.md#the-timeline): a base branch
// changed by an edit, and a head or base branch force-pushed. All believed:
// no capture has a pull request's timeline or these events' REST shapes.

// preMove reads the tip of the branch a cause is about to move.
func preMove(tx statedb.Tx, repo, branch string) movedBranch {
	repoID := repoIDOf(tx, repo)
	return movedBranch{repoID: repoID, branch: branch, tip: tipOf(tx.DB, repoID, branch)}
}

// tipOf is the tip of a branch, "" for one that isn't there.
func tipOf(db statedb.DB, repo int64, branch string) (sha string) {
	db.Get(`SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, []any{repo, branch}, &sha)
	return sha
}

// baseChanged writes base_ref_changed when an edit moved the pull request to
// another base: the old branch in prev and the new in name.
func (r *eventRecorder) baseChanged(base *string) {
	if base == nil || *base == r.pre.base {
		return
	}
	row := r.own(evBaseRefChanged)
	row.prev, row.name = r.pre.base, *base
	r.add(row)
}

// forcePushes writes head_ref_force_pushed on each open pull request whose
// head is a branch a cause moved to a commit its old tip isn't an ancestor
// of, and base_ref_force_pushed on each whose base it is: the old tip in
// prev, the new in commit_sha, the branch in name. Believed: only open pull
// requests get one (a closed one's head no longer moves it, docs), a branch
// made or deleted is no force push, and the pusher is the actor.
func (r *eventRecorder) forcePushes() bool {
	m := r.pre.moved
	if m.branch == "" || m.tip == "" {
		return false
	}
	tip := tipOf(r.tx.DB, m.repoID, m.branch)
	if tip == "" || tip == m.tip {
		return true
	}
	type affected struct {
		issue int64
		kind  string
	}
	rows := statedb.All(r.tx.DB, func(rows *sql.Rows) (affected, error) {
		var a affected
		return a, rows.Scan(&a.issue, &a.kind)
	}, `SELECT i.id, CASE WHEN pulls.head_repo_id = ?1 AND pulls.head_branch = ?2 THEN '`+evHeadRefForcePushed+`' ELSE '`+evBaseRefForcePushed+`' END
		FROM pulls JOIN issues i ON i.pull_id = pulls.id
		WHERE `+pullIsOpen+` AND ((pulls.head_repo_id = ?1 AND pulls.head_branch = ?2) OR (pulls.repo_id = ?1 AND pulls.base_branch = ?2))
		ORDER BY i.id`, m.repoID, m.branch)
	if len(rows) == 0 {
		return true
	}
	ancestor := statedb.One[int](r.tx.DB, `WITH RECURSIVE anc(sha) AS (SELECT ?2 UNION SELECT p.parent_sha FROM git_parents p JOIN anc ON p.sha = anc.sha WHERE p.repo_id = ?1)
		SELECT EXISTS (SELECT 1 FROM anc WHERE sha = ?3)`, m.repoID, tip, m.tip)
	if ancestor == 1 {
		return true
	}
	for _, a := range rows {
		r.add(issueEventRow{issueID: a.issue, kind: a.kind, prev: m.tip, sha: tip, name: m.branch})
	}
	return true
}
