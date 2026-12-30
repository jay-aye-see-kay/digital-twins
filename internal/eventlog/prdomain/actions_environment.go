package prdomain

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// A job's environment (card 376, docs/domain-deployments.md#a-jobs-environment): a job
// that deploys to one has a deployment, made as the job is, and a status of it as the job
// starts and as it ends. Both are writes that the twin makes (RunNow.Next), by who asked for the
// run's attempt, whose they are on GitHub (observed). Every rule here is believed, from GitHub's
// documentation and what public repositories show.

// JobEnvironment is a planned job's `environment`.
type JobEnvironment struct {
	// Name is the environment's, as the file names it: one that isn't there is made.
	Name string `json:"name"`
	// URL is the file's `url`, the environment_url of the job's deployment statuses, and
	// URLExpr one that is an expression, as the file has it: its runner says what it came
	// to as the job ends (CheckRunUpdated.EnvironmentURL), and until then nobody knows.
	URL     string `json:"url,omitempty"`
	URLExpr string `json:"url_expr,omitempty"`
	// NoDeployment is the file's `deployment: false`: the job makes none.
	NoDeployment bool `json:"no_deployment,omitempty"`
}

func (e *JobEnvironment) check(job string) error {
	switch {
	case e == nil:
	case strings.TrimSpace(e.Name) == "" || utf8.RuneCountInString(e.Name) > MaxEnvironmentName:
		return fmt.Errorf("%w: the environment of job %q needs a name of at most %d characters", eventlog.ErrInvalid, job, MaxEnvironmentName)
	case e.URL != "" && e.URLExpr != "":
		return fmt.Errorf("%w: the environment of job %q has a url, or an expression of one", eventlog.ErrInvalid, job)
	}
	return nil
}

// CheckEnvironments refuses, by name, a run for a pull request with a job whose
// environment has a policy of refs: such a run's ref is its pull request's merge ref,
// refs/pull/N/merge, which the twin's runs don't name. policy is an environment's, with its name
// as it is spelled, and BranchPolicyAll for one that isn't there.
func (p Plan) CheckEnvironments(event string, policy func(name string) (string, BranchPolicy)) error {
	if !strings.HasPrefix(event, "pull_request") {
		return nil
	}
	for _, j := range p {
		if j.Environment == nil || j.When == WhenNever {
			continue
		}
		if name, policy := policy(j.Environment.Name); policy != BranchPolicyAll {
			return UnmodelledEnvironment("job %q of a run for %s deploys to %q, which has a policy of refs: whether a pull request's merge ref may deploy isn't built", j.Name, event, name)
		}
	}
	return nil
}

// EnvironmentNow is an environment as a job of a workflow run finds it.
type EnvironmentNow struct {
	WaitTimer int  // in minutes
	Reviewed  bool // it has reviewers
	// Allows is that the run's ref may deploy to it (DeploysTo).
	Allows bool
}

// DeploysTo says a ref of the repository, a branch or a tag by its short name, may deploy to
// an environment (documented, "Deployment branches and tags"):
//
//   - with no policy, any;
//   - with protected_branches, a branch that a protection rule covers, and any branch "if
//     no branch protection rules are defined for any branch in the repository"; no tag;
//   - with custom_branch_policies, one that a name pattern of its kind matches, as
//     File.fnmatch does, where "wildcard characters will not match /".
//
// patterns are those of the repository's rules, or the environment's of the ref's kind.
func (p BranchPolicy) DeploysTo(ref string, branch bool, patterns []string) bool {
	matched := slices.ContainsFunc(patterns, func(pattern string) bool { return MatchesBranch(pattern, ref) })
	switch p {
	case BranchPolicyProtected:
		return branch && (len(patterns) == 0 || matched)
	case BranchPolicyCustom:
		return matched
	case BranchPolicyAll:
	}
	return true
}

// JobGate is what a job that waits for its environment waits for: since when, and
// what a reviewer said of it, ReviewApproved, ReviewRejected or "".
type JobGate struct {
	Since    time.Time
	Reviewed string
}

// JobDeployment is a job's deployment.
type JobDeployment struct {
	// Deployment is its ID, 0 for none, and Protected that its environment had a protection as
	// it was made.
	Deployment int64
	Protected  bool
	// Deleted is that somebody deleted it: nothing more is said of it (twin).
	Deleted bool
	// Deployed is the state of the last status that the twin gave it, "" for none.
	Deployed DeploymentStatusState
	// EnvironmentURL is what the job's runner made of the file's expression, "" for nothing.
	EnvironmentURL string
}

// environment is that of the job at a place of the plan. there is false if it has none, or the
// repository hasn't got it yet.
func (r RunNow) environment(place int) (env EnvironmentNow, there bool) {
	if e := r.Plan[place-1].Environment; e != nil {
		env, there = r.Environments[fold(e.Name)]
	}
	return env, there
}

// gated is the status of a job that would be queued: waiting, where its environment has
// reviewers or a wait timer ("a job referencing an environment must follow any protection
// rules for the environment before running", documented).
func (r RunNow) gated(place int) CheckStatus {
	if env, there := r.environment(place); there && (env.Reviewed || env.WaitTimer > 0) {
		return CheckWaiting
	}
	return CheckQueued
}

// mayDeploy says the run's ref may deploy to the environment of the job at a place.
func (r RunNow) mayDeploy(place int) bool {
	env, there := r.environment(place)
	return !there || env.Allows
}

// jobWait is a job, by its place, that waits for nothing but its environment's timer. place is 0
// for none.
type jobWait struct {
	place int
	over  time.Time
}

func (r RunNow) letGo(place int) eventlog.Payload {
	return CheckRunUpdated{Repo: r.Repo, Run: r.Jobs[place].ID, Status: CheckQueued}
}

// passing is what the protections of its jobs' environments next do to the run: a waiting job
// that a reviewer refused, or whose environment is gone, fails; one that needs no review any
// more, or none at all, is queued once its wait timer is over, which counts from when it began
// to wait. wait is the first whose timer isn't.
func (r RunNow) passing() (next eventlog.Payload, wait jobWait) {
	for i := range r.Plan {
		j := r.Jobs[i+1]
		if j.Status != CheckWaiting {
			continue
		}
		env, there := r.environment(i + 1)
		switch {
		case !there || j.Reviewed == ReviewRejected:
			return CheckRunUpdated{Repo: r.Repo, Run: j.ID, Conclusion: ConclusionFailure}, jobWait{}
		case env.Reviewed && j.Reviewed == "":
			continue
		}
		over := j.Since.Add(time.Duration(env.WaitTimer) * time.Minute)
		if !r.At.Before(over) {
			return r.letGo(i + 1), jobWait{}
		}
		if wait.place == 0 || over.Before(wait.over) {
			wait = jobWait{i + 1, over}
		}
	}
	return nil, wait
}

// deploying is what the run's jobs next need of their deployments, in the plan's
// order: the deployment of a job that was queued and has none, or a status that says how
// the job is: in_progress once it runs, and its end. nil if nothing. A job that was
// skipped, or copied from an attempt before, has none; one that ended without ever
// running has a deployment with no status (believed).
func (r RunNow) deploying() eventlog.Payload {
	for i, planned := range r.Plan {
		j, there := r.Jobs[i+1]
		env := planned.Environment
		if env == nil || env.NoDeployment || !there || j.Copied || j.Attempt < r.Attempt || j.Deleted {
			continue
		}
		if j.Deployment == 0 {
			if j.Status == CheckCompleted {
				continue // skipped, or over before anything was made
			}
			off := false
			return DeploymentCreated{
				Repo: r.Repo, Ref: r.Ref, SHA: r.SHA, Task: DefaultDeploymentTask, Environment: env.Name, Job: j.ID,
				RequiredContexts: []string{}, AutoMerge: &off, ProductionEnvironment: &off,
			}
		}
		state := j.owed()
		if state == "" || j.Deployed == state {
			continue
		}
		st := DeploymentStatusCreated{Repo: r.Repo, Deployment: j.Deployment, State: state, Description: new(""), LogURL: new(JobPage(r.Repo, r.Run, j.ID))}
		if url := cmp.Or(env.URL, j.EnvironmentURL); url != "" {
			st.EnvironmentURL = new(url)
		}
		return st
	}
	return nil
}

// owed is the state of the status that the job's deployment is next to have, "" for none.
//
// Of a deployment to an environment that had no protection: in_progress once the job
// runs, and its end. Of one that had a protection, as observed: waiting as it is made,
// queued once the job is, then the same; and its end though it never ran, where a
// reviewer refused it or it was cancelled as it waited (believed).
func (j JobNow) owed() DeploymentStatusState {
	ran := !j.Began.IsZero()
	switch {
	case j.Protected && j.Deployed == "":
		return DeploymentWaiting
	case j.Protected && j.Deployed == DeploymentWaiting && (j.Status == CheckQueued || j.Status == CheckInProgress || j.Status == CheckCompleted && ran):
		return DeploymentQueued
	case j.Status == CheckInProgress:
		return DeploymentInProgress
	case j.Status == CheckCompleted && (ran || j.Protected):
		return deploymentEnd(j.Conclusion)
	}
	return ""
}

// deploymentEnd is the state of the status that a job's end gives its deployment:
// success or failure as the job's (observed), and error for one that was cancelled or
// ran out of time (observed once, of a job six hours old; believed of the rest).
func deploymentEnd(c CheckConclusion) DeploymentStatusState {
	switch c { //nolint:exhaustive // a job that ran has no other (jobConclusionGiven)
	case ConclusionSuccess:
		return DeploymentSuccess
	case ConclusionFailure:
		return DeploymentFailure
	}
	return DeploymentError
}

// JobPage is the web page of a job of a workflow run, which its deployment's statuses
// have as their log_url (observed).
func JobPage(repo string, run, job int64) string {
	return fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", repo, run, job)
}

// TypeDeploymentsReviewed is a reviewer letting jobs that wait for environments go, or
// refusing them.
const TypeDeploymentsReviewed eventlog.Type = "deployments_reviewed"

// The states of a review.
const (
	ReviewApproved = "approved"
	ReviewRejected = "rejected"
)

// ErrNotReviewer is a review by someone who may not review an environment it names.
var ErrNotReviewer = errors.New("not a reviewer of the environment")

// DeploymentsReviewed is a reviewer approving or rejecting, with a comment, the jobs of a
// workflow run that wait for the environments named (REST's
// actions/review-pending-deployments-for-run). One approval lets a job go ("Only one of
// the required reviewers needs to approve the job for it to proceed", documented), and a
// rejection fails it ("If a job is rejected, the workflow will fail").
type DeploymentsReviewed struct {
	Repo         string   `json:"repo"`
	Run          int64    `json:"run"`
	Environments []string `json:"environments"`
	State        string   `json:"state"`
	Comment      string   `json:"comment,omitempty"`
}

// EventType implements eventlog.Payload.
func (DeploymentsReviewed) EventType() eventlog.Type { return TypeDeploymentsReviewed }

// Valid is what is wrong with the review itself.
func (p DeploymentsReviewed) Valid() error {
	if p.State != ReviewApproved && p.State != ReviewRejected {
		return fmt.Errorf("%w: a review is approved or rejected, not %q", eventlog.ErrInvalid, p.State)
	}
	if len(p.Environments) == 0 {
		return fmt.Errorf("%w: a review names the environments it is of", eventlog.ErrInvalid)
	}
	return nil
}
