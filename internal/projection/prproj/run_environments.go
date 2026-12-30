package prproj

import (
	"database/sql"
	"fmt"
	"reflect"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The environments that the jobs of workflow runs deploy to
// (docs/domain-deployments.md#a-jobs-environment): what of them a run goes by, who lets a job that
// waits for one go, and the deployments that the twin makes of a job.

// environmentsOf are those that a plan's jobs name and the repository has, by their folded names, as
// a run of a ref finds them.
func environmentsOf(db projection.DB, repo int64, ref string, plan prdomain.Plan) map[string]prdomain.EnvironmentNow {
	var out map[string]prdomain.EnvironmentNow
	for _, j := range plan {
		if j.Environment == nil {
			continue
		}
		name := key(j.Environment.Name)
		if _, read := out[name]; read {
			continue
		}
		var (
			env    prdomain.EnvironmentNow
			id     int64
			policy prdomain.BranchPolicy
		)
		if !db.Get(`SELECT e.id, e.wait_timer, e.policy, EXISTS (SELECT 1 FROM environment_reviewers r WHERE r.environment_id = e.id) FROM environments e WHERE e.repo_id = ? AND e.name_key = ?`,
			[]any{repo, name}, &id, &env.WaitTimer, &policy, &env.Reviewed) {
			continue
		}
		branch := db.Has(`SELECT 1 FROM git_branches WHERE repo_id = ? AND name = ?`, repo, ref)
		var patterns []string
		switch policy {
		case prdomain.BranchPolicyProtected:
			patterns = projection.All(db, scanOne[string], `SELECT pattern FROM branch_rules WHERE repo_id = ? ORDER BY id`, repo)
		case prdomain.BranchPolicyCustom:
			kind := prdomain.PolicyTag
			if branch {
				kind = prdomain.PolicyBranch
			}
			patterns = projection.All(db, scanOne[string], `SELECT name FROM environment_patterns WHERE environment_id = ? AND target = ? ORDER BY id`, id, string(kind))
		case prdomain.BranchPolicyAll:
		}
		env.Allows = policy.DeploysTo(ref, branch, patterns)
		if out == nil {
			out = map[string]prdomain.EnvironmentNow{}
		}
		out[name] = env
	}
	return out
}

// awaitReview are the jobs of a run's latest attempt that wait for a review of an environment.
const awaitReview = `SELECT c.id FROM check_runs c JOIN workflow_runs r ON r.suite_id = c.suite_id JOIN workflow_plan_jobs j ON j.suite_id = c.suite_id AND j.pos = c.job
	WHERE r.run_id = ? AND c.attempt = r.run_attempt AND c.status = 'waiting' AND c.reviewed = '' AND lower(j.environment) = ?`

func checkDeploymentsReviewed(db projection.DB, ev eventlog.Event, p prdomain.DeploymentsReviewed) error {
	if err := p.Valid(); err != nil {
		return err //nolint:wrapcheck // the refusal
	}
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	run, err := workflowRun(db, ev, a, p.Run)
	if err != nil {
		return err
	}
	var seen []string
	for _, name := range p.Environments {
		var id int64
		var is string
		var others bool // whoever asked for the run is no reviewer of it
		switch there := db.Get(`SELECT id, name, prevent_self_review FROM environments WHERE repo_id = ? AND name_key = ?`, []any{a.ID, key(name)}, &id, &is, &others); {
		case !there:
			return fmt.Errorf("%w: environment %q in %s", eventlog.ErrReference, name, p.Repo)
		case slices.Contains(seen, key(name)):
			return fmt.Errorf("%w: environment %q is named twice", eventlog.ErrInvalid, name)
		case !db.Has(awaitReview, p.Run, key(name)):
			return fmt.Errorf("%w: no job of run %d waits for a review of %q", eventlog.ErrInvalid, p.Run, is)
		case others && key(ev.Actor) == key(run.By) || !reviewsFor(db, id, a.By.ID):
			return fmt.Errorf("%w: %w: %q, of %q", eventlog.ErrNotAllowed, prdomain.ErrNotReviewer, ev.Actor, is)
		}
		seen = append(seen, key(name))
	}
	return nil
}

// reviewsFor says that somebody may review an environment's jobs: a reviewer it lists, or a member of
// a team it lists.
func reviewsFor(db projection.DB, environment, user int64) bool {
	return db.Has(`WITH RECURSIVE theirs (id) AS (SELECT team_id FROM team_members WHERE user_id = ?2 UNION SELECT t.parent_id FROM teams t JOIN theirs ON t.id = theirs.id WHERE t.parent_id IS NOT NULL)
		SELECT 1 FROM environment_reviewers r WHERE r.environment_id = ?1 AND (r.user_id = ?2 OR r.team_id IN (SELECT id FROM theirs))`, environment, user)
}

// letJobsGo has the review said of the jobs that waited for it.
func letJobsGo(tx projection.Tx, p prdomain.DeploymentsReviewed) {
	for _, name := range p.Environments {
		tx.ExecAll(`UPDATE check_runs SET reviewed = ? WHERE id IN (`+awaitReview+`)`, p.State, p.Run, key(name))
	}
}

// madeForJob says that a write about a job's deployment is the one that the twin makes next, by who it
// is to be by.
func madeForJob(db projection.DB, ev eventlog.Event, job int64) bool {
	var suite int64
	if !db.Get(`SELECT suite_id FROM check_runs WHERE id = ?`, []any{job}, &suite) {
		return false
	}
	r, ok := runNow(db, suite, ev.At)
	next, _ := r.Next()
	return ok && key(next.Actor) == key(ev.Actor) && reflect.DeepEqual(next.Payload, ev.Payload)
}

// checkJobsDeployment: a job's deployment is the twin's to make, whatever who asked for the run may do
// themselves.
//
// 402: every other deployment.
func checkJobsDeployment(db projection.DB, ev eventlog.Event, p prdomain.DeploymentCreated) error {
	if p.Job != 0 && !madeForJob(db, ev, p.Job) {
		return fmt.Errorf("%w: the deployment of job %d is GitHub Actions' to make, as the job is queued", eventlog.ErrInvalid, p.Job)
	}
	return nil
}

// jobOfDeployment is the job whose deployment one is, 0 for none.
func jobOfDeployment(db projection.DB, deployment int64) (job int64) {
	db.Get(`SELECT COALESCE(job_id, 0) FROM deployments WHERE id = ?`, []any{deployment}, &job)
	return job
}

// JobHandOff is a job of a workflow run as a runner is handed it, by the job's ID
// (docs/actions.md#handing-a-job-to-a-runner), as the state is now. One that isn't there is
// eventlog.ErrReference, and one of a run that the twin didn't start prdomain.ErrContextsUntold.
func JobHandOff(db projection.DB, job int64) (out prdomain.JobHandOff, err error) {
	var (
		suite, repo    int64
		place, attempt int
		number         int
		path, event    string
		fork           bool
		hand           sql.NullString
		run            prdomain.RunHand
	)
	if !db.Get(`SELECT c.suite_id, c.repo_id, c.job, c.attempt, r.run_number, w.path, r.event, r.head_repo_id IS NOT c.repo_id, r.hand FROM check_runs c JOIN workflow_runs r ON r.suite_id = c.suite_id JOIN workflows w ON w.id = r.workflow_id
		WHERE c.id = ? AND c.job IS NOT NULL`, []any{job}, &suite, &repo, &place, &attempt, &number, &path, &event, &fork, &hand) {
		return out, fmt.Errorf("%w: job %d", eventlog.ErrReference, job)
	}
	if !hand.Valid {
		return out, fmt.Errorf("%w: %w: job %d: tell its runner what it needs yourself", eventlog.ErrInvalid, prdomain.ErrContextsUntold, job)
	}
	_, at := db.LastWrite()
	r, _ := runNow(db, suite, at)
	if attempt != r.Attempt {
		return out, fmt.Errorf("%w: job %d is of attempt %d of its run, which has had another since", eventlog.ErrInvalid, job, attempt)
	}
	if err := unmarshalList(hand.String, &run); err != nil {
		return out, err
	}
	out = r.HandOff(place, run)
	out.Number, out.Path = number, path
	if !fork || !prdomain.ForkReadOnly(event) {
		secrets, err := orgproj.ActionsFor(db.Context(), db, orgproj.ActionsSecrets, repo)
		if err != nil {
			return out, err //nolint:wrapcheck // it says what it is
		}
		for _, s := range secrets {
			out.Secrets = append(out.Secrets, orgdomain.ActionsValue{Name: s.Name, Value: s.Value, Sealed: s.Sealed})
		}
	}
	return out, nil
}
