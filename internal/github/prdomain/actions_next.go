package prdomain

import (
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// What GitHub Actions does of a workflow run by itself, at once and with time (docs/actions.md,
// "Derived state" and "What the clock does"): it says how the deployments of its jobs stand
// (actions_environment.go), copies the jobs that a new attempt doesn't run again, ends those that
// are to stop, lets those whose turn has come, and queues, skips or cancels those whose needs are
// over. A pure function of the run as it is, RunNow, which whoever has the state reads out of it
// (prdb's run_steps.go).

// RunNow is a workflow run in its latest attempt.
type RunNow struct {
	At         time.Time // now
	Repo       string
	Suite, Run int64
	SHA, Ref   string // Ref is a branch's or a tag's short name
	Plan       Plan
	Attempt    int
	// Asked is when the attempt was asked for, By who did, and Stop whether it was asked to stop.
	Asked time.Time
	By    string
	Stop  Stop
	// Waits is that its concurrency group is taken, or was when it was asked to stop, and
	// Evicted that what came into the group is to end it.
	Waits, Evicted bool
	// Jobs are those that exist, by their place in the plan, from 1: until one that isn't run
	// again has been copied, the last attempt's.
	Jobs map[int]JobNow
	// Holds are what holds the concurrency groups of its jobs that something is in, by their
	// names, case-folded.
	Holds map[string]GroupMember
	// Environments are those that its jobs deploy to, by their names, case-folded, without one
	// that the repository hasn't got yet.
	Environments map[string]EnvironmentNow
}

// JobNow is a job of a workflow run.
type JobNow struct {
	SuiteRun

	ID      int64
	Attempt int
	// Queued is when it was, after it was pending perhaps, Began when a runner took it, and Told
	// when it was told to stop: zero for one that hasn't been.
	Queued, Began, Told time.Time
	// Entered is that it is in its concurrency group, and Evicted that another there is to end it.
	Entered, Evicted bool
	JobGate
	JobDeployment
}

// jobs are the jobs as the plan asks of them. One that isn't run again and still has to be
// copied counts as if it had been.
func (r RunNow) jobs() RunJobs {
	out := make(RunJobs, len(r.Jobs))
	for place, j := range r.Jobs {
		run := j.SuiteRun
		run.Copied = run.Copied || j.Attempt < r.Attempt
		out[place] = run
	}
	return out
}

// Over says that the run has completed, and that nothing is left to say of its deployments.
func (r RunNow) Over() bool { return r.completed() && r.deploying() == nil }

// State is the run's status and conclusion (Plan.State).
func (r RunNow) State() (CheckStatus, CheckConclusion) {
	return r.Plan.State(r.jobs(), r.Stop, r.Waits)
}

func (r RunNow) completed() bool {
	status, _ := r.State()
	return status == CheckCompleted
}

// stopping is how the run stops: one that never had its group's turn runs nothing any more,
// whatever its jobs' if: says (believed).
func (r RunNow) stopping() Stop {
	if r.Waits && r.Stop != StopNone {
		return StopForced
	}
	return r.Stop
}

// Stops are the places of the jobs that are to end: those that a stop, or a failure in their
// matrix, ends (Plan.Stops), and one that another in its concurrency group took the place of.
func (r RunNow) Stops() []int {
	stops := r.Plan.Stops(r.jobs(), r.stopping())
	for i := range r.Plan {
		if j, ok := r.Jobs[i+1]; ok && j.Evicted && j.Status != CheckCompleted && !slices.Contains(stops, i+1) {
			stops = append(stops, i+1)
		}
	}
	return stops
}

// Next is what GitHub Actions does of the run now, by whom. ok is false for nothing.
func (r RunNow) Next() (next write.Draft, ok bool) {
	next = write.Draft{Actor: r.By, Payload: r.deploying()}
	if next.Payload == nil {
		next = write.Draft{Actor: orgdomain.ActionsBot, Payload: r.stepping()}
	}
	return next, next.Payload != nil
}

// stepping is what it does next of the run's jobs, nil for nothing.
func (r RunNow) stepping() write.Payload {
	if r.completed() {
		return nil
	}
	for i := range r.Plan { // before anything of the new attempt's own (twin)
		if j, ok := r.Jobs[i+1]; ok && j.Attempt < r.Attempt {
			return CheckRunCreated{
				Repo: r.Repo, HeadSHA: r.SHA, Name: r.nameOf(i + 1), Status: CheckCompleted, Conclusion: j.Conclusion, CheckSuite: r.Suite, Job: i + 1, CopyOf: j.ID,
			}
		}
	}
	if r.Evicted && r.Stop == StopNone {
		return WorkflowRunCancelRequested{Repo: r.Repo, Run: r.Run}
	}
	for _, place := range r.Stops() {
		if j := r.Jobs[place]; j.Status == CheckQueued || j.Status == CheckPending || j.Status == CheckWaiting || r.stopping() == StopForced {
			return r.ending(place)
		}
	}
	if past, _ := r.passing(); past != nil {
		return past
	}
	if let := r.letting(); let != nil {
		return let
	}
	if place, conclusion, ok := r.Plan.Next(r.jobs(), r.stopping(), r.Waits); ok {
		return r.making(place, conclusion)
	}
	return nil
}

// Due is what time alone brings on of the run next, if nothing is reported first, and when. ok
// is false for one that is over.
func (r RunNow) Due() (at time.Time, p write.Payload, ok bool) {
	if r.Over() {
		return at, nil, false
	}
	at, p = r.Asked.Add(WorkflowRunTimeout), WorkflowRunCancelRequested{Repo: r.Repo, Run: r.Run, Force: true}
	if past, wait := r.passing(); past != nil {
		at, p = r.At, past
	} else if wait.place != 0 && wait.over.Before(at) {
		at, p = wait.over, r.letGo(wait.place)
	}
	for i, planned := range r.Plan {
		if when, ends := r.Jobs[i+1].ends(planned); ends && when.Before(at) {
			at, p = when, r.ending(i+1)
		}
	}
	return at, p, true
}

func (r RunNow) ending(place int) write.Payload {
	return CheckRunUpdated{Repo: r.Repo, Run: r.Jobs[place].ID, Conclusion: ConclusionCancelled}
}

// nameOf is the name of the check run of a job that is there.
func (r RunNow) nameOf(place int) string {
	if r.Jobs[place].Unexpanded {
		return r.Plan.unexpandedName(place)
	}
	return r.Plan[place-1].Name
}

// making is the check run made for the job at a place of the plan.
func (r RunNow) making(place int, conclusion CheckConclusion) write.Payload {
	run := CheckRunCreated{Repo: r.Repo, HeadSHA: r.SHA, Name: r.Plan[place-1].Name, CheckSuite: r.Suite, Job: place}
	if conclusion == "" {
		run.Status, run.Concurrency = r.queueing(place)
		if run.Status != CheckPending && !r.mayDeploy(place) {
			// Its ref may not deploy to its environment: it fails as it is made, in no group.
			run.Status, run.Conclusion, run.Concurrency = CheckCompleted, ConclusionFailure, ""
		}
		return run
	}
	run.Status, run.Conclusion = CheckCompleted, conclusion
	if r.Plan.Unexpanded(r.jobs(), place) {
		run.Name = r.Plan.unexpandedName(place)
	}
	return run
}

// queueing is the status that a job gets whose needs are over and that isn't skipped, and the
// group it comes into with it, "" for none. It is pending while its run is, while as many jobs
// of its matrix as may run at once do (max-parallel), and while its own group is taken.
func (r RunNow) queueing(place int) (CheckStatus, string) {
	name := groupName(r.Plan[place-1].Concurrency)
	if r.Waits || !r.hasSlot(place) {
		return CheckPending, ""
	}
	if _, taken := r.Holds[fold(name)]; name != "" && taken {
		return CheckPending, name
	}
	return r.gated(place), name
}

// hasSlot says that fewer of a matrix's jobs than may run at once have been let. One that waits
// for its group counts (twin).
func (r RunNow) hasSlot(place int) bool {
	planned := r.Plan[place-1]
	if planned.MaxParallel == 0 {
		return true
	}
	let := 0
	for i, other := range r.Plan {
		j, there := r.Jobs[i+1]
		if other.Key == planned.Key && there && j.Status != CheckCompleted && (j.Status != CheckPending || j.Entered) {
			let++
		}
	}
	return let < planned.MaxParallel
}

// letting is what a pending job's turn brings: it is queued, or comes into its own group and
// waits there. The plan's first is let first (twin). nil if none's has come.
func (r RunNow) letting() write.Payload {
	for i, planned := range r.Plan {
		j, there := r.Jobs[i+1]
		if !there || j.Status != CheckPending {
			continue
		}
		let := CheckRunUpdated{Repo: r.Repo, Run: j.ID}
		switch {
		case j.Entered && r.Holds[fold(groupName(planned.Concurrency))] == GroupMember{Suite: r.Suite, Job: j.ID}:
			let.Status = r.gated(i + 1)
		case !j.Entered && !r.Waits && r.hasSlot(i+1):
			let.Status, let.Concurrency = r.queueing(i + 1)
		default:
			continue
		}
		if let.Status != CheckPending && !r.mayDeploy(i+1) {
			return CheckRunUpdated{Repo: r.Repo, Run: j.ID, Conclusion: ConclusionFailure}
		}
		return let
	}
	return nil
}

// ends is when time ends a job, if it does. All three cancel it: of a
// job that runs too long one page says it is cancelled and another that it "is
// terminated and fails", and of one that waits too long the same two disagree
// (docs/actions.md, open question A14).
//
// A pending one isn't in a queue yet: only its run's time ends it (believed; "time spent on
// waiting" is in the run's 35 days).
func (j JobNow) ends(planned PlannedJob) (at time.Time, ok bool) {
	switch j.Status { //nolint:exhaustive // nothing ends one that isn't there, or is over
	case CheckQueued:
		return j.Queued.Add(SelfHostedQueueTimeout), !planned.hosted()
	case CheckInProgress:
		at = j.Began.Add(planned.timeout())
		if told := j.Told.Add(CancelTimeout); !j.Told.IsZero() && told.Before(at) {
			at = told
		}
		return at, true
	}
	return at, false
}
