package prproj

import (
	"context"
	"database/sql"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// A system may work everything out again after every event, and most do. Those that a
// large repository made slow look only where the event can have changed something: what
// they skip is named here, so that an event type nobody thought of costs time, and not an
// answer. TestNarrowSystemsMissNothing compares each database with one whose systems skip
// nothing (everywhere), after each event of every story and of random worlds.

type everywhereKey struct{}

// everywhere is whether the systems are to skip nothing (Module.everywhere).
func everywhere(ctx context.Context) bool { return ctx.Value(everywhereKey{}) != nil }

// besidePulls is whether an event only says something of a commit or of an issue: it
// changes no ref, no rule or ruleset, nobody's permission, and no pull request, its base,
// files or reviews. So the rules and layers each branch gets and every reviewDecision stay
// what they are.
func besidePulls(p eventlog.Payload) bool {
	switch p.(type) {
	case prdomain.StatusPosted, prdomain.CheckRunCreated, prdomain.CheckRunUpdated, prdomain.CheckSuiteCreated,
		prdomain.WorkflowRunRequested, prdomain.WorkflowRunRerequested, prdomain.WorkflowRunCancelRequested, prdomain.WorkflowRunDeleted,
		prdomain.IssueCommentPosted, prdomain.IssueCommentEdited, prdomain.IssueCommentDeleted, prdomain.ReactionAdded, prdomain.ReactionRemoved:
		return true
	}
	return false
}

// unlessBeside is a system that has nothing to do after an event besidePulls.
func unlessBeside(run func(context.Context, *sql.Tx, eventlog.Event) error) func(context.Context, *sql.Tx, eventlog.Event) error {
	return func(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
		if besidePulls(ev.Payload) && !everywhere(ctx) {
			return nil
		}
		return run(ctx, tx, ev)
	}
}

// reportedOn is the commit whose checks an event changes, and false for an event that
// reports on none, or on one that isn't known any more.
func reportedOn(ctx context.Context, tx *sql.Tx, ev eventlog.Event) (sha string, ok bool, err error) {
	switch p := ev.Payload.(type) {
	case prdomain.StatusPosted:
		return p.SHA, true, nil
	case prdomain.CheckRunCreated:
		return p.HeadSHA, true, nil
	case prdomain.CheckRunUpdated:
		sha, err = one[string](ctx, tx, `SELECT head_sha FROM check_runs WHERE id = ?`, p.Run)
		return sha, true, err
	case prdomain.WorkflowRunRequested:
		return p.SHA, true, nil
	case prdomain.WorkflowRunRerequested:
		sha, err = one[string](ctx, tx, `SELECT s.head_sha FROM workflow_runs w JOIN check_suites s ON s.id = w.suite_id WHERE w.run_id = ?`, p.Run)
		return sha, true, err
	}
	return "", false, nil
}

// gatePulls are the open pull requests whose gate an event in gateScope can change, as SQL
// on a pulls row (?1 is the event's time, and args follow), by what the gate is made of: what is reported on the head, the base's
// layers, the threads, the commits, and whether the head has the base's tip.
type gatePulls struct {
	where string
	args  []any
}

// gatePullsOf says which they are. For those into a branch that moved, it writes the one
// verdict that the move can have changed.
func gatePullsOf(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repo int64) (gatePulls, error) {
	all := gatePulls{where: `(repo_id = ?2 OR head_repo_id = ?2)`, args: []any{repo}}
	if everywhere(ctx) {
		return all, nil
	}
	if sha, ok, err := reportedOn(ctx, tx, ev); err != nil || ok {
		return gatePulls{where: `id IN (SELECT id FROM pulls WHERE repo_id = ?2 AND head_sha = ?3
			UNION ALL SELECT id FROM pulls WHERE repo_id = ?2 AND before_head_sha = ?3)`, args: []any{repo, sha}}, err
	}
	switch p := ev.Payload.(type) {
	case prdomain.PROpened:
		return gatePulls{where: `id = ?2`, args: []any{ev.Seq}}, nil
	case prdomain.PRReopened, prdomain.PREdited, prdomain.ReviewSubmitted, prdomain.ReviewCommentDeleted, prdomain.ReviewThreadResolved, prdomain.ReviewThreadUnresolved:
		_, number := p.(prdomain.IssueEvent).Issue() //nolint:forcetypeassert // each case is an IssueEvent (issue_event.go)
		return gatePulls{where: `repo_id = ?2 AND number = ?3`, args: []any{repo, number}}, nil
	}
	branch, ok, err := landedOn(ctx, tx, ev, repo)
	if ok {
		// One whose base alone moved keeps its head and what is said of it, but where its
		// commits, which the base may have taken in, are asked for signatures.
		if err := exec(ctx, tx, `UPDATE pulls SET checks_behind = base_in_head IS 0 AND `+strictChecksRule("pulls", "base_branch")+`
			WHERE repo_id = ? AND base_branch = ? AND `+pullIsOpen, repo, branch); err != nil {
			return all, err
		}
		return gatePulls{
			where: `id IN (SELECT id FROM pulls WHERE head_repo_id = ?2 AND head_branch = ?3
				UNION ALL SELECT id FROM pulls WHERE repo_id = ?2 AND base_branch = ?3
					AND EXISTS (SELECT 1 FROM branch_layers l WHERE l.repo_id = ?2 AND l.branch = ?3 AND l.signatures = 1))`,
			args: []any{repo, branch},
		}, nil
	}
	return all, err
}

// landedOn is the branch that a push, or what lands as one, moved.
func landedOn(ctx context.Context, tx *sql.Tx, ev eventlog.Event, repo int64) (branch string, ok bool, err error) {
	switch p := ev.Payload.(type) {
	case prdomain.BranchMove:
		_, branch, ok = prdomain.MovedBranchOf(p)
		return branch, ok, nil
	case prdomain.MergeGroupMerged:
		return p.Branch, true, nil
	case prdomain.PRMerged:
		branch, err = one[string](ctx, tx, `SELECT base_branch FROM pulls WHERE repo_id = ? AND number = ?`, repo, p.Number)
		return branch, err == nil, err
	}
	return "", false, nil
}

// countedIssues are the issues of the repository in ?1 whose comments and reviews an event
// can have changed the number of, as SQL on their number: the one it is about.
func countedIssues(ctx context.Context, ev eventlog.Event) (where string, args []any) {
	_, moved := ev.Payload.(prdomain.IssueTransferred) // which has another number where it went
	if about, ok := ev.Payload.(prdomain.IssueEvent); ok && !moved && !everywhere(ctx) {
		_, number := about.Issue()
		return ` AND number = ?2`, []any{number}
	}
	return ``, nil
}
