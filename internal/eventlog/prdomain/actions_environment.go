package prdomain

import (
	"cmp"
	"fmt"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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

// checkEnvironments refuses, by name, a run with a job whose environment has a
// protection: reviewers, a wait timer or a policy of refs, which hold a job or refuse it
// in ways that aren't built yet.
func (p Plan) checkEnvironments(rs *repoState) error {
	for _, j := range p {
		if j.Environment == nil || j.When == WhenNever {
			continue
		}
		if env := rs.environment(j.Environment.Name); env != nil && env.protected() {
			return unmodelledEnvironment("job %q deploys to %q, which has a protection: a job that waits for reviewers or a timer, or that its ref refuses, isn't built", j.Name, env.name)
		}
	}
	return nil
}

func (e *environment) protected() bool {
	return e.waitTimer > 0 || len(e.reviewers) > 0 || e.policy != BranchPolicyAll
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
		var state DeploymentStatusState
		switch {
		case run.status == CheckInProgress:
			state = DeploymentInProgress
		case run.status == CheckCompleted && !run.started.IsZero():
			state = deploymentEnd(run.conclusion)
		}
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
	run.deployment, run.deployed = deployment, state
	d.runChanged(rs, run.suite, at)
}
