package prdb

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What check runs are held to, an App's and the jobs of GitHub Actions' workflow runs, which
// their runners report on (docs/domain-checks.md, docs/actions.md#causes).

// checksAccess is who may write a check run (believed from the operations' descriptions): an
// App's bot, through an installation that gives it checks at write on the repository. A person
// is refused before anything else, so that the answer says nothing of the repository.
func checksAccess(db statedb.DB, w write.Write, repo string) (orgdb.RepoAccess, error) {
	if prdomain.ByActions(w) {
		return actionsAccess(db, w, repo)
	}
	by, err := orgdb.WriterOf(db, w)
	if err == nil && !by.Bot {
		err = fmt.Errorf("%w: %q is not an App", prdomain.ErrCheckNeedsApp, w.Actor)
	}
	if err != nil {
		return orgdb.RepoAccess{}, err
	}
	return checksWriter(db, w, repo)
}

// checksWriter is checksAccess for what a person with write may do too.
func checksWriter(db statedb.DB, w write.Write, repo string) (orgdb.RepoAccess, error) {
	if prdomain.ByActions(w) {
		return actionsAccess(db, w, repo)
	}
	return grantAccess(db, w, repo, "checks", fmt.Errorf("%w: %q on %s", prdomain.ErrCheckPermission, w.Actor, repo))
}

// hasCommit refuses a commit that the repository hasn't got. A pull request's test merge is one it
// has, as commitBySHA reads it: a CI system that builds refs/pull/N/merge reports on that (believed).
func hasCommit(db statedb.DB, a orgdb.RepoAccess, sha, named string) error {
	if !db.Has(`SELECT 1 FROM git_commits WHERE repo_id = ?1 AND sha = ?2 UNION ALL SELECT 1 FROM test_merges WHERE repo_id = ?1 AND sha = ?2`, a.ID, sha) {
		return fmt.Errorf("%w: commit %s in %s", write.ErrReference, sha, named)
	}
	return nil
}

// appSuite is an App's one suite for a commit, 0 for none.
func appSuite(db statedb.DB, repo, app int64, sha string) (id int64) {
	db.Get(`SELECT id FROM check_suites WHERE repo_id = ? AND head_sha = ? AND app_id = ? ORDER BY id DESC LIMIT 1`, []any{repo, sha, app}, &id)
	return id
}

func checkCheckRunCreated(db statedb.DB, w write.Write, p prdomain.CheckRunCreated) error {
	a, err := checksAccess(db, w, p.Repo)
	if err != nil {
		return err
	}
	if err := p.Valid(prdomain.ByActions(w)); err != nil {
		return err
	}
	if err := hasCommit(db, a, p.HeadSHA, p.Repo); err != nil {
		return err
	}
	if prdomain.ByActions(w) {
		return checkJobMade(db, w, a.FullName, p)
	}
	if p.CheckSuite != 0 || p.Job != 0 || p.CopyOf != 0 || p.Concurrency != "" {
		return fmt.Errorf("%w: only GitHub Actions names a check run's suite and job", write.ErrInvalid)
	}
	var suite int64
	if w.Job == 0 {
		suite = appSuite(db, a.ID, a.By.ID, p.HeadSHA)
	} else if !db.Get(`SELECT s.id FROM check_runs c JOIN check_suites s ON s.id = c.suite_id WHERE c.id = ? AND s.head_sha = ?`, []any{w.Job, p.HeadSHA}, &suite) {
		return prdomain.Unmodelled("a check run by a job's token on another commit than its run's, %s: which suite GitHub puts it in isn't known (A53)", p.HeadSHA)
	}
	return checkRunsNamed(db, suite, p.Name)
}

// checkRunsNamed refuses one more run of a name than a suite takes.
func checkRunsNamed(db statedb.DB, suite int64, name string) error {
	var n int
	if db.Get(`SELECT count(*) FROM check_runs WHERE suite_id = ? AND name = ?`, []any{suite, name}, &n); n >= prdomain.MaxRunsPerName {
		return prdomain.Unmodelled("the suite already has %d runs named %q", prdomain.MaxRunsPerName, name)
	}
	return nil
}

func checkCheckRunUpdated(db statedb.DB, w write.Write, p prdomain.CheckRunUpdated) error {
	return checkReport(db, w, p, nil)
}

// checkReport is checkCheckRunUpdated, with the job's run for who has read it, else nil.
func checkReport(db statedb.DB, w write.Write, p prdomain.CheckRunUpdated, run *prdomain.RunNow) error {
	a, err := checksAccess(db, w, p.Repo)
	if err != nil {
		return err
	}
	var app, suite int64
	var stale time.Time // when it goes stale, as an App's run does that isn't completed
	was := prdomain.ReportedRun{LoggedSteps: map[int]bool{}}
	if !db.Get(`SELECT app_id, suite_id, name, status, COALESCE(job, 0), COALESCE(attempt, 0), COALESCE(stale_at, '0001-01-01T00:00:00Z') FROM check_runs WHERE id = ? AND repo_id = ?`, []any{p.Run, a.ID},
		&app, &suite, &was.Name, &was.Status, &was.Job, &was.Attempt, statedb.ScanTime(&stale)) {
		return fmt.Errorf("%w: check run %d in %s", write.ErrReference, p.Run, p.Repo)
	}
	if app != a.By.ID {
		return fmt.Errorf("%w: run %d", prdomain.ErrCheckRunApp, p.Run)
	}
	if err := p.Valid(w.Actor, prdomain.ByActions(w)); err != nil {
		return err
	}
	switch isJob := was.Job != 0; {
	case !orgdomain.IsActions(w.Actor) || isJob == (w.Job == 0):
	case !isJob:
		return fmt.Errorf("%w: check run %d is no job, so no runner reports on it: the token that made it does", write.ErrInvalid, p.Run)
	default:
		return prdomain.Unmodelled("a job's token changing check run %d, which is a job's (A53)", p.Run)
	}
	if prdomain.ByActions(w) {
		if run == nil {
			now, _ := runNow(db, suite, w.At)
			run = &now
		}
		err = checkJobReport(db, w, p, *run, &was)
	} else if p.Runner != nil || p.Outputs != nil || len(p.Steps) > 0 || len(p.Artifacts) > 0 || p.Concurrency != "" {
		err = fmt.Errorf("%w: only GitHub Actions' jobs have a runner, outputs and artifacts", write.ErrInvalid)
	}
	if err != nil {
		return err
	}
	if err := p.Leaves(blob.In(db), w.Actor, was); err != nil {
		return err
	}
	if err := p.Follows(was.Status, stale, w.At); err != nil || p.Name == nil || *p.Name == was.Name {
		return err
	}
	return checkRunsNamed(db, suite, *p.Name)
}

// checkJobReport refuses what a job's runner can't say of it now, and reads what it said before.
func checkJobReport(db statedb.DB, w write.Write, p prdomain.CheckRunUpdated, run prdomain.RunNow, was *prdomain.ReportedRun) error {
	was.Twins = ownStep(run, w.At, p)
	if err := p.ReportsJob(*was, run); err != nil {
		return err
	}
	was.Steps = statedb.All(db, func(r *sql.Rows) (s prdomain.CheckStep, err error) {
		var conclusion sql.NullString
		err = r.Scan(&s.Number, &s.Name, &s.Status, &conclusion)
		s.Conclusion = prdomain.CheckConclusion(conclusion.String)
		return s, err
	}, `SELECT number, name, status, conclusion FROM check_steps WHERE run_id = ? ORDER BY number`, p.Run)
	for _, step := range statedb.All(db, statedb.Column[int], `SELECT step FROM job_logs WHERE run_id = ?`, p.Run) {
		if step == 0 {
			was.LoggedWhole = true
		} else {
			was.LoggedSteps[step] = true
		}
	}
	if len(p.Artifacts) > 0 {
		was.Artifacts = statedb.All(db, statedb.Column[string], `SELECT name FROM workflow_artifacts WHERE suite_id = ? AND attempt = ?`, run.Suite, was.Attempt)
	}
	return nil
}

// checkJobTokenIssued: GitHub Actions gives a running job its token, once.
func checkJobTokenIssued(db statedb.DB, w write.Write, p prdomain.JobTokenIssued) error {
	if !prdomain.ByActions(w) {
		return fmt.Errorf("%w: only %s gives a job its token", write.ErrNotAllowed, orgdomain.ActionsBot)
	}
	a, err := actionsAccess(db, w, p.Repo)
	if err != nil {
		return err
	}
	var status prdomain.CheckStatus
	var run prdomain.WorkflowRunRequested // as much as headsOfRun asks of it
	switch {
	case !db.Get(`SELECT c.status, wr.event, c.head_sha, COALESCE(s.head_branch, '') FROM check_runs c JOIN check_suites s ON s.id = c.suite_id JOIN workflow_runs wr ON wr.suite_id = s.id
		WHERE c.id = ? AND c.repo_id = ? AND c.job IS NOT NULL`, []any{p.Job, a.ID}, &status, &run.Event, &run.SHA, &run.Branch):
		return fmt.Errorf("%w: job %d in %s", write.ErrReference, p.Job, p.Repo)
	case status != prdomain.CheckInProgress:
		return fmt.Errorf("%w: %w: job %d is %s", write.ErrInvalid, prdomain.ErrJobNotRunning, p.Job, status)
	case db.Has(`SELECT 1 FROM installation_tokens WHERE job_id = ?`, p.Job):
		return fmt.Errorf("%w: job %d was given its token", write.ErrExists, p.Job)
	case prdomain.ForkReadOnly(run.Event) && len(headsOfRun(db, a.ID, run)) > 1:
		return prdomain.Unmodelled("the token of job %d, whose run is of a branch that pull requests of several repositories have: whether it is a fork's, and so read-only, can't be told", p.Job)
	}
	return orgdb.CheckTokenFree(db, p.Token)
}

// actionsWriter is who may change a repository's runs and workflows: who can write to
// it, and an App with actions at write (documented), and not where it is archived.
func actionsWriter(db statedb.DB, w write.Write, repo string) (orgdb.RepoAccess, error) {
	return grantAccess(db, w, repo, "actions", fmt.Errorf("%w: %q needs actions at write on %s", write.ErrNotAllowed, w.Actor, repo))
}

// workflowRun is a run of the repository as it is, by its ID, or a refusal.
func workflowRun(db statedb.DB, w write.Write, a orgdb.RepoAccess, id int64) (r prdomain.RunNow, err error) {
	var suite int64
	db.Get(`SELECT r.suite_id FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.run_id = ? AND w.repo_id = ?`, []any{id, a.ID}, &suite)
	r, ok := runNow(db, suite, w.At)
	if !ok {
		return r, fmt.Errorf("%w: workflow run %d in %s", write.ErrReference, id, a.FullName)
	}
	return r, nil
}

// writersRun is a run that somebody wants to change.
func writersRun(db statedb.DB, w write.Write, repo string, id int64) (r prdomain.RunNow, a orgdb.RepoAccess, err error) {
	if a, err = actionsWriter(db, w, repo); err == nil {
		r, err = workflowRun(db, w, a, id)
	}
	return r, a, err
}

// checkWorkflowRunCancelRequested: a run that isn't over is asked to stop, by GitHub Actions only
// when the twin does so itself.
func checkWorkflowRunCancelRequested(db statedb.DB, w write.Write, p prdomain.WorkflowRunCancelRequested) error {
	if prdomain.ByActions(w) {
		a, err := actionsAccess(db, w, p.Repo)
		if err != nil {
			return err
		}
		run, err := workflowRun(db, w, a, p.Run)
		if err == nil && !ownStep(run, w.At, p) {
			err = fmt.Errorf("%w: GitHub Actions cancels workflow run %d once it is out of time, and it isn't", write.ErrInvalid, p.Run)
		}
		return err
	}
	run, _, err := writersRun(db, w, p.Repo, p.Run)
	if err == nil && run.Over() {
		err = fmt.Errorf("%w: %w: %d", write.ErrInvalid, prdomain.ErrWorkflowRunOver, p.Run)
	}
	return err
}

// askedFirst is when a run was requested, whichever attempt it is in.
func askedFirst(db statedb.DB, r prdomain.RunNow) (at time.Time) {
	db.Get(`SELECT started_at FROM workflow_attempts WHERE suite_id = ? AND attempt = 1`, []any{r.Suite}, statedb.ScanTime(&at))
	return at
}

func checkWorkflowRunRerequested(db statedb.DB, w write.Write, p prdomain.WorkflowRunRerequested) error {
	run, a, err := writersRun(db, w, p.Repo, p.Run)
	if err != nil {
		return err
	}
	place := 0
	if p.Job != 0 {
		var latest bool
		switch there := db.Get(`SELECT job, NOT superseded FROM check_runs WHERE id = ? AND suite_id = ? AND job IS NOT NULL`, []any{p.Job, run.Suite}, &place, &latest); {
		case p.Failed:
			return fmt.Errorf("%w: re-running the failed jobs of a run, or job %d of it: say one", write.ErrInvalid, p.Job)
		case !there:
			return fmt.Errorf("%w: job %d of workflow run %d", write.ErrReference, p.Job, p.Run)
		case !latest:
			return prdomain.Unmodelled("re-running job %d, which is of an attempt of its run before the latest", p.Job)
		}
	}
	var path string
	db.Get(`SELECT w.path FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.suite_id = ?`, []any{run.Suite}, &path)
	if workflowOff(db, a.ID, path) {
		return fmt.Errorf("%w: %w: %s in %s", write.ErrNotAllowed, prdomain.ErrWorkflowDisabled, path, p.Repo)
	}
	return p.Refuses(run, askedFirst(db, run), place)
}

func checkWorkflowRunDeleted(db statedb.DB, w write.Write, p prdomain.WorkflowRunDeleted) error {
	run, _, err := writersRun(db, w, p.Repo, p.Run)
	if err == nil && !run.Over() && w.At.Sub(askedFirst(db, run)) <= prdomain.WorkflowRunDeletable {
		err = fmt.Errorf("%w: %w: %d", write.ErrInvalid, prdomain.ErrWorkflowRunYoung, p.Run)
	}
	return err
}

func checkWorkflowRunLogsDeleted(db statedb.DB, w write.Write, p prdomain.WorkflowRunLogsDeleted) error {
	run, _, err := writersRun(db, w, p.Repo, p.Run)
	switch {
	case err != nil:
		return err
	case !run.Over():
		return fmt.Errorf("%w: %w: %d", write.ErrInvalid, prdomain.ErrWorkflowRunLogsLater, p.Run)
	case !db.Has(`SELECT 1 FROM check_runs c WHERE c.suite_id = ? AND c.job IS NOT NULL AND NOT EXISTS (SELECT 1 FROM job_logs_deleted d WHERE d.run_id = c.id)`, run.Suite):
		return fmt.Errorf("%w: %w: %d", write.ErrInvalid, prdomain.ErrWorkflowRunLogsGone, p.Run)
	}
	return nil
}

func checkWorkflowArtifactDeleted(db statedb.DB, w write.Write, p prdomain.WorkflowArtifactDeleted) error {
	a, err := actionsWriter(db, w, p.Repo)
	if err == nil && !db.Has(`SELECT 1 FROM workflow_artifacts WHERE id = ? AND repo_id = ?`, p.Artifact, a.ID) {
		err = fmt.Errorf("%w: artifact %d in %s", write.ErrReference, p.Artifact, p.Repo)
	}
	return err
}

// checkWorkflowSwitch checks turning a workflow off or on.
func checkWorkflowSwitch(db statedb.DB, w write.Write, repo, path string, off bool) error {
	a, err := actionsWriter(db, w, repo)
	if err != nil {
		return err
	}
	// Known is one that a run named, or that was switched: of a file that is only there nobody has
	// said anything yet.
	known := db.Has(`SELECT 1 FROM workflows WHERE repo_id = ? AND path = ? AND (last_run_number > 0 OR switched_at IS NOT NULL)`, a.ID, path)
	switch {
	case !known && !hasWorkflowFile(db, a, path):
		return fmt.Errorf("%w: workflow %q in %s, whose default branch hasn't the file, and which no run has named", write.ErrReference, path, repo)
	case !known && a.Fork:
		return nil // what state it was in isn't known (A33), and what it is in then is
	case off == workflowOff(db, a.ID, path):
		return fmt.Errorf("%w: %w: %s in %s", write.ErrInvalid, prdomain.ErrWorkflowAsIs, path, repo)
	}
	return nil
}

func checkWorkflowDisabled(db statedb.DB, w write.Write, p prdomain.WorkflowDisabled) error {
	return checkWorkflowSwitch(db, w, p.Repo, p.Path, true)
}

func checkWorkflowEnabled(db statedb.DB, w write.Write, p prdomain.WorkflowEnabled) error {
	return checkWorkflowSwitch(db, w, p.Repo, p.Path, false)
}
