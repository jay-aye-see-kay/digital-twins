package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
	// WorkflowRun is the workflow run a GitHub Actions suite is, in its latest
	// attempt (but in WorkflowRunAttempt's), nil for another App's suite.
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

func scanCheckSuite(rows *sql.Rows) (checkSuiteRow, error) { return scanSuiteRow(rows.Scan) }

func scanSuiteRow(scan func(dest ...any) error) (checkSuiteRow, error) {
	var x checkSuiteRow
	s := &x.suite
	err := scan(&s.ID, &s.RepoID, &x.appID, &s.TriggerActorID, &s.HeadSHA, &x.branch, &x.before, &x.aftr, &x.rerequested, &x.created, &x.updated)
	return x, scanErr(err)
}

// checkSuites reads the suites a condition on s keeps, newest first (by ID,
// believed: docs/domain-checks.md C10), each with its state from its runs.
func (e *env) checkSuites(ctx context.Context, cond string, args ...any) ([]CheckSuite, error) {
	rows, err := queryAll(ctx, e.db, scanCheckSuite, `SELECT `+checkSuiteColumns+` FROM check_suites s WHERE `+cond+` ORDER BY s.id DESC`, args...)
	if err != nil {
		return nil, err
	}
	return e.suitesOf(ctx, rows)
}

// suitesOf finishes suites, with what each needs of other tables read once for them
// all: a page of a hundred takes as many queries as one suite.
func (e *env) suitesOf(ctx context.Context, rows []checkSuiteRow) ([]CheckSuite, error) {
	out := make([]CheckSuite, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	suites := make([]int64, len(rows))
	for i, x := range rows {
		suites[i] = x.suite.ID
	}
	runs, err := suiteRuns(ctx, e.db, suites, latestAttempt)
	if err != nil {
		return nil, err
	}
	workflowRuns, err := e.workflowRuns(ctx, suites, latestAttempt)
	if err != nil {
		return nil, err
	}
	apps := map[int64]orgproj.App{}
	for _, x := range rows {
		s, err := x.finish(ctx, e, apps, runs[x.suite.ID], workflowRuns[x.suite.ID])
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// suiteRunsNow are a suite's check runs as read now: the latest of each name, and
// for GitHub Actions' its jobs by their place in the plan.
type suiteRunsNow struct {
	latest []prdomain.SuiteRun
	jobs   prdomain.RunJobs
	names  map[string]bool
}

// latestAttempt asks for the latest attempt of each workflow run, whatever its number.
const latestAttempt = 0

// suiteRuns are the check runs of each of the suites, of a workflow run those of one
// attempt.
func suiteRuns(ctx context.Context, q projection.Querier, suites []int64, attempt int) (map[int64]*suiteRunsNow, error) {
	of := `c.superseded = 0 AND ?1 = 0`
	if attempt != latestAttempt {
		of = `c.attempt = ?1`
	}
	out := make(map[int64]*suiteRunsNow, len(suites))
	for _, id := range suites {
		out[id] = &suiteRunsNow{jobs: prdomain.RunJobs{}, names: map[string]bool{}}
	}
	_, err := queryAll(ctx, q, func(rows *sql.Rows) (struct{}, error) {
		var (
			suite      int64
			name       string
			place      sql.NullInt64
			run        prdomain.SuiteRun
			conclusion sql.NullString
		)
		if err := rows.Scan(&suite, &name, &place, &run.Status, &conclusion, &run.Copied, &run.Unexpanded); err != nil {
			return struct{}{}, scanErr(err)
		}
		run.Conclusion = prdomain.CheckConclusion(conclusion.String)
		s := out[suite]
		if !s.names[name] {
			s.names[name] = true
			s.latest = append(s.latest, run)
		}
		if at := int(place.Int64); place.Valid {
			if _, later := s.jobs[at]; !later {
				s.jobs[at] = run
			}
		}
		return struct{}{}, nil
	}, `SELECT c.suite_id, c.name, c.job, CASE WHEN `+staleNow+` THEN 'completed' ELSE c.status END, CASE WHEN `+staleNow+` THEN 'stale' ELSE c.conclusion END,
			c.copy_of IS NOT NULL OR COALESCE(c.attempt < (SELECT wr.run_attempt FROM workflow_runs wr WHERE wr.suite_id = c.suite_id), 0) AND ?1 = 0, c.unexpanded
		FROM check_runs c WHERE `+of+` AND c.suite_id IN (SELECT value FROM json_each(?2)) ORDER BY c.id DESC`, attempt, idList(suites))
	return out, err
}

// inList is an IN list of a bound JSON array, so that the statement's text is the
// same whatever its length (projection's statement cache).
const inList = `(SELECT value FROM json_each(?))`

// idList is a list of IDs as inList takes it.
func idList(ids []int64) string {
	out := []byte{'['}
	for i, id := range ids {
		if i > 0 {
			out = append(out, ',')
		}
		out = strconv.AppendInt(out, id, 10)
	}
	return string(append(out, ']'))
}

func (x checkSuiteRow) finish(ctx context.Context, e *env, apps map[int64]orgproj.App, runs *suiteRunsNow, run *WorkflowRun) (CheckSuite, error) {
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
	s.LatestRunsCount, s.WorkflowRun = len(runs.latest), run
	if run != nil {
		s.Status, s.Conclusion = run.Plan.State(runs.jobs, run.Stop, run.Waits)
		return s, nil
	}
	s.Status, s.Conclusion = prdomain.SuiteState(runs.latest, x.rerequested)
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
	r.NoteMissing(ctx, e.repos[repoID].FullName(), suites[0].HeadSHA)
	return suites[0], nil
}

// CheckSuitesForRef lists the check suites on a commit of the repository,
// newest first (believed, C10), keeping what f says.
func (r *Reader) CheckSuitesForRef(ctx context.Context, v Viewer, repoID int64, sha string, f CheckSuiteFilter) ([]CheckSuite, error) {
	e, err := r.checkEnv(ctx, v, repoID)
	if err != nil {
		return nil, err
	}
	r.NoteMissing(ctx, e.repos[repoID].FullName(), sha)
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
