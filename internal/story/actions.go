package story

import (
	"cmp"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// GitHub Actions (docs/actions.md): a commit with a workflow file starts its runs by itself
// (Started). Of a file the story hasn't, it says that a workflow ran, with the jobs its file
// plans. Either way it plays the runner. The twin queues and skips the jobs:
//
//	ci := w.Repo("acme/api").Workflow(".github/workflows/ci.yml", "CI").Plans("build", "lint")
//	run := ci.Run(sha, "pull_request")
//	run.Job("build").Steps("compile").Starts().Succeeds()
//	run.Job("lint").Log("2 issues\n").Fails()
//
// A run is a workflow run (an Actions check suite), and each of its jobs a check
// run in it, with steps.

// The runner a story's jobs are on, and what they ask for, unless told
// otherwise: made up, after GitHub's own.
const (
	runnerLabel = "ubuntu-latest"
	runnerGroup = "GitHub Actions"
)

// WorkflowRef is a repository's workflow, by its file and name, with the jobs its
// next run plans.
type WorkflowRef struct {
	repo       *RepoRef
	path, name string
	actor      string
	branch     string
	group      *prdomain.Concurrency
	plan       prdomain.Plan
}

// Workflow refers to a workflow of the repository. Its runs are triggered by the
// repository handle's actor.
func (r *RepoRef) Workflow(path, name string) *WorkflowRef {
	return &WorkflowRef{repo: r, path: path, name: name, actor: r.actor}
}

// By sets who triggers its runs from now on.
func (wf *WorkflowRef) By(actor string) *WorkflowRef {
	wf.actor = actor
	return wf
}

// On sets the branch or tag its runs are for from now on. Without it, a run is
// for the branch whose tip its commit is.
func (wf *WorkflowRef) On(branch string) *WorkflowRef {
	wf.branch = branch
	return wf
}

// In sets the concurrency group its runs come into from now on.
func (wf *WorkflowRef) In(group prdomain.Concurrency) *WorkflowRef {
	wf.group = &group
	return wf
}

// Plans sets the jobs of its runs from now on: each on ubuntu-latest, needing
// nothing, its key its name.
func (wf *WorkflowRef) Plans(names ...string) *WorkflowRef {
	wf.plan = nil
	for _, name := range names {
		wf.plan = append(wf.plan, prdomain.PlannedJob{Key: name, Name: name, Labels: []string{runnerLabel}})
	}
	return wf
}

// PlansJobs is Plans with all there is to say of each job. A job without a name
// has its key's, and one without labels is on ubuntu-latest.
func (wf *WorkflowRef) PlansJobs(jobs ...prdomain.PlannedJob) *WorkflowRef {
	wf.plan = slices.Clone(jobs)
	for i, j := range wf.plan {
		wf.plan[i].Name = cmp.Or(j.Name, j.Key)
		if j.Labels == nil {
			wf.plan[i].Labels = []string{runnerLabel}
		}
	}
	return wf
}

// WorkflowRunRef is a workflow run: GitHub Actions' check suite.
type WorkflowRunRef struct {
	wf    *WorkflowRef
	suite int64
}

// Run has the workflow run on a commit for an event, with the title GitHub would
// show without a run-name (prdomain.DefaultDisplayTitle).
func (wf *WorkflowRef) Run(sha, event string) *WorkflowRunRef {
	pd, ok := wf.repo.w.domain("run " + wf.path + " of " + wf.repo.name + " in")
	if !ok {
		return &WorkflowRunRef{wf: wf}
	}
	title, ok := pd.DefaultDisplayTitle(wf.repo.name, sha, event)
	if !ok {
		wf.repo.w.failf("Workflow.Run: no display title for %s on %s of %s: use RunTitled", event, sha, wf.repo.name)
		return &WorkflowRunRef{wf: wf}
	}
	return wf.RunTitled(sha, event, title)
}

// RunTitled has the workflow run on a commit for an event, shown with a
// title (its run-name).
func (wf *WorkflowRef) RunTitled(sha, event, title string) *WorkflowRunRef {
	pd, ok := wf.repo.w.domain("run " + wf.path + " of " + wf.repo.name + " in")
	if !ok {
		return &WorkflowRunRef{wf: wf}
	}
	branch := wf.branch
	if branch == "" {
		if branch, ok = pd.BranchAt(wf.repo.name, sha); !ok {
			wf.repo.w.failf("Workflow.Run: %s is the tip of no branch of %s, or of several: say which with On", sha, wf.repo.name)
			return &WorkflowRunRef{wf: wf}
		}
	}
	ev := wf.repo.w.emitEvent(wf.actor, prdomain.WorkflowRunRequested{
		Repo: wf.repo.name, Path: wf.path, Name: wf.name, Event: event, SHA: sha, Branch: branch, Title: title, Concurrency: wf.group, Jobs: wf.plan,
	})
	ref := &WorkflowRunRef{wf: wf}
	if ev.Seq != 0 {
		ref.suite = ids.Child(ev.Seq, 1)
	}
	return ref
}

// Started is the run that the twin started of the workflow by itself, from its file at a
// commit, for an event: the latest of them. The story fails if there is none.
func (wf *WorkflowRef) Started(sha, event string) *WorkflowRunRef {
	ref := &WorkflowRunRef{wf: wf}
	pd, ok := wf.repo.w.domain("run " + wf.path + " of " + wf.repo.name + " in")
	if !ok {
		return ref
	}
	run, ok := pd.StartedRun(wf.repo.name, wf.path, event, sha)
	if !ok {
		wf.repo.w.failf("Workflow.Started: the twin started no run of %s for %s on %s of %s: %v", wf.path, event, sha, wf.repo.name, pd.NotStarted(wf.repo.name))
		return ref
	}
	ref.suite = run - 1 // both are children of one event
	return ref
}

// Dispatch has the workflow's actor run it by hand on a branch or a tag, by its full name,
// with the inputs given (prdomain.WorkflowDispatched), and is the run that the twin starts.
func (wf *WorkflowRef) Dispatch(ref string, inputs map[string]string) *WorkflowRunRef {
	out := &WorkflowRunRef{wf: wf}
	ev := wf.repo.w.emitEvent(wf.actor, prdomain.WorkflowDispatched{Repo: wf.repo.name, Path: wf.path, Ref: ref, Inputs: inputs, ReturnRunDetails: true})
	if ev.Seq != 0 {
		out.suite = ids.Child(ev.Seq+1, 1) // the next event is the run's
	}
	return out
}

// StartsRuns turns the runs that the twin starts by itself from the repository's workflow
// files off, or on (orgdomain.WorkflowRunsSet).
func (r *RepoRef) StartsRuns(on bool) *RepoRef {
	r.w.settle()
	r.w.emit(orgdomain.HarnessActor, orgdomain.WorkflowRunsSet{Repo: r.name, Start: on})
	return r
}

// SuiteID is the run's check suite's database ID, 0 if it wasn't made.
func (r *WorkflowRunRef) SuiteID() int64 { return r.suite }

// ID is the run's database ID, 0 if it wasn't made.
func (r *WorkflowRunRef) ID() int64 {
	if r.suite == 0 {
		return 0
	}
	return r.suite + 1 // both are children of one event (prdomain.WorkflowRunRequested)
}

// Cancel has someone cancel the run: its queued jobs end, but for one that runs
// always(), and a running one once its runner says so.
func (r *WorkflowRunRef) Cancel(by string) *WorkflowRunRef { return r.stop(by, false) }

// ForceCancel has someone cancel the run and every job of it.
func (r *WorkflowRunRef) ForceCancel(by string) *WorkflowRunRef { return r.stop(by, true) }

func (r *WorkflowRunRef) stop(by string, force bool) *WorkflowRunRef {
	r.wf.repo.w.emit(by, prdomain.WorkflowRunCancelRequested{Repo: r.wf.repo.name, Run: r.ID(), Force: force})
	return r
}

// Review has a reviewer approve or reject the jobs of the run that wait for the environments
// named (prdomain.DeploymentsReviewed).
func (r *WorkflowRunRef) Review(by, state, comment string, environments ...string) *WorkflowRunRef {
	w := r.wf.repo.w
	w.settle()
	w.emit(by, prdomain.DeploymentsReviewed{Repo: r.wf.repo.name, Run: r.ID(), Environments: environments, State: state, Comment: comment})
	return r
}

// After lets time pass before what the story tells next of the run, for a wait timer.
func (r *WorkflowRunRef) After(d time.Duration) *WorkflowRunRef {
	r.wf.repo.w.Wait(d)
	return r
}

// Rerun has someone run the run again, all its jobs; RerunFailed those that failed and what
// needs them; and RerunJob one, by its name, and what needs it. Job is then of the new
// attempt.
func (r *WorkflowRunRef) Rerun(by string) *WorkflowRunRef {
	return r.rerun(by, prdomain.WorkflowRunRerequested{})
}

// RerunFailed is Rerun of the jobs that failed.
func (r *WorkflowRunRef) RerunFailed(by string) *WorkflowRunRef {
	return r.rerun(by, prdomain.WorkflowRunRerequested{Failed: true})
}

// RerunJob is Rerun of one job.
func (r *WorkflowRunRef) RerunJob(by, name string) *WorkflowRunRef {
	return r.rerun(by, prdomain.WorkflowRunRerequested{Job: r.Job(name).ID()})
}

func (r *WorkflowRunRef) rerun(by string, p prdomain.WorkflowRunRerequested) *WorkflowRunRef {
	p.Repo, p.Run = r.wf.repo.name, r.ID()
	r.wf.repo.w.emit(by, p)
	return r
}

// Delete has someone delete the run, which is over.
func (r *WorkflowRunRef) Delete(by string) {
	r.wf.repo.w.emit(by, prdomain.WorkflowRunDeleted{Repo: r.wf.repo.name, Run: r.ID()})
}

// DeleteLogs has someone delete the logs of the run, which is over.
func (r *WorkflowRunRef) DeleteLogs(by string) {
	r.wf.repo.w.emit(by, prdomain.WorkflowRunLogsDeleted{Repo: r.wf.repo.name, Run: r.ID()})
}

// DeleteArtifact has someone delete an artifact of the run, the newest of its name.
func (r *WorkflowRunRef) DeleteArtifact(by, name string) *WorkflowRunRef {
	w := r.wf.repo.w
	pd, ok := w.domain("artifact " + name + " of " + r.wf.path + " in")
	if !ok {
		return r
	}
	id, ok := pd.WorkflowArtifact(r.wf.repo.name, r.suite, name)
	if !ok {
		w.failf("DeleteArtifact: the run of %s has left no %q", r.wf.path, name)
		return r
	}
	w.emit(by, prdomain.WorkflowArtifactDeleted{Repo: r.wf.repo.name, Artifact: id})
	return r
}

// Disable has someone turn the workflow off, so that nothing triggers it, and Enable on.
func (wf *WorkflowRef) Disable(by string) *WorkflowRef {
	wf.repo.w.emit(by, prdomain.WorkflowDisabled{Repo: wf.repo.name, Path: wf.path})
	return wf
}

// Enable is Disable undone.
func (wf *WorkflowRef) Enable(by string) *WorkflowRef {
	wf.repo.w.emit(by, prdomain.WorkflowEnabled{Repo: wf.repo.name, Path: wf.path})
	return wf
}

// JobRef is a job of a workflow run, GitHub Actions' check run, and the runner
// it is on.
// Its steps, if any, are named before the first lifecycle step; Starts
// runs the first, Succeeds completes them all successfully, and Fails
// fails the last after the others succeed.
type JobRef struct {
	run     *WorkflowRunRef
	name    string
	steps   []string
	outputs map[string]string
	started bool
	// logs are what each step wrote, and log the whole job, for a runner that tells
	// one of them as the job ends. Neither is told if it is nil.
	logs []string
	log  *string
	// artifacts are what it leaves as it ends.
	artifacts []prdomain.JobArtifact
	// environmentURL is what its environment's url came to, told as it ends.
	environmentURL *string
	// last is the steps as last reported, whose start times later reports
	// keep.
	last []prdomain.CheckStep
}

// Job is a job of the run's latest attempt, by its name.
func (r *WorkflowRunRef) Job(name string) *JobRef { return &JobRef{run: r, name: name} }

// Steps names the job's steps.
func (j *JobRef) Steps(names ...string) *JobRef {
	if j.started {
		j.run.wf.repo.w.failf("Job.Steps must come before the job reports")
		return j
	}
	j.steps = names
	return j
}

// EnvironmentURL is what the url of the job's environment came to, where the file's is an
// expression, told as it ends.
func (j *JobRef) EnvironmentURL(u string) *JobRef {
	j.environmentURL = &u
	return j
}

// Outputs are what the job sets for those that need it, told as it ends: the values of its
// outputs in the file, by their names. Outputs(nil) says that it sets none.
func (j *JobRef) Outputs(values map[string]string) *JobRef {
	j.outputs = map[string]string{}
	maps.Copy(j.outputs, values)
	return j
}

// Logs says what each of the job's steps wrote, in their order, told as the job ends. A
// line without the runner's time in front gets its step's as it is read
// (docs/actions.md#logs).
func (j *JobRef) Logs(texts ...string) *JobRef {
	if len(texts) != len(j.steps) {
		j.run.wf.repo.w.failf("Job.Logs has %d texts, for a job of %d steps", len(texts), len(j.steps))
		return j
	}
	j.logs = texts
	return j
}

// Log says what the job wrote, for a runner that doesn't tell its steps apart.
func (j *JobRef) Log(text string) *JobRef {
	j.log = &text
	return j
}

// Artifacts says what the job leaves, told as it ends (docs/actions.md#artifacts), such as a
// test report: prdomain.JobArtifact{Name: "junit", Files: map[string]string{"junit.xml": …}}.
func (j *JobRef) Artifacts(left ...prdomain.JobArtifact) *JobRef {
	j.artifacts = append(j.artifacts, left...)
	return j
}

// ID is the job's check run's database ID. The story fails if GitHub hasn't
// queued or skipped the job.
func (j *JobRef) ID() int64 {
	w := j.run.wf.repo.w
	pd, ok := w.domain("job " + j.name + " of " + j.run.wf.path + " in")
	if !ok {
		return 0
	}
	id, ok := pd.WorkflowJob(j.run.wf.repo.name, j.run.suite, j.name)
	if !ok {
		w.failf("Job: %s of %s isn't in the plan, or needs a job that isn't over", j.name, j.run.wf.path)
	}
	return id
}

// stepsAt are the job's steps with the last one in state, the ones before
// it succeeded and the ones after queued, at the cursor: a step keeps the
// start time an earlier report gave it.
func (j *JobRef) stepsAt(state prdomain.CheckStatus, conclusion prdomain.CheckConclusion, last int) []prdomain.CheckStep {
	at := j.run.wf.repo.w.line.Now()
	out := make([]prdomain.CheckStep, len(j.steps))
	for i, name := range j.steps {
		s := prdomain.CheckStep{Name: name, Number: i + 1, Status: prdomain.CheckQueued}
		switch {
		case i < last:
			s.Status, s.Conclusion, s.StartedAt, s.CompletedAt = prdomain.CheckCompleted, prdomain.ConclusionSuccess, &at, &at
		case i == last:
			s.Status, s.Conclusion, s.StartedAt = state, conclusion, &at
			if conclusion != "" {
				s.CompletedAt = &at
			}
		}
		if i < len(j.last) && j.last[i].StartedAt != nil && s.StartedAt != nil {
			s.StartedAt = j.last[i].StartedAt
		}
		out[i] = s
	}
	j.last = out
	return out
}

// report updates the job with a status, a conclusion and its steps, and says
// which runner it is on when that starts it. Settle first so the steps use the
// time of this report, not that of a held-back creation.
func (j *JobRef) report(status prdomain.CheckStatus, conclusion prdomain.CheckConclusion, last int) *JobRef {
	w := j.run.wf.repo.w
	w.settle()
	id := j.ID()
	if !w.ok() {
		return j
	}
	up := prdomain.CheckRunUpdated{
		Repo: j.run.wf.repo.name, Run: id, Status: status, Conclusion: conclusion, Steps: j.stepsAt(status, conclusion, last),
	}
	if conclusion != "" {
		up.Outputs, up.Artifacts, up.EnvironmentURL = j.outputs, j.artifacts, j.environmentURL
	}
	if !j.started {
		up.Runner = &prdomain.JobRunner{ID: 1, Name: runnerGroup + " 1", GroupName: runnerGroup}
		j.started = true
	}
	if conclusion != "" {
		if j.log != nil {
			text := blob.Text(*j.log)
			up.Log = &text
		}
		up.Steps = slices.Clone(up.Steps) // not those that a later report starts from
		for i, log := range j.logs {
			text := blob.Text(log)
			up.Steps[i].Log = &text
		}
	}
	w.emit(orgdomain.ActionsBot, up)
	return j
}

// Starts has the job in progress, at its first step.
func (j *JobRef) Starts() *JobRef {
	return j.report(prdomain.CheckInProgress, "", 0)
}

// Succeeds completes the job and every step successfully.
func (j *JobRef) Succeeds() *JobRef {
	return j.report(prdomain.CheckCompleted, prdomain.ConclusionSuccess, len(j.steps)-1)
}

// Fails completes the job as failed, at its last step.
func (j *JobRef) Fails() *JobRef {
	return j.report(prdomain.CheckCompleted, prdomain.ConclusionFailure, len(j.steps)-1)
}

// Completes completes the job with a conclusion, its steps succeeded but
// the last, which takes the conclusion.
func (j *JobRef) Completes(conclusion prdomain.CheckConclusion) *JobRef {
	return j.report(prdomain.CheckCompleted, conclusion, len(j.steps)-1)
}

// Token gives the job its token, GITHUB_TOKEN, once it has started
// (prdomain.JobTokenIssued), with this string.
func (j *JobRef) Token(token string) *JobRef {
	if id := j.ID(); id != 0 {
		w := j.run.wf.repo.w
		w.emit(orgdomain.ActionsBot, prdomain.JobTokenIssued{Repo: j.run.wf.repo.name, Job: id, Token: token})
	}
	return j
}

// Does has the job cause an event with its token (Token), as github-actions[bot].
func (j *JobRef) Does(p eventlog.Payload) *JobRef {
	if id := j.ID(); id != 0 {
		j.run.wf.repo.w.line.AppendDraft(eventlog.Draft{Actor: orgdomain.ActionsBot, Job: id, Payload: p})
	}
	return j
}
