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

// scope is which pull requests a write can have changed something of, as SQL on their row of
// pulls, by its own name.
type scope struct {
	where string
	args  []any
}

// everyPull is all there are.
func everyPull() scope { return scope{where: `TRUE`} }

// landedOn is the branch that a push, or what lands as one, moved (prdomain.LandedOn).
func landedOn(tx statedb.Tx, w write.Write) (repo int64, branch string, ok bool) {
	name, branch, number, ok := prdomain.LandedOn(w.Payload)
	if !ok {
		return 0, "", false
	}
	repo = repoIDOf(tx, name)
	if number != 0 {
		branch = statedb.One[string](tx.DB, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repo, number)
	}
	return repo, branch, true
}

// gitScope says of which open pull requests a write can have changed the commits, and false for
// one that touches no git: those from and into the branch that it moved, in this repository or
// from a fork, or the one that it opens, or gives a base.
func gitScope(tx statedb.Tx, w write.Write) (scope, bool) {
	if repo, branch, ok := landedOn(tx, w); ok {
		return scope{`(repo_id = ?1 AND base_branch = ?2 OR head_repo_id = ?1 AND head_branch = ?2)`, []any{repo, branch}}, true
	}
	switch p := w.Payload.(type) {
	case prdomain.PROpened:
		return scope{`id = ?1`, []any{w.Seq}}, true
	case prdomain.PRReopened:
		return pullOf(tx, p), true
	case prdomain.PREdited:
		return pullOf(tx, p), p.Base != nil
	case prdomain.HeadRefDeleted: // those from it keep what they had, and those into it have another base
		return scope{retargetedWhere, []any{w.Seq}}, true
	}
	return scope{}, false
}

// pullOf is the pull request that a write names.
func pullOf(tx statedb.Tx, p prdomain.IssueEvent) scope {
	repo, number := p.Issue()
	return scope{`repo_id = ?1 AND number = ?2`, []any{repoIDOf(tx, repo), number}}
}

// gatePullsOf are the open pull requests of a repository, and those whose head is in it, whose
// gate a write in gateScope can change, by what the gate is made of: what is reported on the head,
// the base's layers, the threads, the commits, and whether the head has the base's tip. For those
// into a branch that moved, it writes the one verdict that the move can have changed.
func gatePullsOf(tx statedb.Tx, w write.Write, repo int64) scope {
	if sha, ok := reportedOn(tx, w); ok {
		return scope{`id IN (SELECT id FROM pulls WHERE repo_id = ?1 AND head_sha = ?2
			UNION ALL SELECT id FROM pulls WHERE repo_id = ?1 AND before_head_sha = ?2)`, []any{repo, sha}}
	}
	switch p := w.Payload.(type) {
	case prdomain.PROpened:
		return scope{`id = ?1`, []any{w.Seq}}
	case prdomain.HeadRefDeleted:
		return scope{retargetedWhere, []any{w.Seq}}
	case prdomain.PRReopened, prdomain.PREdited, prdomain.ReviewSubmitted, prdomain.ReviewCommentDeleted, prdomain.ReviewThreadResolved, prdomain.ReviewThreadUnresolved:
		return pullOf(tx, p.(prdomain.IssueEvent)) //nolint:forcetypeassert // each case is one (issue_event.go)
	}
	if _, branch, ok := landedOn(tx, w); ok {
		// One whose base alone moved keeps its head and what is said of it, but where its
		// commits, which the base may have taken in, are asked for signatures.
		tx.ExecAll(`UPDATE pulls SET checks_behind = base_in_head IS 0 AND `+strictChecksRule("pulls", "base_branch")+`
			WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen, repo, branch)
		return scope{
			`id IN (SELECT id FROM pulls WHERE head_repo_id = ?1 AND head_branch = ?2
				UNION ALL SELECT id FROM pulls WHERE repo_id = ?1 AND base_branch = ?2
					AND EXISTS (SELECT 1 FROM branch_layers l WHERE l.repo_id = ?1 AND l.branch = ?2 AND l.signatures = 1))`,
			[]any{repo, branch},
		}
	}
	return scope{`(repo_id = ?1 OR head_repo_id = ?1)`, []any{repo}}
}

// decidedPulls are the pull requests, closed ones too, whose review decision a write can change.
// It is made of the reviews, of who wrote them, of what the base's layers ask, and, where those ask for
// it, of the owners that a file at the base's tip gives the changed files and of what moved the
// commits that the pull request spans.
func decidedPulls(tx statedb.Tx, w write.Write) scope {
	if repo, branch, ok := landedOn(tx, w); ok {
		return scope{`id IN (SELECT id FROM pulls WHERE head_repo_id = ?1 AND head_branch = ?2
			UNION ALL SELECT id FROM pulls WHERE repo_id = ?1 AND base_branch = ?2
				AND EXISTS (SELECT 1 FROM branch_asks WHERE repo_id = ?1 AND branch = ?2 AND (code_owners = 1 OR last_push = 1)))`, []any{repo, branch}}
	}
	var repo string
	switch p := w.Payload.(type) {
	case prdomain.PROpened:
		return scope{`id = ?1`, []any{w.Seq}}
	case prdomain.PREdited, prdomain.PRReopened, prdomain.ReviewSubmitted, prdomain.ReviewDismissed:
		return pullOf(tx, p.(prdomain.IssueEvent)) //nolint:forcetypeassert // each case is one (issue_event.go)
	case prdomain.RefCreated, prdomain.RefDeleted, prdomain.CommitReverted: // of a branch that no pull request names (checkNoPullOf)
		return scope{where: `FALSE`}
	case prdomain.HeadRefDeleted: // those that have another base, and closed ones into it, where no file is now
		return scope{`(` + retargetedWhere + ` OR repo_id = ?2 AND base_branch = (SELECT head_branch FROM pulls WHERE repo_id = ?2 AND number = ?3))`,
			[]any{w.Seq, repoIDOf(tx, p.Repo), p.Number}}
	case prdomain.BranchRenamed:
		repo = p.Repo
	default:
		var ok bool
		if repo, ok = layerScope(w); !ok {
			return everyPull() // whom the organisation lets write, or whom a team has
		}
	}
	return scope{`repo_id = ?1`, []any{repoIDOf(tx, repo)}}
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
