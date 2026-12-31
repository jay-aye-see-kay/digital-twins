package prdb

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A system may work everything out again after every write, and most do. Those that a
// large repository made slow do less. After which types one runs at all is a column of the
// write type table (writetypes), which a new type has to fill. Of what one then looks at,
// what it skips is named here, so that a write nobody thought of costs time, and not an
// answer. TestNarrowSystemsMissNothing compares each database with one whose systems skip
// nothing, by either (everywhere), after each write of every story and of random worlds, and
// has each cell of the table seen to be right.

// reportedOn is the commit whose checks a write changes, and false for a write that
// reports on none, or on one that isn't known any more.
func reportedOn(tx statedb.Tx, w write.Write) (sha string, ok bool) {
	switch p := w.Payload.(type) {
	case prdomain.StatusPosted:
		return p.SHA, true
	case prdomain.CheckRunCreated:
		return p.HeadSHA, true
	case prdomain.CheckRunUpdated:
		return statedb.One[string](tx.DB, `SELECT head_sha FROM check_runs WHERE id = ?`, p.Run), true
	case prdomain.WorkflowRunRequested:
		return p.SHA, true
	case prdomain.WorkflowRunRerequested:
		return statedb.One[string](tx.DB, `SELECT s.head_sha FROM workflow_runs w JOIN check_suites s ON s.id = w.suite_id WHERE w.run_id = ?`, p.Run), true
	}
	return "", false
}

// gatePulls are the open pull requests whose gate a write in gateScope can change, as SQL
// on a pulls row (?1 is the write's time, and args follow), by what the gate is made of: what is reported on the head, the base's
// layers, the threads, the commits, and whether the head has the base's tip.
type gatePulls struct {
	where string
	args  []any
}

// gatePullsOf says which they are. For those into a branch that moved, it writes the one
// verdict that the move can have changed.
func gatePullsOf(tx statedb.Tx, w write.Write, repo int64) gatePulls {
	if sha, ok := reportedOn(tx, w); ok {
		return gatePulls{where: `id IN (SELECT id FROM pulls WHERE repo_id = ?2 AND head_sha = ?3
			UNION ALL SELECT id FROM pulls WHERE repo_id = ?2 AND before_head_sha = ?3)`, args: []any{repo, sha}}
	}
	switch p := w.Payload.(type) {
	case prdomain.PROpened:
		return gatePulls{where: `id = ?2`, args: []any{w.Seq}}
	case prdomain.PRReopened, prdomain.PREdited, prdomain.ReviewSubmitted, prdomain.ReviewCommentDeleted, prdomain.ReviewThreadResolved, prdomain.ReviewThreadUnresolved:
		_, number := p.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // each case is an IssueEvent (issue_event.go)
		return gatePulls{where: `repo_id = ?2 AND number = ?3`, args: []any{repo, number}}
	}
	branch, ok := landedOn(tx, w, repo)
	if ok {
		// One whose base alone moved keeps its head and what is said of it, but where its
		// commits, which the base may have taken in, are asked for signatures.
		tx.ExecAll(`UPDATE pulls SET checks_behind = base_in_head IS 0 AND `+strictChecksRule("pulls", "base_branch")+`
			WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen, repo, branch)
		return gatePulls{
			where: `id IN (SELECT id FROM pulls WHERE head_repo_id = ?2 AND head_branch = ?3
				UNION ALL SELECT id FROM pulls WHERE repo_id = ?2 AND base_branch = ?3
					AND EXISTS (SELECT 1 FROM branch_layers l WHERE l.repo_id = ?2 AND l.branch = ?3 AND l.signatures = 1))`,
			args: []any{repo, branch},
		}
	}
	return gatePulls{where: `(repo_id = ?2 OR head_repo_id = ?2)`, args: []any{repo}}
}

// landedOn is the branch that a push, or what lands as one, moved.
func landedOn(tx statedb.Tx, w write.Write, repo int64) (branch string, ok bool) {
	switch p := w.Payload.(type) {
	case prdomain.BranchMove:
		_, branch, ok = prdomain.MovedBranchOf(p)
		return branch, ok
	case prdomain.MergeGroupMerged:
		return p.Branch, true
	case prdomain.PRMerged:
		return statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repo, p.Number), true
	}
	return "", false
}

// countedIssues are the issues of the repository in ?1 whose comments and reviews a write
// can have changed the number of, as SQL on their number: the one it is about, if any.
func countedIssues(w write.Write, everywhere bool) (where string, args []any) {
	if everywhere {
		return ``, nil
	}
	switch p := w.Payload.(type) {
	case prdomain.IssueTransferred: // which has another number where it went
	case prdomain.IssueOpened, prdomain.PROpened, prdomain.MergeGroupMerged: // a new one has none
		return ` AND FALSE`, nil
	case prdomain.IssueEvent:
		_, number := p.Issue()
		return ` AND number = ?2`, []any{number}
	}
	return ``, nil
}
