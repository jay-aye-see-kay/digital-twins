package prdb

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What a write of a deployment is held to, and of an environment (docs/domain-deployments.md); and the
// earlier deployments that the twin makes inactive.

// deploymentAccess is who may write a repository's deployments: a person with write ("Users with push
// access can create deployment statuses", documented), or an App with the deployments permission at
// write, whatever its role (believed, as a status's).
func deploymentAccess(db statedb.DB, w write.Write, repo string) (orgdb.RepoAccess, error) {
	if prdomain.ByActions(w) {
		return repoAccess(db, w, repo, orgdomain.Write)
	}
	return grantAccess(db, w, repo, "deployments", fmt.Errorf("%w: %q needs write on deployments on %s", orgdomain.ErrAppPermission, w.Actor, repo))
}

func checkDeploymentCreated(db statedb.DB, w write.Write, p prdomain.DeploymentCreated) error {
	if err := p.Valid(); err != nil {
		return err
	}
	if p.Job != 0 {
		// A job's is the twin's to make, whatever who asked for the run may do themselves.
		if !madeForJob(db, w, p.Job) {
			return fmt.Errorf("%w: the deployment of job %d is GitHub Actions' to make, as the job is queued", write.ErrInvalid, p.Job)
		}
		return nil
	}
	a, err := deploymentAccess(db, w, p.Repo)
	if err != nil {
		return err
	}
	if err := hasCommit(db, a, p.SHA, p.Repo); err != nil {
		return err
	}
	if p.Merges() {
		store := loadStore(db, a.ID)
		if tip, ok := store.Tip(a.DefaultBranch); ok && !contains(db, a.ID, store, p.SHA, tip.SHA) {
			return prdomain.UnmodelledDeployment("auto_merge of %s into %s, which is behind it: the merge GitHub makes, or its 409 for a conflict, isn't modelled (send \"auto_merge\": false)", a.DefaultBranch, p.Ref)
		}
	}
	if p.RequiredContexts != nil && len(p.RequiredContexts) == 0 {
		return nil // whatever the commit has, which may be a lot
	}
	contexts := deploymentContexts(db, a.ID, p.SHA, ts(w))
	return p.Meets(contexts)
}

// contains says whether an ancestor is behind a commit, which may be a pull request's test merge:
// the store hasn't got that, but has its parents.
func contains(db statedb.DB, repoID int64, store *gitmodel.Store, sha, ancestor string) bool {
	var base, head string
	if db.Get(`SELECT base_sha, head_sha FROM test_merges WHERE repo_id = ? AND sha = ?`, []any{repoID, sha}, &base, &head) {
		return store.IsAncestor(ancestor, base) || store.IsAncestor(ancestor, head)
	}
	return store.IsAncestor(ancestor, sha)
}

// deploymentContexts are a commit's contexts as a deployment verifies them (believed;
// docs/domain-deployments.md#required-contexts): each context's latest status with its own state, and
// each check run, which reads pending until it is over, then success if it passed, was skipped or is
// neutral, else failure. A run of an attempt or of a workflow run that a later one replaced isn't among
// them. By name, a status before a run.
func deploymentContexts(db statedb.DB, repo int64, sha, now string) []prdomain.DeploymentContext {
	statuses := latestStatuses(db, repo, sha)
	runs := gateRuns(db, repo, sha, now, nil)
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
	return out
}

func checkDeploymentStatusCreated(db statedb.DB, w write.Write, p prdomain.DeploymentStatusCreated) error {
	// The twin makes some itself, whatever their actor may do: a job's, as the job starts and ends, and
	// the inactive one that a success brings on.
	job := jobOfDeployment(db, p.Deployment)
	own := job != 0 && madeForJob(db, w, job) || p.State == prdomain.DeploymentInactive &&
		db.Has(`SELECT 1 FROM deployments d JOIN actors a ON a.id = d.inactive_by_id WHERE d.id = ? AND a.login_key = ?`, p.Deployment, key(w.Actor))
	if err := p.Valid(own); err != nil || own {
		return err
	}
	a, err := deploymentAccess(db, w, p.Repo)
	if err == nil && !db.Has(`SELECT 1 FROM deployments WHERE id = ? AND repo_id = ?`, p.Deployment, a.ID) {
		err = fmt.Errorf("%w: deployment %d in %s", write.ErrReference, p.Deployment, a.FullName)
	}
	return err
}

func checkDeploymentDeleted(db statedb.DB, w write.Write, p prdomain.DeploymentDeleted) error {
	a, err := deploymentAccess(db, w, p.Repo)
	if err != nil {
		return err
	}
	var state prdomain.DeploymentStatusState
	var only, onlyInEnvironment bool
	if !db.Get(`SELECT d.state,
			NOT EXISTS (SELECT 1 FROM deployments o WHERE o.repo_id = d.repo_id AND o.id <> d.id),
			NOT EXISTS (SELECT 1 FROM deployments o WHERE o.repo_id = d.repo_id AND o.id <> d.id AND o.environment = d.environment)
		FROM deployments d WHERE d.id = ? AND d.repo_id = ?`, []any{p.Deployment, a.ID}, &state, &only, &onlyInEnvironment) {
		return fmt.Errorf("%w: deployment %d in %s", write.ErrReference, p.Deployment, a.FullName)
	}
	return p.Refuses(state, only, onlyInEnvironment)
}

// followDeployments offers the inactive status of each deployment that a later one's success makes
// inactive, the oldest first.
func followDeployments(db statedb.DB, offer func(write.Draft) (goOn bool)) {
	for _, d := range statedb.All(db, func(r *sql.Rows) (d write.Draft, err error) {
		// With the description that a status has when its request names none.
		p := prdomain.DeploymentStatusCreated{State: prdomain.DeploymentInactive, Description: new("")}
		var run, job int64
		if err := r.Scan(&d.Actor, &p.Repo, &p.Deployment, &run, &job); err != nil {
			return d, err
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
func environmentAccess(db statedb.DB, w write.Write, repo, name string) (env environmentIn, err error) {
	a, err := repoAccess(db, w, repo, orgdomain.Admin)
	if err == nil && !db.Get(`SELECT id, name, policy FROM environments WHERE repo_id = ? AND name_key = ?`, []any{a.ID, key(name)}, &env.id, &env.name, &env.policy) {
		err = fmt.Errorf("%w: environment %q in %s", write.ErrReference, name, repo)
	}
	return env, err
}

func checkEnvironmentConfigured(db statedb.DB, w write.Write, p prdomain.EnvironmentConfigured) error {
	if err := p.Valid(); err != nil {
		return err
	}
	a, err := repoAccess(db, w, p.Repo, orgdomain.Admin)
	if err != nil {
		return err
	}
	if err := p.PlanHas(a.RepoInfo); err != nil {
		return err
	}
	if len(p.Reviewers) > prdomain.MaxEnvironmentReviewers {
		return fmt.Errorf("%w: an environment has at most %d reviewers", write.ErrInvalid, prdomain.MaxEnvironmentReviewers)
	}
	if p.PreventSelfReview && len(p.Reviewers) == 0 {
		return prdomain.UnmodelledEnvironment("prevent_self_review with no reviewers")
	}
	seen := map[prdomain.EnvironmentReviewer]bool{}
	for _, r := range p.Reviewers {
		folded := prdomain.EnvironmentReviewer{User: key(r.User), Team: key(r.Team)}
		switch {
		case (r.User == "") == (r.Team == ""):
			return fmt.Errorf("%w: a reviewer is a user or a team", write.ErrInvalid)
		case seen[folded]:
			return prdomain.UnmodelledEnvironment("a reviewer named twice")
		case r.User != "":
			// "The reviewers must have at least read access to the repository."
			if _, err := personIn(db, a, r.User); err != nil {
				return fmt.Errorf("%w: reviewer %q can't read %s", write.ErrReference, r.User, p.Repo)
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

func checkEnvironmentDeleted(db statedb.DB, w write.Write, p prdomain.EnvironmentDeleted) error {
	_, err := environmentAccess(db, w, p.Repo, p.Name)
	return err
}

// checkPattern checks a name pattern the environment is to have: one that File.fnmatch can match a
// ref's name with, which it hasn't got for that target (GitHub's 303 for one it has).
func (e environmentIn) checkPattern(db statedb.DB, name string, target prdomain.PolicyTarget, but int64) error {
	if err := prdomain.ValidPattern(name); err != nil {
		return err
	}
	if db.Has(`SELECT 1 FROM environment_patterns WHERE environment_id = ? AND name = ? AND target = ? AND id <> ?`, e.id, name, string(target), but) {
		return fmt.Errorf("%w: the name pattern %q of environment %s", write.ErrExists, name, e.name)
	}
	return nil
}

func checkBranchPolicyCreated(db statedb.DB, w write.Write, p prdomain.DeploymentBranchPolicyCreated) error {
	if p.Target != prdomain.PolicyBranch && p.Target != prdomain.PolicyTag {
		return fmt.Errorf("%w: a name pattern is of a branch or a tag, not %q", write.ErrInvalid, p.Target)
	}
	env, err := environmentAccess(db, w, p.Repo, p.Environment)
	if err != nil {
		return err
	}
	if env.policy != prdomain.BranchPolicyCustom {
		return fmt.Errorf("%w: %w: %s", write.ErrInvalid, prdomain.ErrNoCustomPolicies, env.name)
	}
	return env.checkPattern(db, p.Name, p.Target, 0)
}

// patternAccess is environmentAccess, and the target of one of its name patterns.
func patternAccess(db statedb.DB, w write.Write, repo, name string, pattern int64) (env environmentIn, target prdomain.PolicyTarget, err error) {
	env, err = environmentAccess(db, w, repo, name)
	if err == nil && !db.Get(`SELECT target FROM environment_patterns WHERE id = ? AND environment_id = ?`, []any{pattern, env.id}, &target) {
		err = fmt.Errorf("%w: name pattern %d of environment %s", write.ErrReference, pattern, env.name)
	}
	return env, target, err
}

func checkBranchPolicyUpdated(db statedb.DB, w write.Write, p prdomain.DeploymentBranchPolicyUpdated) error {
	env, target, err := patternAccess(db, w, p.Repo, p.Environment, p.Policy)
	if err != nil {
		return err
	}
	return env.checkPattern(db, p.Name, target, p.Policy)
}

func checkBranchPolicyDeleted(db statedb.DB, w write.Write, p prdomain.DeploymentBranchPolicyDeleted) error {
	_, _, err := patternAccess(db, w, p.Repo, p.Environment, p.Policy)
	return err
}
