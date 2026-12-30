package prproj

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// What a write of a deployment is held to, and of an environment (docs/domain-deployments.md); and the
// earlier deployments that the twin makes inactive.

// deploymentAccess is who may write a repository's deployments: a person with write ("Users with push
// access can create deployment statuses", documented), or an App with the deployments permission at
// write, whatever its role (believed, as a status's).
func deploymentAccess(db projection.DB, ev eventlog.Event, repo string) (orgproj.RepoAccess, error) {
	if prdomain.ByActions(ev) {
		return repoAccess(db, ev, repo, orgdomain.Write)
	}
	return grantAccess(db, ev, repo, "deployments", fmt.Errorf("%w: %q needs write on deployments on %s", orgdomain.ErrAppPermission, ev.Actor, repo))
}

func checkDeploymentCreated(db projection.DB, ev eventlog.Event, p prdomain.DeploymentCreated) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Job != 0 {
		// A job's is the twin's to make, whatever who asked for the run may do themselves.
		if !madeForJob(db, ev, p.Job) {
			return fmt.Errorf("%w: the deployment of job %d is GitHub Actions' to make, as the job is queued", eventlog.ErrInvalid, p.Job)
		}
		return nil
	}
	a, err := deploymentAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	if err := hasCommit(db, a, p.SHA, p.Repo); err != nil {
		return err
	}
	if p.Merges() {
		store, err := loadStore(db.Context(), db, a.ID)
		if err != nil {
			return err
		}
		if tip, ok := store.Tip(a.DefaultBranch); ok && !store.IsAncestor(tip.SHA, p.SHA) {
			return prdomain.UnmodelledDeployment("auto_merge of %s into %s, which is behind it: the merge GitHub makes, or its 409 for a conflict, isn't modelled (send \"auto_merge\": false)", a.DefaultBranch, p.Ref)
		}
	}
	if p.RequiredContexts != nil && len(p.RequiredContexts) == 0 {
		return nil // whatever the commit has, which may be a lot
	}
	contexts, err := deploymentContexts(db, a.ID, p.SHA, ts(ev))
	if err != nil {
		return err
	}
	return p.Meets(contexts)
}

// deploymentContexts are a commit's contexts as a deployment verifies them (believed;
// docs/domain-deployments.md#required-contexts): each context's latest status with its own state, and
// each check run, which reads pending until it is over, then success if it passed, was skipped or is
// neutral, else failure. A run of an attempt or of a workflow run that a later one replaced isn't among
// them. By name, a status before a run.
func deploymentContexts(db projection.DB, repo int64, sha, now string) ([]prdomain.DeploymentContext, error) {
	statuses, err := latestStatuses(db.Context(), db, repo, sha)
	if err != nil {
		return nil, err
	}
	runs, err := gateRuns(db.Context(), db, repo, sha, now)
	if err != nil {
		return nil, err
	}
	out := make([]prdomain.DeploymentContext, 0, len(statuses)+len(runs))
	for _, s := range statuses {
		out = append(out, prdomain.DeploymentContext{Context: s.context, State: s.state})
	}
	for _, r := range runs {
		if r.Older {
			continue
		}
		c := prdomain.DeploymentContext{Context: r.Context, State: prdomain.StatusFailure}
		switch r.State {
		case prdomain.GatePassing:
			c.State = prdomain.StatusSuccess
		case prdomain.GatePending:
			c.State = prdomain.StatusPending
		case prdomain.GateFailing, prdomain.GateExpected:
		}
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b prdomain.DeploymentContext) int { return strings.Compare(a.Context, b.Context) })
	return out, nil
}

func checkDeploymentStatusCreated(db projection.DB, ev eventlog.Event, p prdomain.DeploymentStatusCreated) error {
	// The twin makes some itself, whatever their actor may do: a job's, as the job starts and ends, and
	// the inactive one that a success brings on.
	job := jobOfDeployment(db, p.Deployment)
	own := job != 0 && madeForJob(db, ev, job) || p.State == prdomain.DeploymentInactive &&
		db.Has(`SELECT 1 FROM deployments d JOIN actors a ON a.id = d.inactive_by_id WHERE d.id = ? AND a.login_key = ?`, p.Deployment, key(ev.Actor))
	if err := p.Valid(own); err != nil || own {
		return err
	}
	a, err := deploymentAccess(db, ev, p.Repo)
	if err == nil && !db.Has(`SELECT 1 FROM deployments WHERE id = ? AND repo_id = ?`, p.Deployment, a.ID) {
		err = fmt.Errorf("%w: deployment %d in %s", eventlog.ErrReference, p.Deployment, a.FullName)
	}
	return err
}

func checkDeploymentDeleted(db projection.DB, ev eventlog.Event, p prdomain.DeploymentDeleted) error {
	a, err := deploymentAccess(db, ev, p.Repo)
	if err != nil {
		return err
	}
	var state prdomain.DeploymentStatusState
	var only, onlyInEnvironment bool
	if !db.Get(`SELECT d.state,
			NOT EXISTS (SELECT 1 FROM deployments o WHERE o.repo_id = d.repo_id AND o.id <> d.id),
			NOT EXISTS (SELECT 1 FROM deployments o WHERE o.repo_id = d.repo_id AND o.id <> d.id AND o.environment = d.environment)
		FROM deployments d WHERE d.id = ? AND d.repo_id = ?`, []any{p.Deployment, a.ID}, &state, &only, &onlyInEnvironment) {
		return fmt.Errorf("%w: deployment %d in %s", eventlog.ErrReference, p.Deployment, a.FullName)
	}
	return p.Refuses(state, only, onlyInEnvironment)
}

// followDeployments offers the inactive status of each deployment that a later one's success makes
// inactive, the oldest first.
func followDeployments(db projection.DB, offer func(eventlog.Draft) (goOn bool)) {
	for _, d := range projection.All(db, func(r *sql.Rows) (d eventlog.Draft, err error) {
		// With the description that a status has when its request names none.
		p := prdomain.DeploymentStatusCreated{State: prdomain.DeploymentInactive, Description: new("")}
		var run, job int64
		if err := r.Scan(&d.Actor, &p.Repo, &p.Deployment, &run, &job); err != nil {
			return d, err //nolint:wrapcheck // All says what it is of
		}
		if run != 0 {
			p.LogURL = new(prdomain.JobPage(p.Repo, run, job))
		}
		d.Payload = p
		return d, nil
	}, `SELECT a.login, o.login || '/' || r.name, d.id, COALESCE(wr.run_id, 0), COALESCE(d.job_id, 0) FROM deployments d
			JOIN actors a ON a.id = d.inactive_by_id JOIN repos r ON r.id = d.repo_id JOIN actors o ON o.id = r.owner_id
			LEFT JOIN check_runs c ON c.id = d.job_id LEFT JOIN workflow_runs wr ON wr.suite_id = c.suite_id
		WHERE d.inactive_by_id IS NOT NULL ORDER BY d.id`) {
		if !offer(d) {
			return
		}
	}
}

// environmentIn is an environment that is there.
type environmentIn struct {
	id     int64
	name   string // as it was made
	policy prdomain.BranchPolicy
}

// environmentAccess is an environment of the repository, for who may configure them: an administrator,
// and an App with administration at write, which is its role (documented: "Administration" repository
// permissions (write)).
func environmentAccess(db projection.DB, ev eventlog.Event, repo, name string) (env environmentIn, err error) {
	a, err := repoAccess(db, ev, repo, orgdomain.Admin)
	if err == nil && !db.Get(`SELECT id, name, policy FROM environments WHERE repo_id = ? AND name_key = ?`, []any{a.ID, key(name)}, &env.id, &env.name, &env.policy) {
		err = fmt.Errorf("%w: environment %q in %s", eventlog.ErrReference, name, repo)
	}
	return env, err
}

func checkEnvironmentConfigured(db projection.DB, ev eventlog.Event, p prdomain.EnvironmentConfigured) error {
	if err := p.Valid(); err != nil {
		return err
	}
	a, err := repoAccess(db, ev, p.Repo, orgdomain.Admin)
	if err != nil {
		return err
	}
	if err := p.PlanHas(a.RepoInfo); err != nil {
		return err
	}
	if len(p.Reviewers) > prdomain.MaxEnvironmentReviewers {
		return fmt.Errorf("%w: an environment has at most %d reviewers", eventlog.ErrInvalid, prdomain.MaxEnvironmentReviewers)
	}
	if p.PreventSelfReview && len(p.Reviewers) == 0 {
		return prdomain.UnmodelledEnvironment("prevent_self_review with no reviewers")
	}
	seen := map[prdomain.EnvironmentReviewer]bool{}
	for _, r := range p.Reviewers {
		folded := prdomain.EnvironmentReviewer{User: key(r.User), Team: key(r.Team)}
		switch {
		case (r.User == "") == (r.Team == ""):
			return fmt.Errorf("%w: a reviewer is a user or a team", eventlog.ErrInvalid)
		case seen[folded]:
			return prdomain.UnmodelledEnvironment("a reviewer named twice")
		case r.User != "":
			// "The reviewers must have at least read access to the repository."
			if _, err := personIn(db, a, r.User); err != nil {
				return fmt.Errorf("%w: reviewer %q can't read %s", eventlog.ErrReference, r.User, p.Repo)
			}
		default:
			if _, err := reviewTeam(db, a, r.Team); err != nil {
				return fmt.Errorf("reviewer: %w", err)
			}
		}
		seen[folded] = true
	}
	return nil
}

func checkEnvironmentDeleted(db projection.DB, ev eventlog.Event, p prdomain.EnvironmentDeleted) error {
	_, err := environmentAccess(db, ev, p.Repo, p.Name)
	return err
}

// checkPattern checks a name pattern the environment is to have: one that File.fnmatch can match a
// ref's name with, which it hasn't got for that target (GitHub's 303 for one it has).
func (e environmentIn) checkPattern(db projection.DB, name string, target prdomain.PolicyTarget, but int64) error {
	if err := prdomain.ValidPattern(name); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM environment_patterns WHERE environment_id = ? AND name = ? AND target = ? AND id <> ?`, e.id, name, string(target), but) {
		return fmt.Errorf("%w: the name pattern %q of environment %s", eventlog.ErrExists, name, e.name)
	}
	return nil
}

func checkBranchPolicyCreated(db projection.DB, ev eventlog.Event, p prdomain.DeploymentBranchPolicyCreated) error {
	if p.Target != prdomain.PolicyBranch && p.Target != prdomain.PolicyTag {
		return fmt.Errorf("%w: a name pattern is of a branch or a tag, not %q", eventlog.ErrInvalid, p.Target)
	}
	env, err := environmentAccess(db, ev, p.Repo, p.Environment)
	if err != nil {
		return err
	}
	if env.policy != prdomain.BranchPolicyCustom {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, prdomain.ErrNoCustomPolicies, env.name)
	}
	return env.checkPattern(db, p.Name, p.Target, 0)
}

// patternAccess is environmentAccess, and the target of one of its name patterns.
func patternAccess(db projection.DB, ev eventlog.Event, repo, name string, pattern int64) (env environmentIn, target prdomain.PolicyTarget, err error) {
	env, err = environmentAccess(db, ev, repo, name)
	if err == nil && !db.Get(`SELECT target FROM environment_patterns WHERE id = ? AND environment_id = ?`, []any{pattern, env.id}, &target) {
		err = fmt.Errorf("%w: name pattern %d of environment %s", eventlog.ErrReference, pattern, env.name)
	}
	return env, target, err
}

func checkBranchPolicyUpdated(db projection.DB, ev eventlog.Event, p prdomain.DeploymentBranchPolicyUpdated) error {
	env, target, err := patternAccess(db, ev, p.Repo, p.Environment, p.Policy)
	if err != nil {
		return err
	}
	return env.checkPattern(db, p.Name, target, p.Policy)
}

func checkBranchPolicyDeleted(db projection.DB, ev eventlog.Event, p prdomain.DeploymentBranchPolicyDeleted) error {
	_, _, err := patternAccess(db, ev, p.Repo, p.Environment, p.Policy)
	return err
}
