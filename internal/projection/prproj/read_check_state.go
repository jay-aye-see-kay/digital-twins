package prproj

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// What the webhook rules read of check runs and suites (internal/webhook,
// docs/webhooks.md): as the projection has them now, for no viewer, as
// PullStates.

// CheckRunState is a check run: whose it is, and its status as read now.
type CheckRunState struct {
	ID, RepoID, SuiteID, AppID int64
	HeadSHA                    string
	Status                     prdomain.CheckStatus
	// Job says it is a GitHub Actions job, and not one a job made with its token.
	Job bool
}

// CheckRunState is the check run with the ID, or ErrNotFound.
func (r *Reader) CheckRunState(ctx context.Context, id int64) (CheckRunState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return CheckRunState{}, fmt.Errorf("read check run state: %w", err)
	}
	runs, err := queryAll(ctx, db, func(rows *sql.Rows) (CheckRunState, error) {
		var s CheckRunState
		return s, scanErr(rows.Scan(&s.ID, &s.RepoID, &s.SuiteID, &s.AppID, &s.HeadSHA, &s.Status, &s.Job))
	}, `SELECT c.id, c.repo_id, c.suite_id, c.app_id, c.head_sha, CASE WHEN `+staleNow+` THEN 'completed' ELSE c.status END, c.job IS NOT NULL
		FROM check_runs c WHERE c.id = ?`, id)
	if err != nil {
		return CheckRunState{}, err
	}
	if len(runs) == 0 {
		return CheckRunState{}, fmt.Errorf("%w: check run %d", ErrNotFound, id)
	}
	return runs[0], nil
}

// CheckSuiteState is a check suite: whose it is, and its status as read now.
type CheckSuiteState struct {
	ID, RepoID, AppID int64
	Status            prdomain.CheckStatus
}

// CheckSuiteState is the check suite with the ID, or ErrNotFound.
func (r *Reader) CheckSuiteState(ctx context.Context, id int64) (CheckSuiteState, error) {
	return r.oneSuite(ctx, fmt.Sprintf("check suite %d", id), `s.id = ?`, id)
}

// CheckSuiteStateFor is an App's suite for a commit of a repository, or
// ErrNotFound: the one its next run there joins.
func (r *Reader) CheckSuiteStateFor(ctx context.Context, repoID int64, slug, sha string) (CheckSuiteState, error) {
	return r.oneSuite(ctx, slug+"'s check suite for "+sha,
		`s.repo_id = ? AND s.head_sha = ? AND s.app_id = (SELECT a.id FROM apps a WHERE a.slug_key = ?)`, repoID, sha, key(slug))
}

// CheckSuitesMadeBy are the suites the event with the sequence made, by ID.
func (r *Reader) CheckSuitesMadeBy(ctx context.Context, seq int64) ([]CheckSuiteState, error) {
	return r.suiteStates(ctx, `s.id > ? AND s.id < ?`, ids.Child(seq, 0), ids.Child(seq+1, 0))
}

func (r *Reader) oneSuite(ctx context.Context, what, cond string, args ...any) (CheckSuiteState, error) {
	suites, err := r.suiteStates(ctx, cond, args...)
	if err != nil {
		return CheckSuiteState{}, err
	}
	if len(suites) != 1 {
		return CheckSuiteState{}, fmt.Errorf("%w: %s", ErrNotFound, what)
	}
	return suites[0], nil
}

func (r *Reader) suiteStates(ctx context.Context, cond string, args ...any) ([]CheckSuiteState, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read check suite states: %w", err)
	}
	type row struct {
		CheckSuiteState
		rerequested bool
	}
	rows, err := queryAll(ctx, db, func(rows *sql.Rows) (row, error) {
		var x row
		return x, scanErr(rows.Scan(&x.ID, &x.RepoID, &x.AppID, &x.rerequested))
	}, `SELECT s.id, s.repo_id, s.app_id, s.rerequested FROM check_suites s WHERE `+cond+` ORDER BY s.id`, args...)
	if err != nil {
		return nil, err
	}
	out := make([]CheckSuiteState, 0, len(rows))
	for _, x := range rows {
		plan, err := workflowPlan(ctx, db, x.ID)
		if err != nil {
			return nil, err
		}
		if plan != nil {
			if x.Status, err = planStateNow(ctx, db, x.ID, plan); err != nil {
				return nil, err
			}
			out = append(out, x.CheckSuiteState)
			continue
		}
		latest, err := queryAll(ctx, db, func(rows *sql.Rows) (prdomain.SuiteRun, error) {
			var run prdomain.SuiteRun
			return run, scanErr(rows.Scan(&run.Status))
		}, `SELECT CASE WHEN `+staleNow+` THEN 'completed' ELSE c.status END FROM check_runs c
			WHERE c.suite_id = ? AND NOT EXISTS (SELECT 1 FROM check_runs l WHERE l.suite_id = c.suite_id AND l.name = c.name AND l.id > c.id)
			ORDER BY c.id`, x.ID)
		if err != nil {
			return nil, err
		}
		x.Status, _ = prdomain.SuiteState(latest, x.rerequested)
		out = append(out, x.CheckSuiteState)
	}
	return out, nil
}

// runStateNow is the status of the workflow run a suite is.
func runStateNow(ctx context.Context, q projection.Querier, suite int64) (prdomain.CheckStatus, error) {
	plan, err := workflowPlan(ctx, q, suite)
	if err != nil {
		return "", err
	}
	return planStateNow(ctx, q, suite, plan)
}

func planStateNow(ctx context.Context, q projection.Querier, suite int64, plan prdomain.Plan) (prdomain.CheckStatus, error) {
	jobs, err := runJobs(ctx, q, suite)
	if err != nil {
		return "", err
	}
	var stop prdomain.Stop
	var waits bool
	if _, err := queryAll(ctx, q, func(rows *sql.Rows) (struct{}, error) { return struct{}{}, scanErr(rows.Scan(&stop, &waits)) },
		`SELECT wa.stop, wa.waits FROM workflow_runs wr JOIN workflow_attempts wa ON wa.suite_id = wr.suite_id AND wa.attempt = wr.run_attempt WHERE wr.suite_id = ?`, suite); err != nil {
		return "", err
	}
	status, _ := plan.State(jobs, stop, waits)
	return status, nil
}

// WorkflowRunState is a workflow run in its latest attempt: whose it is, its status as
// read now, and what its webhooks' rules ask beside.
type WorkflowRunState struct {
	ID, RepoID, SuiteID int64
	Status              prdomain.CheckStatus
	// Started is whether a runner has taken any of the attempt's own jobs: one not run
	// again is a copy that keeps its runner.
	Started bool
	// TriggeredBy is the login of who triggered the attempt.
	TriggeredBy string
}

// WorkflowRunState is the workflow run a check suite is, or ErrNotFound.
func (r *Reader) WorkflowRunState(ctx context.Context, suite int64) (WorkflowRunState, error) {
	state, err := r.CheckSuiteState(ctx, suite)
	if err != nil {
		return WorkflowRunState{}, err
	}
	db, err := r.p.Read(ctx)
	if err != nil {
		return WorkflowRunState{}, fmt.Errorf("read workflow run state: %w", err)
	}
	runs, err := queryAll(ctx, db, func(rows *sql.Rows) (WorkflowRunState, error) {
		s := WorkflowRunState{RepoID: state.RepoID, SuiteID: suite, Status: state.Status}
		return s, scanErr(rows.Scan(&s.ID, &s.TriggeredBy, &s.Started))
	}, `SELECT wr.run_id, a.login, EXISTS (SELECT 1 FROM check_runs c JOIN job_runners j ON j.run_id = c.id WHERE c.suite_id = wr.suite_id AND c.attempt = wr.run_attempt AND c.copy_of IS NULL)
		FROM workflow_runs wr JOIN workflow_attempts wa ON wa.suite_id = wr.suite_id AND wa.attempt = wr.run_attempt JOIN actors a ON a.id = wa.actor_id WHERE wr.suite_id = ?`, suite)
	if err != nil {
		return WorkflowRunState{}, err
	}
	if len(runs) == 0 {
		return WorkflowRunState{}, fmt.Errorf("%w: the workflow run of check suite %d", ErrNotFound, suite)
	}
	return runs[0], nil
}

// AppsWithoutSuite are the Apps that a push to the branch would have made a
// suite for, and that have none for its tip, by ID.
func (r *Reader) AppsWithoutSuite(ctx context.Context, repoID int64, branch string) ([]int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read Apps without a check suite: %w", err)
	}
	tips, err := queryAll(ctx, db, func(rows *sql.Rows) (string, error) {
		var sha string
		return sha, scanErr(rows.Scan(&sha))
	}, `SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, repoID, branch)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, sha := range tips {
		writers, err := checkWriters(ctx, db, repoID, sha)
		if err != nil {
			return nil, err
		}
		for _, w := range writers {
			if !w.off && !w.has {
				out = append(out, w.app)
			}
		}
	}
	return out, nil
}
