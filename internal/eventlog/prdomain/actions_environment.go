package prdomain

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// A job's environment (card 376, docs/domain-deployments.md#a-jobs-environment): a job
// that deploys to one has a deployment, made as the job is, and a status of it as the job
// starts and as it ends. Both are events the twin makes, by who asked for the run's
// attempt, whose they are on GitHub (observed). Every rule here is believed, from GitHub's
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

// checkEnvironments refuses, by name, a run for a pull request with a job whose
// environment has a policy of refs: such a run's ref is its pull request's merge ref,
// refs/pull/N/merge, which the twin's runs don't name.
func (p Plan) checkEnvironments(rs *repoState, event string) error {
	if !strings.HasPrefix(event, "pull_request") {
		return nil
	}
	for _, j := range p {
		if j.Environment == nil || j.When == WhenNever {
			continue
		}
		if env := rs.environment(j.Environment.Name); env != nil && env.policy != BranchPolicyAll {
			return unmodelledEnvironment("job %q of a run for %s deploys to %q, which has a policy of refs: whether a pull request's merge ref may deploy isn't built", j.Name, event, env.name)
		}
	}
	return nil
}

func (e *environment) protected() bool {
	return e.waitTimer > 0 || len(e.reviewers) > 0 || e.policy != BranchPolicyAll
}

// jobGate is what a job that waits for its environment waits for: since when, and
// whether a reviewer has let it go or refused it.
type jobGate struct {
	since              time.Time
	approved, rejected bool
}

// environmentOf is the environment of the job at a place of a run's plan, nil if it has
// none or the repository hasn't got it yet.
func (cs *checkState) environmentOf(s *checkSuite, place int) *environment {
	env := s.plan[place-1].Environment
	if env == nil {
		return nil
	}
	return cs.of.environment(env.Name)
}

// gated is the status of a job that would be queued: waiting, where its environment has
// reviewers or a wait timer ("a job referencing an environment must follow any protection
// rules for the environment before running", documented).
func (cs *checkState) gated(s *checkSuite, place int) CheckStatus {
	if env := cs.environmentOf(s, place); env != nil && (len(env.reviewers) > 0 || env.waitTimer > 0) {
		return CheckWaiting
	}
	return CheckQueued
}

// mayDeploy says the run's ref may deploy to the environment of the job at a place.
func (cs *checkState) mayDeploy(s *checkSuite, place int) bool {
	env := cs.environmentOf(s, place)
	return env == nil || env.allows(cs.of, s.branch)
}

// allows says a ref of the repository, a branch or a tag by its short name, may deploy to
// the environment (documented, "Deployment branches and tags"):
//
//   - with no policy, any;
//   - with protected_branches, a branch that a protection rule covers, and any branch "if
//     no branch protection rules are defined for any branch in the repository"; no tag;
//   - with custom_branch_policies, one that a name pattern of its kind matches, as
//     File.fnmatch does, where "wildcard characters will not match /".
func (e *environment) allows(rs *repoState, ref string) bool {
	branch := false
	if rs.store != nil {
		_, branch = rs.store.Tip(ref)
	}
	switch e.policy {
	case BranchPolicyProtected:
		return branch && (len(rs.rules) == 0 || slices.ContainsFunc(rs.rules, func(r *protection) bool { return MatchesBranch(r.pattern, ref) }))
	case BranchPolicyCustom:
		return slices.ContainsFunc(e.patterns, func(n *namePattern) bool {
			return (n.target == PolicyBranch) == branch && MatchesBranch(n.name, ref)
		})
	case BranchPolicyAll:
	}
	return true
}

// passing is what the protections of its jobs' environments next do to a run, at a
// moment: a waiting job that a reviewer refused, or whose environment is gone, fails; one
// that needs no review any more, or none at all, is queued once its wait timer is over,
// which counts from when it began to wait. timer is the first such time still to come.
func (cs *checkState) passing(s *checkSuite, at time.Time) (next runStep, timer runDeadline) {
	for i := range s.plan {
		job := s.jobs[i+1]
		run := cs.runs[job]
		if run == nil || run.status != CheckWaiting || run.gate == nil {
			continue
		}
		env := cs.environmentOf(s, i+1)
		if env == nil || run.gate.rejected {
			return func(repo string) eventlog.Payload {
				return CheckRunUpdated{Repo: repo, Run: job, Conclusion: ConclusionFailure}
			}, runDeadline{}
		}
		if len(env.reviewers) > 0 && !run.gate.approved {
			continue
		}
		let := func(repo string) eventlog.Payload { return CheckRunUpdated{Repo: repo, Run: job, Status: CheckQueued} }
		ready := run.gate.since.Add(time.Duration(env.waitTimer) * time.Minute)
		if !at.Before(ready) {
			return let, runDeadline{}
		}
		if timer.step == nil || ready.Before(timer.at) {
			timer = runDeadline{ready, let}
		}
	}
	return nil, timer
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

// reviews says who of a repository may review an environment's jobs: a reviewer it
// lists, or a member of a team it lists, and not who asked for the run where the
// environment prevents self-review.
func (d *Domain) reviews(rs *repoState, env *environment, actor, by string) bool {
	if env.preventSelfReview && fold(actor) == fold(by) {
		return false
	}
	owner, _, _ := strings.Cut(rs.fullName, "/")
	teams := d.org.TeamIDsOf(owner, actor)
	return slices.ContainsFunc(env.reviewers, func(r EnvironmentReviewer) bool {
		if r.User != "" {
			return fold(r.User) == fold(actor)
		}
		id, ok := d.org.TeamID(owner, r.Team)
		return ok && slices.Contains(teams, id)
	})
}

// waitingFor are the jobs of a run's latest attempt that wait for an environment's
// reviewers, by its name.
func (cs *checkState) waitingFor(s *checkSuite, name string) []*checkRun {
	var out []*checkRun
	for i, j := range s.plan {
		run := cs.runs[s.jobs[i+1]]
		if run == nil || run.status != CheckWaiting || run.gate == nil || run.gate.approved || run.gate.rejected || run.attempt != s.attempt {
			continue
		}
		if j.Environment != nil && strings.EqualFold(j.Environment.Name, name) {
			out = append(out, run)
		}
	}
	return out
}

func (p DeploymentsReviewed) check(d *Domain, ev eventlog.Event) error {
	if p.State != ReviewApproved && p.State != ReviewRejected {
		return fmt.Errorf("%w: a review is approved or rejected, not %q", eventlog.ErrInvalid, p.State)
	}
	if len(p.Environments) == 0 {
		return fmt.Errorf("%w: a review names the environments it is of", eventlog.ErrInvalid)
	}
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Read)
	if err != nil {
		return err
	}
	s, err := a.rs.workflowRun(p.Run)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, name := range p.Environments {
		env := a.rs.environment(name)
		switch {
		case env == nil:
			return fmt.Errorf("%w: environment %q in %s", eventlog.ErrReference, name, p.Repo)
		case seen[fold(name)]:
			return fmt.Errorf("%w: environment %q is named twice", eventlog.ErrInvalid, name)
		case len(a.rs.checks().waitingFor(s, name)) == 0:
			return fmt.Errorf("%w: no job of run %d waits for a review of %q", eventlog.ErrInvalid, p.Run, env.name)
		case !d.reviews(a.rs, env, ev.Actor, s.by):
			return fmt.Errorf("%w: %w: %q, of %q", eventlog.ErrNotAllowed, ErrNotReviewer, ev.Actor, env.name)
		}
		seen[fold(name)] = true
	}
	return nil
}

func (p DeploymentsReviewed) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	cs := rs.checks()
	suite := cs.workflowRuns[p.Run]
	s := cs.suite[suite]
	if s == nil {
		return // Check passed, so this does not happen
	}
	for _, name := range p.Environments {
		for _, run := range cs.waitingFor(s, name) {
			run.gate.approved, run.gate.rejected = p.State == ReviewApproved, p.State == ReviewRejected
		}
	}
	d.runChanged(rs, suite, ev.At)
}

// jobPage is the web page of a job of a workflow run, which its deployment's statuses
// have as their log_url (observed).
func jobPage(repo string, run, job int64) string {
	return fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", repo, run, job)
}

// jobPageOf is the page of a job of the repository, nil if it has none such.
func (rs *repoState) jobPageOf(job int64) *string {
	if rs.check == nil || rs.check.runs[job] == nil {
		return nil
	}
	return new(jobPage(rs.fullName, rs.check.suite[rs.check.runs[job].suite].run, job))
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

// deploying is what a workflow run's jobs next need of their deployments, in the plan's
// order: the deployment of a job that was queued and has none, or a status that says how
// the job is: in_progress once it runs, and its end. nil if nothing. A job that was
// skipped, or copied from an attempt before, has none; one that ended without ever
// running has a deployment with no status (believed).
func (cs *checkState) deploying(s *checkSuite) runStep {
	for i, j := range s.plan {
		job := s.jobs[i+1]
		run := cs.runs[job]
		env := j.Environment
		if env == nil || env.NoDeployment || run == nil || run.copied || run.attempt < s.attempt {
			continue
		}
		if run.deployment == 0 {
			if run.status == CheckCompleted {
				continue // skipped, or over before anything was made
			}
			return func(repo string) eventlog.Payload {
				off := false
				return DeploymentCreated{
					Repo: repo, Ref: s.branch, SHA: s.sha, Task: DefaultDeploymentTask, Environment: env.Name, Job: job,
					RequiredContexts: []string{}, AutoMerge: &off, ProductionEnvironment: &off,
				}
			}
		}
		state := run.owed()
		if state == "" || run.deployed == state {
			continue
		}
		deployment := run.deployment
		return func(repo string) eventlog.Payload {
			st := DeploymentStatusCreated{Repo: repo, Deployment: deployment, State: state, Description: new(""), LogURL: new(jobPage(repo, s.run, job))}
			if url := cmp.Or(env.URL, run.environmentURL); url != "" {
				st.EnvironmentURL = new(url)
			}
			return st
		}
	}
	return nil
}

// owed is the state of the status that a job's deployment is next to have, "" for none.
//
// Of a deployment to an environment that had no protection: in_progress once the job
// runs, and its end. Of one that had a protection, as observed: waiting as it is made,
// queued once the job is, then the same; and its end though it never ran, where a
// reviewer refused it or it was cancelled as it waited (believed).
func (r *checkRun) owed() DeploymentStatusState {
	ran := !r.started.IsZero()
	switch {
	case r.gated && r.deployed == "":
		return DeploymentWaiting
	case r.gated && r.deployed == DeploymentWaiting && (r.status == CheckQueued || r.status == CheckInProgress || r.status == CheckCompleted && ran):
		return DeploymentQueued
	case r.status == CheckInProgress:
		return DeploymentInProgress
	case r.status == CheckCompleted && (ran || r.gated):
		return deploymentEnd(r.conclusion)
	}
	return ""
}

// isJobs says that an event is the one the twin makes next of a job's deployment, by who
// it is to be by.
func (d *Domain) isJobs(rs *repoState, job int64, ev eventlog.Event) bool {
	if rs.check == nil || rs.check.runs[job] == nil {
		return false
	}
	s := rs.check.suite[rs.check.runs[job].suite]
	return s != nil && s.next != nil && s.nextBy != "" && fold(s.nextBy) == fold(ev.Actor) && reflect.DeepEqual(s.next(rs.fullName), ev.Payload)
}

// deployed notes a deployment or a status of a job's, and works out what comes next of
// its run.
func (d *Domain) deployed(rs *repoState, job, deployment int64, state DeploymentStatusState, at time.Time) {
	if rs.check == nil || rs.check.runs[job] == nil {
		return
	}
	run := rs.check.runs[job]
	if run.deployment == 0 { // as it is made: whether its environment has a protection then
		env := rs.check.environmentOf(rs.check.suite[run.suite], run.job)
		run.gated = env != nil && env.protected()
	}
	run.deployment, run.deployed = deployment, state
	d.runChanged(rs, run.suite, at)
}

// environmentChanged works out anew what comes next of the repository's runs that have a
// job waiting for an environment, as one was configured or deleted: the job fails with
// its environment (documented), and goes on once what it waited for is no longer asked
// (believed).
func (d *Domain) environmentChanged(rs *repoState, at time.Time) {
	for _, r := range slices.Clone(d.running) {
		if r.rs != rs {
			continue
		}
		s := rs.check.suite[r.suite]
		if rs.check.waits(s) {
			d.runChanged(rs, r.suite, at)
		}
	}
}

// waits says a job of the run waits for its environment.
func (cs *checkState) waits(s *checkSuite) bool {
	for i := range s.plan {
		if run := cs.runs[s.jobs[i+1]]; run != nil && run.status == CheckWaiting {
			return true
		}
	}
	return false
}
