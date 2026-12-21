package story

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// GitHub Actions as a check source (card 146): a story says what Actions
// did, as Actions' bot, which the twin never does by itself:
//
//	w.Repo("acme/api").Workflow(".github/workflows/ci.yml", "CI").
//		Run(sha, "pull_request").Job("build").Succeeds()
//
// A run is a workflow run (an Actions check suite), and each of its jobs a
// check run in it, with steps.

// WorkflowRef is a repository's workflow, by its file and name.
type WorkflowRef struct {
	repo       *RepoRef
	path, name string
}

// Workflow refers to a workflow of the repository.
func (r *RepoRef) Workflow(path, name string) *WorkflowRef {
	return &WorkflowRef{repo: r, path: path, name: name}
}

// WorkflowRunRef is a workflow run: GitHub Actions' check suite.
type WorkflowRunRef struct {
	wf    *WorkflowRef
	run   prdomain.WorkflowRun
	sha   string
	suite int64
}

// Run has the workflow run on a commit for an event, with the next run
// number and the title GitHub would show without a run-name
// (prdomain.DefaultDisplayTitle).
func (wf *WorkflowRef) Run(sha, event string) *WorkflowRunRef {
	pd, ok := wf.repo.w.replayed("run " + wf.path + " of " + wf.repo.name + " in")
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
	pd, ok := wf.repo.w.replayed("run " + wf.path + " of " + wf.repo.name + " in")
	if !ok {
		return &WorkflowRunRef{wf: wf}
	}
	run := prdomain.WorkflowRun{
		Path: wf.path, Name: wf.name, Event: event, RunNumber: pd.NextRunNumber(wf.repo.name, wf.path),
		RunAttempt: 1, DisplayTitle: title,
	}
	return wf.attempt(sha, run)
}

func (wf *WorkflowRef) attempt(sha string, run prdomain.WorkflowRun) *WorkflowRunRef {
	ev := wf.repo.w.emitEvent(orgdomain.ActionsBot, prdomain.CheckSuiteCreated{Repo: wf.repo.name, HeadSHA: sha, WorkflowRun: &run})
	ref := &WorkflowRunRef{wf: wf, run: run, sha: sha}
	if ev.Seq != 0 {
		ref.suite = ids.Child(ev.Seq, 1)
	}
	return ref
}

// SuiteID is the run's check suite's database ID, 0 if it wasn't made.
func (r *WorkflowRunRef) SuiteID() int64 { return r.suite }

// JobRef is a job of a workflow run: GitHub Actions' check run.
// Its steps, if any, are named before the first lifecycle step; Starts
// runs the first, Succeeds completes them all successfully, and Fails
// fails the last after the others succeed.
type JobRef struct {
	run   *WorkflowRunRef
	name  string
	steps []string
	id    int64
	// last is the steps as last reported, whose start times later reports
	// keep.
	last []prdomain.CheckStep
}

// Job starts telling a job of the run.
func (r *WorkflowRunRef) Job(name string) *JobRef { return &JobRef{run: r, name: name} }

// Steps names the job's steps.
func (j *JobRef) Steps(names ...string) *JobRef {
	if j.id != 0 {
		j.run.wf.repo.w.failf("Job.Steps must come before the job reports")
		return j
	}
	j.steps = names
	return j
}

// ID is the job's check run's database ID, 0 until it is created.
func (j *JobRef) ID() int64 { return j.id }

// stepsAt are the job's steps with the last one in state, the ones before
// it succeeded and the ones after queued, at the cursor: a step keeps the
// start time an earlier report gave it.
func (j *JobRef) stepsAt(state prdomain.CheckStatus, conclusion prdomain.CheckConclusion, last int) []prdomain.CheckStep {
	at := j.run.wf.repo.w.cursor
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

// report creates the job, or updates it, with a status, a conclusion and
// its steps. Settle first so the steps use the time of this report, not
// that of a held-back creation.
func (j *JobRef) report(status prdomain.CheckStatus, conclusion prdomain.CheckConclusion, last int) *JobRef {
	w := j.run.wf.repo.w
	w.settle()
	if !w.ok() {
		return j
	}
	steps := j.stepsAt(status, conclusion, last)
	if j.id == 0 {
		ev := w.emitEvent(orgdomain.ActionsBot, prdomain.CheckRunCreated{
			Repo: j.run.wf.repo.name, HeadSHA: j.run.sha, Name: j.name, Status: status, Conclusion: conclusion,
			CheckSuite: j.run.suite, Steps: steps,
		})
		j.id = ev.Seq
		return j
	}
	w.emit(orgdomain.ActionsBot, prdomain.CheckRunUpdated{
		Repo: j.run.wf.repo.name, Run: j.id, Status: status, Conclusion: conclusion, Steps: steps,
	})
	return j
}

// Queues creates the job queued, its steps queued.
func (j *JobRef) Queues() *JobRef {
	return j.report(prdomain.CheckQueued, "", -1)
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
