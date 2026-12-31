package prdb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// The lists of GitHub Actions (card 305): a repository's or a workflow's runs, a
// run's jobs and a repository's workflows, for both APIs. A page is read with a
// number of queries that doesn't grow with it, but for the pull requests its runs
// are for.

// WorkflowRunFilter is what a listing of workflow runs keeps. The zero value keeps
// every run of the repository.
type WorkflowRunFilter struct {
	// WorkflowID keeps the runs of one workflow, and SuiteID the run that is that
	// check suite. 0 keeps all.
	WorkflowID, SuiteID int64
	// Actor is the login of who triggered the first attempt, in any case, and Branch,
	// Event and HeadSHA are compared exactly. "" keeps all.
	Actor, Branch, Event, HeadSHA string
	// From and To keep the runs created in [From, To). A zero one is open.
	From, To time.Time
	// Status and Conclusion are the run's as read now, "" for any.
	Status     prdomain.CheckStatus
	Conclusion prdomain.CheckConclusion
}

// WorkflowRuns lists the workflow runs of a repository that f keeps, as the suites
// they are, in the order they were created, ties by ID, newest first unless oldest. It is
// ErrRunNotStarted where one is missing that the twin couldn't start.
func (r *Reader) WorkflowRuns(ctx context.Context, v Viewer, repoID int64, f WorkflowRunFilter, oldest bool, page statedb.PageArgs) (statedb.Paged[CheckSuite], error) {
	none := statedb.Paged[CheckSuite]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	if err := e.checkNoneMissing(ctx, repoID, f); err != nil {
		return none, err
	}
	conds, args := f.conds(repoID)
	rows, err := statedb.Paginate(ctx, e.db, statedb.Spec[checkSuiteRow]{
		Select: checkSuiteColumns, From: workflowRunsFrom, Where: conds, Args: args,
		Key: `s.created_at`, ID: `wr.run_id`, CheckKey: isTimestamp, Descending: !oldest, Page: page,
		Scan: scanSuiteRow,
	})
	if err != nil {
		return none, fmt.Errorf("list workflow runs: %w", err)
	}
	suites, err := e.suitesOf(ctx, rows.Items)
	return statedb.Paged[CheckSuite]{Items: suites, Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}, err
}

const workflowRunsFrom = `FROM workflow_runs wr JOIN check_suites s ON s.id = wr.suite_id JOIN workflow_attempts wa ON wa.suite_id = wr.suite_id AND wa.attempt = wr.run_attempt`

// conds are the conditions on workflowRunsFrom that f says.
func (f WorkflowRunFilter) conds(repoID int64) (conds []string, args []any) {
	conds, args = []string{`s.repo_id = ?`}, []any{repoID}
	keep := func(on bool, cond string, arg any) {
		if on {
			conds, args = append(conds, cond), append(args, arg)
		}
	}
	keep(f.WorkflowID != 0, `wr.workflow_id = ?`, f.WorkflowID)
	keep(f.SuiteID != 0, `s.id = ?`, f.SuiteID)
	keep(f.Actor != "", `s.trigger_actor_id IN (SELECT a.id FROM actors a WHERE a.login_key = ?)`, key(f.Actor))
	keep(f.Branch != "", `s.head_branch = ?`, f.Branch)
	keep(f.Event != "", `wr.event = ?`, f.Event)
	keep(f.HeadSHA != "", `s.head_sha = ?`, f.HeadSHA)
	keep(!f.From.IsZero(), `s.created_at >= ?`, statedb.FormatTime(f.From))
	keep(!f.To.IsZero(), `s.created_at < ?`, statedb.FormatTime(f.To))
	keep(f.Status != "", `wa.status = ?`, string(f.Status))
	keep(f.Conclusion != "", `wa.conclusion = ?`, string(f.Conclusion))
	return conds, args
}

// JobFilter is which jobs of a workflow run a list has: all of every attempt (All), those of
// one (Attempt), or neither for the latest's.
type JobFilter struct {
	All     bool
	Attempt int
}

// WorkflowRunJobs lists the jobs of the repository's workflow run with the database
// ID in the order GitHub made them (observed, docs/public-ci.md), or ErrNotFound for no
// such run or attempt.
func (r *Reader) WorkflowRunJobs(ctx context.Context, v Viewer, repoID, runID int64, f JobFilter, page statedb.PageArgs) (statedb.Paged[Job], error) {
	none := statedb.Paged[Job]{}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return none, err
	}
	suite, err := e.suiteOfRun(ctx, repoID, runID)
	if err != nil {
		return none, err
	}
	where, args := []string{`c.suite_id = ?`, `c.job IS NOT NULL`}, []any{suite}
	switch {
	case f.Attempt != latestAttempt:
		was, err := e.workflowRuns(ctx, []int64{suite}, f.Attempt)
		if err != nil {
			return none, err
		}
		if was[suite] == nil {
			return none, fmt.Errorf("%w: attempt %d of workflow run %d", ErrNotFound, f.Attempt, runID)
		}
		where, args = append(where, `c.attempt = ?`), append(args, f.Attempt)
	case !f.All:
		where = append(where, `c.superseded = 0`)
	}
	rows, err := statedb.Paginate(ctx, e.db, statedb.Spec[checkRunRow]{
		Select: checkRunColumns, From: `FROM check_runs c`, Where: where, Args: args,
		ID: `c.id`, Page: page, Scan: scanCheckRunRow,
	})
	if err != nil {
		return none, fmt.Errorf("list workflow jobs: %w", err)
	}
	checks := make([]CheckRun, len(rows.Items))
	for i, x := range rows.Items {
		if checks[i], err = x.finish(ctx, e); err != nil {
			return none, err
		}
	}
	jobs, err := e.workflowJobs(ctx, suite, checks)
	return statedb.Paged[Job]{Items: jobs, Cursors: rows.Cursors, Total: rows.Total, PageInfo: rows.PageInfo}, err
}

// Workflows are the repository's workflows, deleted ones too, oldest first (believed).
func (r *Reader) Workflows(ctx context.Context, v Viewer, repoID int64) ([]Workflow, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	if err := e.checkWorkflowKnown(ctx, repoID, ""); err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, scanWorkflow, `SELECT `+workflowColumns+` FROM workflows w`+workflowFileJoin+` WHERE w.repo_id = ? ORDER BY w.id`, repoID)
}

// PreloadCommits reads the head commits of a repository's suites at once, for Commit to find
// in ctx's Memo: whoever represents a page of them asks for each one's by itself.
func (r *Reader) PreloadCommits(ctx context.Context, v Viewer, repoID int64, suites []CheckSuite) error {
	if memoOf(ctx) == nil || len(suites) == 0 {
		return nil
	}
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return err
	}
	commits, err := e.commitsBySHA(ctx, repoID, suites)
	if err != nil {
		return err
	}
	for _, c := range commits {
		keep(&e.commits, commitKey{repoID, c.SHA}, c)
	}
	return nil
}

// commitsBySHA are the head commits of suites, as Commit reads each. One that is no
// commit of a branch, such as a test merge, is left for Commit to find.
func (e *env) commitsBySHA(ctx context.Context, repoID int64, suites []CheckSuite) ([]Commit, error) {
	shas := make([]string, 0, len(suites))
	for _, s := range suites {
		shas = append(shas, s.HeadSHA)
	}
	list, err := json.Marshal(slices.Compact(slices.Sorted(slices.Values(shas))))
	if err != nil {
		return nil, fmt.Errorf("%w: a list of commits: %w", ErrInconsistent, err)
	}
	rows, err := queryAll(ctx, e.db, func(rows *sql.Rows) (commitScan, error) { return scanCommit(rows.Scan) },
		`SELECT `+commitColumns+` `+commitFrom+` WHERE c.repo_id = ? AND c.sha IN `+inList+` ORDER BY c.sha`, repoID, string(list))
	if err != nil {
		return nil, err
	}
	parents := map[string][]string{}
	if _, err := queryAll(ctx, e.db, func(rows *sql.Rows) (struct{}, error) {
		var sha, parent string
		err := rows.Scan(&sha, &parent)
		parents[sha] = append(parents[sha], parent)
		return struct{}{}, err
	}, `SELECT sha, parent_sha FROM git_parents WHERE repo_id = ? AND sha IN `+inList+` ORDER BY sha, pos`, repoID, string(list)); err != nil {
		return nil, err
	}
	out := make([]Commit, len(rows))
	for i, x := range rows {
		out[i] = x.Commit
		out[i].ParentSHAs = parents[x.SHA]
		if err := e.mapIdentities(ctx, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// WorkflowRunsPulls are the pull_requests of each of a repository's runs, by suite: the
// open ones, in any repository the viewer can see, that come from the run's
// repository and whose head, as read now, is the run's branch or its commit. So a run
// of main has those that take main into a fork, and a run for a fork's pull request
// has none (both observed, docs/public-ci.md). In the order they were opened (twin).
func (r *Reader) WorkflowRunsPulls(ctx context.Context, v Viewer, repoID int64, suites []CheckSuite) (map[int64][]Pull, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	own := make([]CheckSuite, 0, len(suites))
	var branches, shas []string
	for _, s := range suites {
		if s.WorkflowRun != nil && s.WorkflowRun.headRepoID.Int64 == repoID && s.HeadBranch != nil { // Actions' always have one
			own, branches, shas = append(own, s), append(branches, *s.HeadBranch), append(shas, s.HeadSHA)
		}
	}
	out := make(map[int64][]Pull, len(suites))
	for _, s := range suites {
		out[s.ID] = []Pull{}
	}
	if len(own) == 0 {
		return out, nil
	}
	lists := [2]string{}
	for i, list := range [][]string{branches, shas} {
		text, err := json.Marshal(slices.Compact(slices.Sorted(slices.Values(list))))
		if err != nil {
			return nil, fmt.Errorf("%w: a list of heads: %w", ErrInconsistent, err)
		}
		lists[i] = string(text)
	}
	pulls, err := e.pullsWhere(ctx, `p.head_repo_id = ? AND i.state = 'open'
		AND (p.head_branch IN `+inList+` AND NOT p.head_deleted OR (`+shownHeadSHA+`) IN `+inList+`) ORDER BY p.id`, repoID, lists[0], lists[1])
	if err != nil {
		return nil, err
	}
	for _, s := range own {
		for _, p := range pulls {
			if p.HeadBranch == *s.HeadBranch && !p.HeadDeleted || p.HeadSHA == s.HeadSHA {
				out[s.ID] = append(out[s.ID], p)
			}
		}
	}
	return out, nil
}

// suiteOfRun is the check suite of the repository's workflow run with the database
// ID, or ErrNotFound.
func (e *env) suiteOfRun(ctx context.Context, repoID, runID int64) (int64, error) {
	suites, err := queryAll(ctx, e.db, statedb.Column[int64], `SELECT wr.suite_id FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id
		WHERE w.repo_id = ? AND wr.run_id = ?`, repoID, runID)
	if err != nil {
		return 0, err
	}
	if len(suites) == 0 {
		return 0, fmt.Errorf("%w: workflow run %d", ErrNotFound, runID)
	}
	return suites[0], nil
}
