package prdomain

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What time does to a workflow run nobody reports on (card 308,
// docs/actions.md#what-the-clock-does): each limit is a deadline of the log's
// (docs/event-log.md#a-deadline), so what it brings on is an event, at its own second
// however far the clock was moved. The limits are GitHub's, read from "Actions limits",
// "Workflow syntax" and "Workflow cancellation" on 2026-12-27.
const (
	// CancelTimeout is how long a runner has to end a job it was told to stop: "After
	// the 5 minute cancellation timeout period, the server will forcibly terminate".
	CancelTimeout = 5 * time.Minute
	// SelfHostedQueueTimeout is how long a job waits for a self-hosted runner: it is
	// then "automatically cancelled". There is no such limit for a hosted one, which
	// waits until its run ends.
	SelfHostedQueueTimeout = 24 * time.Hour
	// DefaultJobTimeout is how long a job runs that doesn't say timeout-minutes, on any
	// runner ("Default: 360").
	DefaultJobTimeout = 360 * time.Minute
	// HostedJobTimeout and SelfHostedJobTimeout are how long one runs at most, whatever
	// it says.
	HostedJobTimeout     = 6 * time.Hour
	SelfHostedJobTimeout = 5 * 24 * time.Hour
	// WorkflowRunTimeout is how long a run takes at most, its waiting too: it is then
	// "cancelled".
	WorkflowRunTimeout = 35 * 24 * time.Hour
	// WorkflowRerunWithin is how long after its request a run can be run again: "up to 30
	// days after its initial run".
	WorkflowRerunWithin = 30 * 24 * time.Hour
	// MaxReruns is how often: "a maximum of 50 times", of a part of its jobs too.
	MaxReruns = 50
)

// hosted says a job asks for a runner of GitHub's: one of its labels is of the shape of
// theirs (ubuntu-latest, windows-2025, macos-26-large) and none says self-hosted. A
// larger runner has the label its organisation chose, and can't be told from a
// self-hosted one's unless it is of that shape too (twin).
func (j PlannedJob) hosted() bool {
	theirs := func(label string) bool {
		system, version, _ := strings.Cut(strings.ToLower(label), "-")
		return version != "" && slices.Contains([]string{"ubuntu", "windows", "macos"}, system)
	}
	own := func(label string) bool { return strings.EqualFold(label, "self-hosted") }
	return slices.ContainsFunc(j.Labels, theirs) && !slices.ContainsFunc(j.Labels, own)
}

// timeout is how long the job runs before GitHub ends it: its timeout-minutes, "when
// the timeout exceeds the job execution time limit for the runner" that limit instead.
func (j PlannedJob) timeout() time.Duration {
	most := SelfHostedJobTimeout
	if j.hosted() {
		most = HostedJobTimeout
	}
	// In minutes, as a number of them can be too large for a Duration.
	return time.Duration(min(int(most/time.Minute), cmp.Or(j.TimeoutMinutes, int(DefaultJobTimeout/time.Minute)))) * time.Minute
}

// runStep is something GitHub does by itself to a workflow run: made for the name its
// repository has by then.
type runStep func(repo string) eventlog.Payload

// runDeadline is what a workflow run's time brings on, and when.
type runDeadline struct {
	at   time.Time
	step runStep
}

// runChanged works out what comes next of a workflow run by itself, at once (next) and
// with time (due), after an event at a moment changed it: Follow and Wake only read it.
// It says whether the run is over.
//
// What a job's deployment needs comes before all else, and before the run is over: a
// status follows the report it is of at once (actions_environment.go).
func (cs *checkState) runChanged(id int64, at time.Time) (over bool) {
	s := cs.suite[id]
	over = cs.runSteps(id, at)
	step := cs.deploying(s)
	if step == nil {
		return over
	}
	s.next, s.nextBy = step, s.by
	if s.due.step == nil {
		s.due = runDeadline{s.requested.Add(WorkflowRunTimeout), func(repo string) eventlog.Payload {
			return WorkflowRunCancelRequested{Repo: repo, Run: s.run, Force: true}
		}}
	}
	return false
}

// stops are the places of the run's jobs that are to end: what its stop ends, and a job
// that another superseded.
func (cs *checkState) stops(s *checkSuite, jobs RunJobs, stop Stop) []int {
	stops := s.plan.Stops(jobs, stop)
	for i := range s.plan {
		run := cs.runs[s.jobs[i+1]]
		if run != nil && run.superseded && run.status != CheckCompleted && !slices.Contains(stops, i+1) {
			stops = append(stops, i+1)
		}
	}
	return stops
}

// runSteps is runChanged for the run's own jobs.
func (cs *checkState) runSteps(id int64, at time.Time) (over bool) {
	s := cs.suite[id]
	jobs := cs.jobs(s)
	s.next, s.nextBy, s.due = nil, "", runDeadline{}
	if status, _ := s.state(jobs); status == CheckCompleted {
		return true
	}
	for i := range s.plan { // before anything of the new attempt's own (twin)
		if run := s.jobs[i+1]; run != 0 && cs.runs[run].attempt < s.attempt {
			s.next = s.copying(id, run, cs.runs[run])
			break
		}
	}
	end := func(place int) runStep {
		run := s.jobs[place]
		return func(repo string) eventlog.Payload {
			return CheckRunUpdated{Repo: repo, Run: run, Conclusion: ConclusionCancelled}
		}
	}
	if s.next == nil && s.superseded && s.stop == StopNone {
		s.next = func(repo string) eventlog.Payload { return WorkflowRunCancelRequested{Repo: repo, Run: s.run} }
	}
	stop := s.stopping()
	for _, place := range cs.stops(s, jobs, stop) {
		run := cs.runs[s.jobs[place]]
		if run.stopping.IsZero() {
			run.stopping = at
		}
		if s.next == nil && (run.status == CheckQueued || run.status == CheckPending || run.status == CheckWaiting || stop == StopForced) {
			s.next = end(place)
		}
	}
	var timer runDeadline
	if s.next == nil {
		s.next, timer = cs.passing(s, at)
	}
	if s.next == nil {
		s.next = cs.letting(id, s)
	}
	if place, conclusion, ok := s.plan.Next(jobs, stop, s.waits); ok && s.next == nil {
		s.next = cs.making(id, place, conclusion, s.plan.Unexpanded(jobs, place))
	}
	s.due = runDeadline{s.requested.Add(WorkflowRunTimeout), func(repo string) eventlog.Payload {
		return WorkflowRunCancelRequested{Repo: repo, Run: s.run, Force: true}
	}}
	if timer.step != nil && timer.at.Before(s.due.at) {
		s.due = timer
	}
	for i := range s.plan {
		run := cs.runs[s.jobs[i+1]]
		if run == nil || run.status == CheckCompleted {
			continue
		}
		if when, ok := run.ends(s.plan[i]); ok && when.Before(s.due.at) {
			s.due = runDeadline{when, end(i + 1)}
		}
	}
	return false
}

// making is the check run GitHub Actions makes for the job at a place of the plan, whole
// saying whether it stands for its matrix if it is over at once.
func (cs *checkState) making(id int64, place int, conclusion CheckConclusion, whole bool) runStep {
	s := cs.suite[id]
	run := CheckRunCreated{HeadSHA: s.sha, Name: s.plan[place-1].Name, Status: CheckQueued, CheckSuite: id, Job: place}
	if conclusion != "" {
		run.Status, run.Conclusion = CheckCompleted, conclusion
		if whole {
			run.Name = s.plan.unexpandedName(place)
		}
	}
	return func(repo string) eventlog.Payload {
		run := run
		if run.Repo = repo; conclusion == "" { // asked as it is made: another job may have come into its group
			run.Status, run.Concurrency = cs.queueing(s, place)
			if run.Status != CheckPending && !cs.mayDeploy(s, place) {
				// Its ref may not deploy to its environment: it fails as it is made, in no group.
				run.Status, run.Conclusion, run.Concurrency = CheckCompleted, ConclusionFailure, ""
			}
		}
		return run
	}
}

// copying is the check run GitHub Actions makes in a new attempt for a job of the last one
// that isn't run again, id being the suite's and of the job's.
func (s *checkSuite) copying(id, of int64, job *checkRun) runStep {
	return func(repo string) eventlog.Payload {
		return CheckRunCreated{
			Repo: repo, HeadSHA: s.sha, Name: job.name, Status: CheckCompleted, Conclusion: job.conclusion, CheckSuite: id, Job: job.job, CopyOf: of,
		}
	}
}

// ends is when time ends a job that isn't over, if it does. All three cancel it: of a
// job that runs too long one page says it is cancelled and another that it "is
// terminated and fails", and of one that waits too long the same two disagree
// (docs/actions.md, open question A14).
//
// A pending one isn't in a queue yet: only its run's time ends it (believed; "time spent on
// waiting" is in the run's 35 days).
func (r *checkRun) ends(j PlannedJob) (at time.Time, ok bool) {
	switch r.status { //nolint:exhaustive // it isn't over, and has no other
	case CheckPending, CheckWaiting: // a wait's own time is its environment's (checkState.passing)
		return time.Time{}, false
	case CheckQueued:
		return r.queued.Add(SelfHostedQueueTimeout), !j.hosted()
	}
	at = r.started.Add(j.timeout())
	if stopped := r.stopping.Add(CancelTimeout); !r.stopping.IsZero() && stopped.Before(at) {
		at = stopped
	}
	return at, true
}

// wakeRuns offers the first thing time does to each workflow run, in the order they
// were requested (Domain.Wake).
func (d *Domain) wakeRuns(offer func(time.Time, eventlog.Draft)) {
	for _, r := range d.running {
		if s := r.rs.check.suite[r.suite]; d.reportable(r.rs) {
			offer(s.due.at, eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: s.due.step(r.rs.fullName)})
		}
	}
}

// reportable says GitHub Actions may write to the repository (actionsAccess): not once
// it is deleted, nor while it is archived. Its deadlines then wait until it no longer is.
func (d *Domain) reportable(rs *repoState) bool {
	info, ok := d.org.Repo(rs.fullName)
	return ok && !info.Archived && d.current(rs.fullName) == rs
}

// theTwins says an event by GitHub Actions' bot is the one the twin itself makes now of
// a workflow run: what comes next, or what its time brought on.
func (s *checkSuite) theTwins(repo string, at time.Time, is func(eventlog.Payload) bool) bool {
	return s.next != nil && is(s.next(repo)) || s.due.step != nil && !at.Before(s.due.at) && is(s.due.step(repo))
}
