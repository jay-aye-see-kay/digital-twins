package prproj

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What check runs are held to, an App's and the jobs of GitHub Actions' workflow runs, which
// their runners report on (docs/domain-checks.md, docs/actions.md#what-a-runner-reports).

// checksAccess is who may write a check run (believed from the operations' descriptions): an
// App's bot, through an installation that gives it checks at write on the repository. A person
// is refused before anything else, so that the answer says nothing of the repository.
func checksAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	if prdomain.ByActions(ev) {
		return actionsAccess(db, ev, repo)
	}
	by, err := orgproj.WriterOf(db, ev)
	if err != nil {
		return orgproj.RepoAccess{}, err //nolint:wrapcheck // the refusal
	}
	if !by.Bot {
		return orgproj.RepoAccess{}, fmt.Errorf("%w: %q is not an App", prdomain.ErrCheckNeedsApp, ev.Actor)
	}
	a, err := repoAccess(db, ev, repo, orgdomain.Read)
	if err == nil && orgdomain.LevelRank(a.Grant(db, "checks")) < orgdomain.LevelRank("write") {
		err = fmt.Errorf("%w: %q on %s", prdomain.ErrCheckPermission, ev.Actor, repo)
	}
	return a, err
}

func checkCheckRunCreated(db projection.DB, ev eventlog.Event, p prdomain.CheckRunCreated) error {
	a, err := checksAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := p.Valid(prdomain.ByActions(ev)); err != nil {
		return err //nolint:wrapcheck // the refusal
	}
	if !db.Has(`SELECT 1 FROM git_commits WHERE repo_id = ? AND sha = ?`, a.ID, p.HeadSHA) {
		return fmt.Errorf("%w: commit %s in %s", eventlog.ErrReference, p.HeadSHA, p.Repo)
	}
	if prdomain.ByActions(ev) {
		return checkJobMade(db, a.FullName, p)
	}
	if p.CheckSuite != 0 || p.Job != 0 || p.CopyOf != 0 || p.Concurrency != "" {
		return fmt.Errorf("%w: only GitHub Actions names a check run's suite and job", eventlog.ErrInvalid)
	}
	var suite int64
	if ev.Job == 0 {
		db.Get(`SELECT id FROM check_suites WHERE repo_id = ? AND head_sha = ? AND app_id = ? ORDER BY id DESC LIMIT 1`, []any{a.ID, p.HeadSHA, a.By.ID}, &suite)
	} else if !db.Get(`SELECT s.id FROM check_runs c JOIN check_suites s ON s.id = c.suite_id WHERE c.id = ? AND s.head_sha = ?`, []any{ev.Job, p.HeadSHA}, &suite) {
		return prdomain.Unmodelled("a check run by a job's token on another commit than its run's, %s: which suite GitHub puts it in isn't known (A53)", p.HeadSHA) //nolint:wrapcheck // the refusal
	}
	return checkRunsNamed(db, suite, p.Name)
}

// checkRunsNamed refuses one more run of a name than a suite takes.
func checkRunsNamed(db projection.DB, suite int64, name string) error {
	var n int
	if db.Get(`SELECT count(*) FROM check_runs WHERE suite_id = ? AND name = ?`, []any{suite, name}, &n); n >= prdomain.MaxRunsPerName {
		return prdomain.Unmodelled("the suite already has %d runs named %q", prdomain.MaxRunsPerName, name) //nolint:wrapcheck // the refusal
	}
	return nil
}

func checkCheckRunUpdated(blobs blob.Source) func(projection.DB, eventlog.Event, prdomain.CheckRunUpdated) error {
	return func(db projection.DB, ev eventlog.Event, p prdomain.CheckRunUpdated) error {
		a, err := checksAccess(db, ev, p.Repo)
		if err != nil {
			return err
		}
		var app, suite int64
		var stale time.Time // when it goes stale, as an App's run does that isn't completed
		was := prdomain.ReportedRun{LoggedSteps: map[int]bool{}}
		if !db.Get(`SELECT app_id, suite_id, name, status, COALESCE(job, 0), COALESCE(attempt, 0), COALESCE(stale_at, '0001-01-01T00:00:00Z') FROM check_runs WHERE id = ? AND repo_id = ?`, []any{p.Run, a.ID},
			&app, &suite, &was.Name, &was.Status, &was.Job, &was.Attempt, projection.ScanTime(&stale)) {
			return fmt.Errorf("%w: check run %d in %s", eventlog.ErrReference, p.Run, p.Repo)
		}
		if app != a.By.ID {
			return fmt.Errorf("%w: run %d", prdomain.ErrCheckRunApp, p.Run)
		}
		if err := p.Valid(ev.Actor, prdomain.ByActions(ev)); err != nil {
			return err //nolint:wrapcheck // the refusal
		}
		switch isJob := was.Job != 0; {
		case !orgdomain.IsActions(ev.Actor) || isJob == (ev.Job == 0):
		case !isJob:
			return fmt.Errorf("%w: check run %d is no job, so no runner reports on it: the token that made it does", eventlog.ErrInvalid, p.Run)
		default:
			return prdomain.Unmodelled("a job's token changing check run %d, which is a job's (A53)", p.Run)
		}
		if prdomain.ByActions(ev) {
			err = checkJobReport(db, ev, p, suite, &was)
		} else if p.Runner != nil || p.Outputs != nil || len(p.Steps) > 0 || len(p.Artifacts) > 0 || p.Concurrency != "" {
			err = fmt.Errorf("%w: only GitHub Actions' jobs have a runner, outputs and artifacts", eventlog.ErrInvalid)
		}
		if err != nil {
			return err
		}
		if err := p.Leaves(blobs, ev.Actor, was); err != nil {
			return err //nolint:wrapcheck // the refusal
		}
		if err := p.Follows(was.Status, stale, ev.At); err != nil || p.Name == nil || *p.Name == was.Name {
			return err //nolint:wrapcheck // as above
		}
		return checkRunsNamed(db, suite, *p.Name)
	}
}

// checkJobReport refuses what a job's runner can't say of it now, and reads what it said before.
func checkJobReport(db projection.DB, ev eventlog.Event, p prdomain.CheckRunUpdated, suite int64, was *prdomain.ReportedRun) error {
	run, _ := runNow(db, suite)
	was.Twins = ownStep(run, ev.At, p)
	if err := p.ReportsJob(*was, run); err != nil {
		return err //nolint:wrapcheck // the refusal
	}
	was.Steps = projection.All(db, func(r *sql.Rows) (s prdomain.CheckStep, err error) {
		var conclusion sql.NullString
		err = r.Scan(&s.Number, &s.Name, &s.Status, &conclusion)
		s.Conclusion = prdomain.CheckConclusion(conclusion.String)
		return s, err //nolint:wrapcheck // All says what it is of
	}, `SELECT number, name, status, conclusion FROM check_steps WHERE run_id = ? ORDER BY number`, p.Run)
	for _, step := range projection.All(db, scanOne[int], `SELECT step FROM job_logs WHERE run_id = ?`, p.Run) {
		if step == 0 {
			was.LoggedWhole = true
		} else {
			was.LoggedSteps[step] = true
		}
	}
	if len(p.Artifacts) > 0 {
		was.Artifacts = projection.All(db, scanOne[string], `SELECT name FROM workflow_artifacts WHERE suite_id = ? AND attempt = ?`, suite, was.Attempt)
	}
	return nil
}

// checkJobTokenIssued: GitHub Actions gives a running job its token, once.
func checkJobTokenIssued(db projection.DB, ev eventlog.Event, p prdomain.JobTokenIssued) error {
	if !prdomain.ByActions(ev) {
		return fmt.Errorf("%w: only %s gives a job its token", eventlog.ErrNotAllowed, orgdomain.ActionsBot)
	}
	a, err := actionsAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var status prdomain.CheckStatus
	var run prdomain.WorkflowRunRequested // as much as headsOfRun asks of it
	switch {
	case !db.Get(`SELECT c.status, wr.event, c.head_sha, COALESCE(s.head_branch, '') FROM check_runs c JOIN check_suites s ON s.id = c.suite_id JOIN workflow_runs wr ON wr.suite_id = s.id
		WHERE c.id = ? AND c.repo_id = ? AND c.job IS NOT NULL`, []any{p.Job, a.ID}, &status, &run.Event, &run.SHA, &run.Branch):
		return fmt.Errorf("%w: job %d in %s", eventlog.ErrReference, p.Job, p.Repo)
	case status != prdomain.CheckInProgress:
		return fmt.Errorf("%w: %w: job %d is %s", eventlog.ErrInvalid, prdomain.ErrJobNotRunning, p.Job, status)
	case db.Has(`SELECT 1 FROM installation_tokens WHERE job_id = ?`, p.Job):
		return fmt.Errorf("%w: job %d was given its token", eventlog.ErrExists, p.Job)
	case prdomain.ForkReadOnly(run.Event) && len(headsOfRun(db, a.ID, run)) > 1:
		return prdomain.Unmodelled("the token of job %d, whose run is of a branch that pull requests of several repositories have: whether it is a fork's, and so read-only, can't be told", p.Job) //nolint:wrapcheck // the refusal
	}
	return orgproj.CheckTokenFree(db, p.Token) //nolint:wrapcheck // the refusal
}

// actionsWriter is who may change a repository's runs and workflows: who can write to
// it, and an App with actions at write (documented), and not where it is archived.
func actionsWriter(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	by, err := orgproj.WriterOf(db, ev)
	if err != nil {
		return orgproj.RepoAccess{}, err //nolint:wrapcheck // the refusal
	}
	if !by.Bot {
		return repoAccess(db, ev, repo, orgdomain.Write)
	}
	a, err := repoAccess(db, ev, repo, orgdomain.Read)
	if err == nil && orgdomain.LevelRank(a.Grant(db, "actions")) < orgdomain.LevelRank("write") {
		err = fmt.Errorf("%w: %q needs actions at write on %s", eventlog.ErrNotAllowed, ev.Actor, repo)
	}
	return a, err
}

// checkWorkflowRunCancelRequested: a run that isn't over is asked to stop, by GitHub Actions only
// when the twin does so itself.
func checkWorkflowRunCancelRequested(db projection.DB, ev eventlog.Event, p prdomain.WorkflowRunCancelRequested) error {
	access := actionsWriter
	if prdomain.ByActions(ev) {
		access = actionsAccess
	}
	a, err := access(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var suite int64
	db.Get(`SELECT r.suite_id FROM workflow_runs r JOIN workflows w ON w.id = r.workflow_id WHERE r.run_id = ? AND w.repo_id = ?`, []any{p.Run, a.ID}, &suite)
	run, ok := runNow(db, suite)
	switch {
	case !ok:
		return fmt.Errorf("%w: workflow run %d in %s", eventlog.ErrReference, p.Run, a.FullName)
	case prdomain.ByActions(ev) && !ownStep(run, ev.At, p):
		return fmt.Errorf("%w: GitHub Actions cancels workflow run %d once it is out of time, and it isn't", eventlog.ErrInvalid, p.Run)
	case !prdomain.ByActions(ev) && run.Over():
		return fmt.Errorf("%w: %w: %d", eventlog.ErrInvalid, prdomain.ErrWorkflowRunOver, p.Run)
	}
	return nil
}
