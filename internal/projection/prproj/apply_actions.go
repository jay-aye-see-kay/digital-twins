package prproj

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// GitHub Actions (cards 146, 296, 308, 309 and 313). A workflow run is a check suite of
// the built-in App with a workflow_runs row, its plan's jobs and a workflow_attempts row for
// each attempt; a job that exists is a check run in it, of one attempt, with check_steps and
// the runner it was given. Which job
// comes next is the domain's to say (prdomain.Plan), and comes as an event; the
// run's state is read with the same functions (read_actions.go).

// actionsFeature is the workflow runs, and what a job has that no other App's run
// does.
func actionsFeature() feature {
	return feature{
		Name:   "Actions",
		Tables: slices.Concat(actionsTables(), actionsJobTables(), concurrencyTables()),
		Writes: map[eventlog.Type]projection.Write{
			prdomain.TypeWorkflowRunRequested:       projection.Checked(checkWorkflowRunRequested, applyWorkflowRunRequested),
			prdomain.TypeWorkflowRunCancelRequested: projection.Checked(checkWorkflowRunCancelRequested, applyWorkflowRunCancelRequested),
			prdomain.TypeWorkflowRunRerequested:     projection.Checked(checkWorkflowRunRerequested, applyWorkflowRunRerequested),
			prdomain.TypeWorkflowRunDeleted:         projection.Checked(checkWorkflowRunDeleted, applyWorkflowRunDeleted),
			prdomain.TypeJobTokenIssued:             projection.Checked(checkJobTokenIssued, applyJobTokenIssued),
			// The runs that these start are the run_starts system's.
			prdomain.TypeWorkflowDispatched:       projection.Checked(checkWorkflowDispatched, func(context.Context, projection.Tx, eventlog.Event, prdomain.WorkflowDispatched) error { return nil }),
			prdomain.TypeRepositoryDispatched:     projection.Checked(checkRepositoryDispatched, func(context.Context, projection.Tx, eventlog.Event, prdomain.RepositoryDispatched) error { return nil }),
			prdomain.TypeWorkflowRunsDue:          projection.Checked(checkWorkflowRunsDue, func(context.Context, projection.Tx, eventlog.Event, prdomain.WorkflowRunsDue) error { return nil }),
			prdomain.TypeWorkflowScheduleDue:      projection.Checked(checkWorkflowScheduleDue, applyWorkflowScheduleDue),
			prdomain.TypeWorkflowSchedulesLeftOut: projection.Checked(checkWorkflowSchedulesLeftOut, applyWorkflowSchedulesLeftOut),
			prdomain.TypeWorkflowRunsDismissed:    projection.Checked(checkWorkflowRunsDismissed, applyWorkflowRunsDismissed),
			prdomain.TypeWorkflowDisabled: projection.Checked(checkWorkflowDisabled, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowDisabled) error {
				return switchWorkflow(ctx, tx, ev, p.Repo, p.Path, prdomain.WorkflowDisabledManually)
			}),
			prdomain.TypeWorkflowEnabled: projection.Checked(checkWorkflowEnabled, func(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowEnabled) error {
				return switchWorkflow(ctx, tx, ev, p.Repo, p.Path, prdomain.WorkflowActive)
			}),
		},
		Bumps: map[eventlog.Type]rule{
			prdomain.TypeWorkflowRunRequested:       none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowRunCancelRequested: none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowRunRerequested:     none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowRunDeleted:         none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeJobTokenIssued:             none(projection.Believed, "a credential, not something GitHub shows"),
			prdomain.TypeWorkflowDispatched:         none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeRepositoryDispatched:       none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowScheduleDue:        none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowSchedulesLeftOut:   none(projection.Believed, "the twin's own, which changes nothing that GitHub shows"),
			prdomain.TypeWorkflowRunsDismissed:      none(projection.Believed, "the harness's word, not GitHub's"),
			prdomain.TypeWorkflowRunsDue:            none(projection.Believed, "domain-checks.md updatedAt: a workflow run's suite is the commit's (C9)"),
			prdomain.TypeWorkflowDisabled:           none(projection.Believed, "a workflow has an updated_at of its own, and is no issue's"),
			prdomain.TypeWorkflowEnabled:            none(projection.Believed, "a workflow has an updated_at of its own, and is no issue's"),
		},
	}
}

func actionsTables() []string { //nolint:funlen // tables
	return []string{
		// A repository's workflows, by path: those whose file the default branch has
		// or had (workflow_files), and those a run named. id is of the first event that
		// brought the path: ids.Child(sequence, 3) of a run, and (sequence, i) of the
		// i'th file it put on the default branch (addWorkflow). name is what the
		// latest run called it, the path if it has none.
		`CREATE TABLE workflows (
		id INTEGER PRIMARY KEY,
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		name TEXT NOT NULL,
		state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active', 'disabled_manually')),
		last_run_number INTEGER NOT NULL DEFAULT 0, -- of a run deleted since, too
		created_at TEXT NOT NULL,
		switched_at TEXT, -- when it was last turned off or on, whatever its file
		UNIQUE (repo_id, path)
	) STRICT`,
		// The workflow run each Actions suite is, in all its attempts: run_id is
		// ids.Child(sequence, 2), and run_attempt the latest's number.
		`CREATE TABLE workflow_runs (
		suite_id INTEGER PRIMARY KEY REFERENCES check_suites (id) ON DELETE CASCADE,
		run_id INTEGER NOT NULL UNIQUE,
		workflow_id INTEGER NOT NULL REFERENCES workflows (id) ON DELETE CASCADE,
		run_number INTEGER NOT NULL,
		run_attempt INTEGER NOT NULL DEFAULT 1,
		-- what the workflow was called then
		workflow_name TEXT NOT NULL,
		event TEXT NOT NULL,
		display_title TEXT NOT NULL,
		-- the repository its branch is in, its own or a pull request's fork
		-- (headsOfRun): NULL if that isn't known, or the fork is deleted
		head_repo_id INTEGER REFERENCES repos (id) ON DELETE SET NULL,
		concurrency TEXT, -- its group (prdomain.Concurrency), a JSON object, or NULL
		chained INTEGER NOT NULL, -- how many runs before it each started the next by its workflow_run
		hand TEXT -- what the twin knew of it as it started it (prdomain.RunHand), a JSON object, or NULL for one that somebody told
	) STRICT`,
		// The attempts of a run, from 1. A job's is its check run's (check_runs.attempt).
		`CREATE TABLE workflow_attempts (
		suite_id INTEGER NOT NULL REFERENCES workflow_runs (suite_id) ON DELETE CASCADE,
		attempt INTEGER NOT NULL,
		actor_id INTEGER NOT NULL REFERENCES actors (id) ON DELETE NO ACTION, -- who asked for it
		-- whether it was asked to stop (prdomain.Stop), '' for not
		stop TEXT NOT NULL DEFAULT '' CHECK (stop IN ('', 'cancel', 'force')),
		-- whether its concurrency group is taken, or was when it was asked to stop
		waits INTEGER NOT NULL DEFAULT 0 CHECK (waits IN (0, 1)),
		-- whether what came into the group is to end it
		evicted INTEGER NOT NULL DEFAULT 0 CHECK (evicted IN (0, 1)),
		started_at TEXT NOT NULL,
		-- the run's updated_at as the next was asked for, NULL for the latest: its suite's
		last_updated_at TEXT,
		PRIMARY KEY (suite_id, attempt)
	) STRICT, WITHOUT ROWID`,
		// The jobs a run plans (prdomain.PlannedJob), in the file's order from 1, the
		// same in each attempt. labels and needs are JSON arrays.
		`CREATE TABLE workflow_plan_jobs (
		suite_id INTEGER NOT NULL REFERENCES workflow_runs (suite_id) ON DELETE CASCADE,
		pos INTEGER NOT NULL,
		job_key TEXT NOT NULL,
		name TEXT NOT NULL,
		matrix_name TEXT NOT NULL,
		matrix_labels TEXT NOT NULL, -- a JSON list, or null
		labels TEXT NOT NULL,
		needs TEXT NOT NULL,
		runs_when TEXT NOT NULL, -- one of the two, or neither for success
		runs_if TEXT NOT NULL,
		continue_on_error INTEGER NOT NULL CHECK (continue_on_error IN (0, 1)),
		fail_fast INTEGER CHECK (fail_fast IN (0, 1)), -- NULL where the plan doesn't say
		timeout_minutes INTEGER NOT NULL,
		permissions TEXT, -- of its token, a JSON object: NULL for the repository's defaults
		max_parallel INTEGER NOT NULL,
		concurrency TEXT, -- its group (prdomain.Concurrency), a JSON object, or NULL
		environment TEXT NOT NULL, -- the name of the environment it deploys to, or ''
		environment_says TEXT, -- all that the plan says of that (prdomain.JobEnvironment), a JSON object, or NULL
		matrix TEXT NOT NULL, -- the values of its matrix that are its own, a JSON object, or null
		PRIMARY KEY (suite_id, pos),
		UNIQUE (suite_id, name)
	) STRICT, WITHOUT ROWID`,
	}
}

// actionsJobTables are what a job has that no other App's check run does.
func actionsJobTables() []string {
	return []string{
		// The runner an Actions job was given as it started: no row before that.
		`CREATE TABLE job_runners (
		run_id INTEGER PRIMARY KEY REFERENCES check_runs (id) ON DELETE CASCADE,
		id INTEGER NOT NULL,
		name TEXT NOT NULL,
		group_id INTEGER NOT NULL,
		group_name TEXT NOT NULL
	) STRICT`,
		// An Actions job's steps, as its latest report gave them.
		`CREATE TABLE check_steps (
		run_id INTEGER NOT NULL REFERENCES check_runs (id) ON DELETE CASCADE,
		number INTEGER NOT NULL,
		name TEXT NOT NULL,
		status TEXT NOT NULL CHECK (status IN ('queued', 'in_progress', 'completed')),
		conclusion TEXT CHECK (conclusion IN ('action_required', 'cancelled', 'failure', 'neutral', 'success', 'skipped', 'timed_out')),
		started_at TEXT,
		completed_at TEXT,
		external_id TEXT,
		PRIMARY KEY (run_id, number),
		CHECK ((status = 'completed') = (conclusion IS NOT NULL))
	) STRICT, WITHOUT ROWID`,
	}
}

// applyWorkflowRunRequested records a workflow run: its suite, the workflow on
// first sight, and its plan. The jobs come as events of their own.
func applyWorkflowRunRequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowRunRequested) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	hand, err := noteRun(tx, ev, repo, p)
	if err != nil {
		return err
	}
	chained := 0
	if p.Event == eventWorkflowRun {
		tx.Get(`SELECT chained FROM workflow_runs WHERE run_id = ?`, []any{p.ByRun}, &chained)
		chained++
	}
	suite := ids.Child(ev.Seq, 1)
	if err := insertSuite(ctx, tx, ev, newSuite{id: suite, repo: repo, app: orgdomain.ActionsAppID, sha: p.SHA, branch: p.Branch}); err != nil {
		return err
	}
	if err := addWorkflow(ctx, tx, repo, p.Path, p.Name, ids.Child(ev.Seq, 3), ts(ev)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE workflows SET name = ? WHERE repo_id = ? AND path = ?`, p.Name, repo, p.Path); err != nil {
		return err
	}
	workflow, err := one[int64](ctx, tx, `SELECT id FROM workflows WHERE repo_id = ? AND path = ?`, repo, p.Path)
	if err != nil {
		return err
	}
	var headRepo sql.NullInt64
	if heads := headsOfRun(tx.DB, repo, p); len(heads) == 1 {
		headRepo = heads[0]
	}
	// A run number is one more than the workflow's last, or the greater one told.
	if err := execOne(ctx, tx, `UPDATE workflows SET last_run_number = max(?, last_run_number + 1) WHERE id = ?`, p.RunNumber, workflow); err != nil {
		return err
	}
	group, err := concurrencyColumn(p.Concurrency)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `INSERT INTO workflow_runs (suite_id, run_id, workflow_id, run_number, workflow_name, event, display_title, head_repo_id, concurrency, chained, hand)
		SELECT ?, ?, id, last_run_number, ?, ?, ?, ?, ?, ?, ? FROM workflows WHERE id = ?`,
		suite, ids.Child(ev.Seq, 2), p.Name, p.Event, p.Title, headRepo, group, chained, hand, workflow); err != nil {
		return err
	}
	if err := addAttempt(ctx, tx, ev, suite); err != nil {
		return err
	}
	for i, j := range p.Jobs {
		if err := planJob(ctx, tx, suite, i+1, j); err != nil {
			return err
		}
	}
	if p.Concurrency == nil {
		return nil
	}
	return comeInto(ctx, tx, ev, prdomain.GroupMember{Suite: suite}, *p.Concurrency)
}

// planJob records a job that a workflow run plans, at its place.
func planJob(ctx context.Context, tx projection.Tx, suite int64, pos int, j prdomain.PlannedJob) error {
	labels, err := json.Marshal(slices.Concat([]string{}, j.Labels))
	if err != nil {
		return fmt.Errorf("%w: job %q's labels: %w", projection.ErrFault, j.Name, err)
	}
	raw, err := json.Marshal(j.MatrixLabels)
	if err != nil {
		return fmt.Errorf("%w: job %q's labels: %w", projection.ErrFault, j.Name, err)
	}
	needs, err := json.Marshal(slices.Concat([]string{}, j.Needs))
	if err != nil {
		return fmt.Errorf("%w: job %q's needs: %w", projection.ErrFault, j.Name, err)
	}
	var permissions *string
	if j.Permissions != nil {
		data, err := json.Marshal(j.Permissions)
		if err != nil {
			return fmt.Errorf("%w: job %q's permissions: %w", projection.ErrFault, j.Name, err)
		}
		permissions = new(string(data))
	}
	group, err := concurrencyColumn(j.Concurrency)
	if err != nil {
		return err
	}
	matrix, err := json.Marshal(j.Matrix)
	if err != nil {
		return fmt.Errorf("%w: job %q's matrix: %w", projection.ErrFault, j.Name, err)
	}
	environment, says := "", any(nil)
	if j.Environment != nil {
		all, err := json.Marshal(j.Environment)
		if err != nil {
			return fmt.Errorf("%w: job %q's environment: %w", projection.ErrFault, j.Name, err)
		}
		environment, says = j.Environment.Name, string(all)
	}
	return exec(ctx, tx, `INSERT INTO workflow_plan_jobs (suite_id, pos, job_key, name, matrix_name, matrix_labels, labels, needs, runs_when, runs_if, continue_on_error, fail_fast, timeout_minutes, permissions, max_parallel, concurrency, environment, environment_says, matrix)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, suite, pos, j.Key, j.Name, j.MatrixName, string(raw), string(labels), string(needs), string(j.When), j.If, b2i(j.ContinueOnError),
		j.FailFast, j.TimeoutMinutes, permissions, j.MaxParallel, group, environment, says, string(matrix))
}

// applyWorkflowRunCancelRequested marks a run as asked to stop. Its jobs end by events of
// their own, but asking is a change of the run already (believed). Asking again doesn't
// undo a forced stop.
func applyWorkflowRunCancelRequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowRunCancelRequested) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	stop := prdomain.StopAsked
	if p.Force {
		stop = prdomain.StopForced
	}
	suite, err := suiteOfRunIn(ctx, tx, repo, p.Run)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE workflow_attempts SET stop = CASE stop WHEN ?1 THEN stop ELSE ?2 END
		WHERE suite_id = ?3 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?3)`, string(prdomain.StopForced), string(stop), suite); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE check_suites SET updated_at = ? WHERE id = ?`, ts(ev), suite)
}

func suiteOfRunIn(ctx context.Context, tx projection.Tx, repo, run int64) (int64, error) {
	return one[int64](ctx, tx, `SELECT wr.suite_id FROM workflow_runs wr JOIN workflows w ON w.id = wr.workflow_id WHERE wr.run_id = ? AND w.repo_id = ?`, run, repo)
}

// addAttempt adds the attempt that the run's row has as its latest.
func addAttempt(ctx context.Context, tx projection.Tx, ev eventlog.Event, suite int64) error {
	actor, err := actorIDOf(ctx, tx, ev.Actor)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `INSERT INTO workflow_attempts (suite_id, attempt, actor_id, started_at)
		SELECT suite_id, run_attempt, ?, ? FROM workflow_runs WHERE suite_id = ?`, actor, ts(ev), suite)
}

// applyWorkflowRunRerequested starts another attempt of a run. The last keeps its jobs, its
// times and whether it was asked to stop. Those of its jobs that are run again are of the past
// at once; the others are when they are copied (copyJob).
func applyWorkflowRunRerequested(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowRunRerequested) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	suite, err := suiteOfRunIn(ctx, tx, repo, p.Run)
	if err != nil {
		return err
	}
	plan, err := workflowPlan(ctx, tx, suite)
	if err != nil {
		return err
	}
	jobs, places := prdomain.RunJobs{}, map[int64]int{}
	if _, err := queryAll(ctx, tx, func(rows *sql.Rows) (struct{}, error) {
		var id int64
		var place int
		var run prdomain.SuiteRun
		var conclusion sql.NullString
		err := scanErr(rows.Scan(&id, &place, &run.Status, &conclusion, &run.Unexpanded))
		run.Conclusion = prdomain.CheckConclusion(conclusion.String)
		jobs[place], places[id] = run, place
		return struct{}{}, err
	}, `SELECT id, job, status, conclusion, unexpanded FROM check_runs WHERE suite_id = ? AND superseded = 0 AND job IS NOT NULL ORDER BY id`, suite); err != nil {
		return err
	}
	again, err := json.Marshal(plan.Rerun(jobs, p.Failed, places[p.Job]))
	if err != nil {
		return fmt.Errorf("%w: the jobs to run again: %w", projection.ErrFault, err)
	}
	if err := exec(ctx, tx, `UPDATE check_runs SET superseded = 1 WHERE suite_id = ? AND superseded = 0 AND job IN `+inList, suite, string(again)); err != nil {
		return err
	}
	if err := exec(ctx, tx, `UPDATE check_runs SET replaced = 1 WHERE suite_id = ? AND maker IN `+inList, suite, string(again)); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE workflow_attempts SET last_updated_at = (SELECT s.updated_at FROM check_suites s WHERE s.id = ?1)
		WHERE suite_id = ?1 AND attempt = (SELECT run_attempt FROM workflow_runs WHERE suite_id = ?1)`, suite); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE workflow_runs SET run_attempt = run_attempt + 1 WHERE suite_id = ?`, suite); err != nil {
		return err
	}
	if err := addAttempt(ctx, tx, ev, suite); err != nil {
		return err
	}
	if err := execOne(ctx, tx, `UPDATE check_suites SET updated_at = ? WHERE id = ?`, ts(ev), suite); err != nil {
		return err
	}
	column, err := one[sql.NullString](ctx, tx, `SELECT concurrency FROM workflow_runs WHERE suite_id = ?`, suite)
	if err != nil {
		return err
	}
	group, err := scanConcurrency(column)
	if err != nil || group == nil {
		return err
	}
	return comeInto(ctx, tx, ev, prdomain.GroupMember{Suite: suite}, *group)
}

// standsForMatrix says that the job made at a place, over at once, stands for its matrix, as
// none of the others is there (prdomain.Plan.Unexpanded).
func standsForMatrix(ctx context.Context, tx projection.Tx, suite int64, place int) (bool, error) {
	return one[bool](ctx, tx, `SELECT NOT EXISTS (SELECT 1 FROM check_runs c JOIN workflow_plan_jobs o ON o.suite_id = c.suite_id AND o.pos = c.job
		WHERE c.suite_id = ?1 AND c.superseded = 0 AND c.job != ?2 AND o.job_key = (SELECT job_key FROM workflow_plan_jobs WHERE suite_id = ?1 AND pos = ?2))`, suite, place)
}

// copyJob makes the check run that a job not run again has in a new attempt: that of the
// last with another ID, made now (observed, docs/public-ci.md). One no runner took has no
// start of its own: it starts, as any such job, as it is made, and keeps its end.
func copyJob(ctx context.Context, tx projection.Tx, ev eventlog.Event, of int64) error {
	if err := execOne(ctx, tx, `INSERT INTO check_runs (id, repo_id, suite_id, app_id, head_sha, name, job, attempt, copy_of, unexpanded, outputs, no_outputs, ended_seq, status, conclusion,
			started_at, completed_at, details_url, external_id, output_title, output_summary, output_text, annotations_count, created_at, stale_at)
		SELECT ?1, c.repo_id, c.suite_id, c.app_id, c.head_sha, c.name, c.job, wr.run_attempt, c.id, c.unexpanded, c.outputs, c.no_outputs, c.ended_seq, c.status, c.conclusion,
			IIF(EXISTS (SELECT 1 FROM job_runners r WHERE r.run_id = c.id), c.started_at, ?2), c.completed_at,
			c.details_url, c.external_id, c.output_title, c.output_summary, c.output_text, c.annotations_count, ?2, c.stale_at
		FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id WHERE c.id = ?3`, ev.Seq, ts(ev), of); err != nil {
		return err
	}
	for _, copied := range []string{
		`INSERT INTO job_runners (run_id, id, name, group_id, group_name) SELECT ?1, id, name, group_id, group_name FROM job_runners WHERE run_id = ?2`,
		`INSERT INTO check_steps (run_id, number, name, status, conclusion, started_at, completed_at, external_id)
			SELECT ?1, number, name, status, conclusion, started_at, completed_at, external_id FROM check_steps WHERE run_id = ?2`,
		`INSERT INTO job_logs (run_id, step, digest, size) SELECT ?1, step, digest, size FROM job_logs WHERE run_id = ?2`,
		`INSERT INTO job_logs_deleted (run_id) SELECT ?1 FROM job_logs_deleted WHERE run_id = ?2`,
	} {
		if err := exec(ctx, tx, copied, ev.Seq, of); err != nil {
			return err
		}
	}
	if err := exec(ctx, tx, `INSERT INTO check_annotations (id, run_id, pos, path, start_line, end_line, start_column, end_column, level, message, title, raw_details)
		SELECT max(?3, (SELECT COALESCE(max(id), 0) FROM check_annotations)) + pos, ?1, pos, path, start_line, end_line, start_column, end_column, level, message, title, raw_details FROM check_annotations WHERE run_id = ?2`,
		ev.Seq, of, ids.Child(ev.Seq, 0)); err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE check_runs SET superseded = 1 WHERE id = ?`, of)
}

// applyWorkflowRunDeleted deletes the suite the run is, and with it the run, its plan and
// its jobs with all they have.
func applyWorkflowRunDeleted(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowRunDeleted) error {
	repo, err := repoIDOf(ctx, tx, p.Repo)
	if err != nil {
		return err
	}
	if err := execOne(ctx, tx, `DELETE FROM check_suites WHERE repo_id = ? AND id = (SELECT suite_id FROM workflow_runs WHERE run_id = ?)`, repo, p.Run); err != nil {
		return err
	}
	return takeTurns(ctx, tx, ev, repo)
}

// switchWorkflow turns a workflow off or on, which updates it (believed).
func switchWorkflow(ctx context.Context, tx projection.Tx, ev eventlog.Event, name, path string, to prdomain.WorkflowState) error {
	repo, err := repoIDOf(ctx, tx, name)
	if err != nil {
		return err
	}
	return execOne(ctx, tx, `UPDATE workflows SET state = ?, switched_at = ? WHERE repo_id = ? AND path = ?`, string(to), ts(ev), repo, path)
}

// headsOfRun are the repositories that a run's branch may be in: its own, or for a pull
// request's run the one the pull request comes from, which is the fork (observed,
// docs/public-ci.md). The write names only the branch, so the pull request is the
// one whose head is that branch at the run's commit, or, once it moved on, the one
// from that branch, and there may be several. NULL is one that is gone.
func headsOfRun(db projection.DB, repo int64, p prdomain.WorkflowRunRequested) []sql.NullInt64 {
	own := []sql.NullInt64{{Int64: repo, Valid: true}}
	if !strings.HasPrefix(p.Event, "pull_request") && db.Has(`SELECT 1 FROM git_branches WHERE repo_id = ?1 AND name = ?2 UNION ALL SELECT 1 FROM git_refs WHERE repo_id = ?1 AND name = ?3`,
		repo, p.Branch, gitmodel.TagsPrefix+p.Branch) {
		return own
	}
	const from = `SELECT DISTINCT head_repo_id FROM pulls WHERE repo_id = ? AND head_branch = ?`
	heads := projection.All(db, scanOne[sql.NullInt64], from+` AND head_sha = ?`, repo, p.Branch, p.SHA)
	if len(heads) == 0 {
		heads = projection.All(db, scanOne[sql.NullInt64], from, repo, p.Branch)
	}
	if len(heads) == 0 {
		return own
	}
	return heads
}

// reportJob records what a report on an Actions job has that no other App's run
// does: its steps, its log, its artifacts, and the runner it was given, when it also started
// unless the report says when.
func reportJob(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.CheckRunUpdated) error {
	r := p.Runner
	if p.Conclusion != "" {
		if err := orgproj.EndJobToken(ctx, tx, ev, p.Run); err != nil {
			return fmt.Errorf("end the job's token: %w", err)
		}
	}
	if err := errors.Join(setSteps(ctx, tx, p.Run, p.Steps), reportLogs(ctx, tx, p), reportArtifacts(ctx, tx, ev, p)); err != nil {
		return err
	}
	if p.Conclusion == prdomain.ConclusionCancelled && len(p.Steps) == 0 {
		if err := cancelSteps(ctx, tx, p.Run, ts(ev)); err != nil {
			return err
		}
	}
	if r == nil {
		return nil
	}
	if err := execOne(ctx, tx, `INSERT INTO job_runners (run_id, id, name, group_id, group_name) VALUES (?, ?, ?, ?, ?)`,
		p.Run, r.ID, r.Name, r.GroupID, r.GroupName); err != nil {
		return err
	}
	if p.StartedAt != nil {
		return nil
	}
	return execOne(ctx, tx, `UPDATE check_runs SET started_at = ? WHERE id = ?`, ts(ev), p.Run)
}

// cancelSteps ends the steps of a job that was cancelled with no more said of them, as
// the clock does: the one that was running is cancelled and those after it skipped then
// (observed of jobs whose runner ended them, docs/public-ci.md).
func cancelSteps(ctx context.Context, tx projection.Tx, run int64, at string) error {
	return exec(ctx, tx, `UPDATE check_steps SET conclusion = CASE status WHEN 'in_progress' THEN 'cancelled' ELSE 'skipped' END,
		status = 'completed', started_at = COALESCE(started_at, ?2), completed_at = ?2 WHERE run_id = ?1 AND status != 'completed'`, run, at)
}

// setSteps replaces a job's steps with those given, if any.
func setSteps(ctx context.Context, tx projection.Tx, run int64, steps []prdomain.CheckStep) error {
	if len(steps) == 0 {
		return nil
	}
	if err := exec(ctx, tx, `DELETE FROM check_steps WHERE run_id = ?`, run); err != nil {
		return err
	}
	for _, s := range steps {
		var started, completed any
		if s.StartedAt != nil {
			started = projection.FormatTime(*s.StartedAt)
		}
		if s.CompletedAt != nil {
			completed = projection.FormatTime(*s.CompletedAt)
		}
		if err := exec(ctx, tx, `INSERT INTO check_steps (run_id, number, name, status, conclusion, started_at, completed_at, external_id)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, run, s.Number, s.Name, string(s.Status), null(string(s.Conclusion)),
			started, completed, s.ExternalID); err != nil {
			return err
		}
	}
	return nil
}

// applyJobTokenIssued gives a job its token, which may do what the job's plan, the
// repository's settings and where the run is from come to now (prdomain.JobTokenPermissions).
func applyJobTokenIssued(ctx context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.JobTokenIssued) error {
	var suite, repo int64
	var place int
	var event string
	var fork bool
	// A pull request's fork that was deleted since is no repository (NULL): a fork still.
	if err := tx.QueryRowContext(ctx, `SELECT c.suite_id, c.repo_id, c.job, wr.event, wr.head_repo_id IS NOT c.repo_id
		FROM check_runs c JOIN workflow_runs wr ON wr.suite_id = c.suite_id WHERE c.id = ?`, p.Job).Scan(&suite, &repo, &place, &event, &fork); err != nil {
		return fmt.Errorf("%w: job %d: %w", projection.ErrFault, p.Job, err)
	}
	plan, err := workflowPlan(ctx, tx, suite)
	if err != nil {
		return err
	}
	settings, err := orgproj.WorkflowPermissionsOf(ctx, tx, repo)
	if err != nil {
		return fmt.Errorf("the repository's workflow permissions: %w", err)
	}
	perms := prdomain.JobTokenPermissions(plan[place-1], settings, fork && prdomain.ForkReadOnly(event))
	if err := orgproj.AddJobToken(ctx, tx, ev, p.Token, p.Job, repo, perms); err != nil {
		return fmt.Errorf("add the job's token: %w", err)
	}
	return nil
}
