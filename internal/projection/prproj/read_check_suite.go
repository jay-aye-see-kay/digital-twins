package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Reads of check suites (cards 140 and 141), for both APIs: a suite with its
// push and its status and conclusion derived from its runs as read now, the
// suites for a commit, and a repository's auto-trigger preferences. Each
// needs only read on the repository, as the runs' reads.

// CheckSuite is a check suite as a viewer reads it now.
type CheckSuite struct {
	ID, RepoID int64
	RepoName   string // current owner/name
	App        orgproj.App
	HeadSHA    string
	// TriggerActorID identifies the actor of the event that created the suite.
	// It need not be a User or the bot of the App that owns the suite.
	TriggerActorID int64
	// HeadBranch, Before and After are the push the suite is of: the push
	// that made it, else the latest push in the repository before it that
	// moved a branch to its commit (believed: "The Checks API only looks
	// for pushes in the repository where the check suite or check run were
	// created"). All nil when there is none (a fork's push, or a commit no
	// push left at a branch's tip); Before is nil also when that push made
	// the branch (what GitHub shows then isn't known).
	HeadBranch, Before, After *string
	// Status and Conclusion are prdomain.SuiteState of the latest run of
	// each name in it, as read now (a stale run counts as completed and
	// stale); a rerequested suite reads queued, and no conclusion, until a
	// run in it is created or updated. A GitHub Actions suite has its workflow
	// run's (prdomain.Plan.State). Conclusion is "" (null) unless completed.
	Status     prdomain.CheckStatus
	Conclusion prdomain.CheckConclusion
	// LatestRunsCount counts the latest run of each name in the suite.
	LatestRunsCount int
	// UpdatedAt moves with its runs and rerequests (believed).
	CreatedAt, UpdatedAt time.Time
	// WorkflowRun is the workflow run attempt a GitHub Actions suite is
	// (card 146), nil for another App's suite.
	WorkflowRun *WorkflowRun
}

// CheckSuiteFilter is what a listing of a commit's check suites keeps
// (REST's query parameters).
type CheckSuiteFilter struct {
	// AppID keeps the suites of that App (app_id); 0 keeps all.
	AppID int64
	// CheckName keeps the suites with a run of that name, any run of the
	// suite, compared exactly (check_name, believed); "" keeps all.
	CheckName string
}

// AutoTrigger is an App's auto-trigger preference in a repository.
type AutoTrigger struct {
	AppID   int64
	Setting bool
}

const checkSuiteColumns = `s.id, s.repo_id, s.app_id, s.trigger_actor_id, s.head_sha, s.head_branch, s.before_sha, s.after_sha, s.rerequested, s.created_at, s.updated_at`

type checkSuiteRow struct {
	suite                CheckSuite
	appID                int64
	branch, before, aftr sql.NullString
	rerequested          bool
	created, updated     string
}

func scanCheckSuite(rows *sql.Rows) (checkSuiteRow, error) {
	var x checkSuiteRow
	s := &x.suite
	err := rows.Scan(&s.ID, &s.RepoID, &x.appID, &s.TriggerActorID, &s.HeadSHA, &x.branch, &x.before, &x.aftr, &x.rerequested, &x.created, &x.updated)
	return x, scanErr(err)
}

// checkSuites reads the suites a condition on s keeps, newest first (by ID,
// believed: docs/domain-checks.md C10), each with its state from its runs.
func (e *env) checkSuites(ctx context.Context, cond string, args ...any) ([]CheckSuite, error) {
	rows, err := queryAll(ctx, e.db, scanCheckSuite, `SELECT `+checkSuiteColumns+` FROM check_suites s WHERE `+cond+` ORDER BY s.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	apps := map[int64]orgproj.App{}
	out := make([]CheckSuite, 0, len(rows))
	for _, x := range rows {
		s, err := x.finish(ctx, e, apps)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

func (x checkSuiteRow) finish(ctx context.Context, e *env, apps map[int64]orgproj.App) (CheckSuite, error) {
	s := x.suite
	repo, err := e.repo(ctx, s.RepoID) // already read by checkEnv
	if err != nil {
		return CheckSuite{}, err
	}
	s.RepoName = repo.FullName()
	if s.App, err = e.app(ctx, x.appID, apps); err != nil {
		return CheckSuite{}, err
	}
	s.HeadBranch, s.Before, s.After = optional(x.branch), optional(x.before), optional(x.aftr)
	if s.CreatedAt, err = parseTime(x.created, "check suite created_at", s.ID); err != nil {
		return CheckSuite{}, err
	}
	if s.UpdatedAt, err = parseTime(x.updated, "check suite updated_at", s.ID); err != nil {
		return CheckSuite{}, err
	}
	latest, err := e.checkRuns(ctx, CheckRunFilter{}, `c.suite_id = ?`, s.ID)
	if err != nil {
		return CheckSuite{}, err
	}
	runs := make([]prdomain.SuiteRun, len(latest))
	for i, r := range latest {
		runs[i] = prdomain.SuiteRun{Status: r.Status, Conclusion: r.Conclusion}
	}
	s.LatestRunsCount = len(latest)
	if s.WorkflowRun, err = e.workflowRun(ctx, s.ID); err != nil {
		return CheckSuite{}, err
	}
	if s.WorkflowRun != nil {
		jobs, err := runJobs(ctx, e.db, s.ID)
		if err != nil {
			return CheckSuite{}, err
		}
		s.Status, s.Conclusion = s.WorkflowRun.Plan.State(jobs)
		return s, nil
	}
	s.Status, s.Conclusion = prdomain.SuiteState(runs, x.rerequested)
	return s, nil
}

// CheckSuite is the repository's check suite with the ID, or ErrNotFound
// (also for another repository's suite).
func (r *Reader) CheckSuite(ctx context.Context, v Viewer, repoID, id int64) (CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return CheckSuite{}, err
	}
	suites, err := e.checkSuites(ctx, `s.repo_id = ? AND s.id = ?`, repoID, id)
	if err != nil {
		return CheckSuite{}, err
	}
	if len(suites) == 0 {
		return CheckSuite{}, fmt.Errorf("%w: check suite %d", ErrNotFound, id)
	}
	return suites[0], nil
}

// CheckSuitesForRef lists the check suites on a commit of the repository,
// newest first (believed, C10), keeping what f says.
func (r *Reader) CheckSuitesForRef(ctx context.Context, v Viewer, repoID int64, sha string, f CheckSuiteFilter) ([]CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	cond, args := `s.repo_id = ? AND s.head_sha = ?`, []any{repoID, sha}
	if f.AppID != 0 {
		cond, args = cond+` AND s.app_id = ?`, append(args, f.AppID)
	}
	if f.CheckName != "" {
		cond, args = cond+` AND EXISTS (SELECT 1 FROM check_runs c WHERE c.suite_id = s.id AND c.name = ?)`, append(args, f.CheckName)
	}
	return e.checkSuites(ctx, cond, args...)
}

// CheckSuiteFor is an App's suite for a commit of the repository (one per
// App per commit), or ErrNotFound: what creating a suite that exists
// answers with (prdomain.ErrCheckSuiteExists).
func (r *Reader) CheckSuiteFor(ctx context.Context, v Viewer, repoID, appID int64, sha string) (CheckSuite, error) {
	suites, err := r.CheckSuitesForRef(ctx, v, repoID, sha, CheckSuiteFilter{AppID: appID})
	if err != nil {
		return CheckSuite{}, err
	}
	if len(suites) == 0 {
		return CheckSuite{}, fmt.Errorf("%w: App %d's check suite for %s", ErrNotFound, appID, sha)
	}
	return suites[0], nil
}

// CheckSuitePulls are a suite's pull_requests: as CheckRunPulls, the open
// pull requests of its repository, not from a fork, whose head as read now
// is its commit, by number (believed).
func (r *Reader) CheckSuitePulls(ctx context.Context, v Viewer, s CheckSuite) ([]Pull, error) {
	return r.pullsAtHead(ctx, v, s.RepoID, s.HeadSHA)
}

// CheckSuitePreferences are the auto-trigger preferences of the repository's
// Apps that were ever set, as last set, by App ID (believed: the order isn't
// documented). An App not listed is on.
func (r *Reader) CheckSuitePreferences(ctx context.Context, v Viewer, repoID int64) ([]AutoTrigger, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	return queryAll(ctx, e.db, func(rows *sql.Rows) (AutoTrigger, error) {
		var t AutoTrigger
		return t, scanErr(rows.Scan(&t.AppID, &t.Setting))
	}, `SELECT app_id, setting FROM check_suite_preferences WHERE repo_id = ? ORDER BY app_id`, repoID)
}
