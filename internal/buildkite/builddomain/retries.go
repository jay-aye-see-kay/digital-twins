package builddomain

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of what somebody does with a job.
const (
	TypeJobRetried  eventlog.Type = "job_retried"
	TypeJobsRetried eventlog.Type = "jobs_retried"
	TypeJobCanceled eventlog.Type = "job_canceled"
)

// Retries is what the step of a job says of retrying it, and what its automatic rules
// have done of it so far.
type Retries struct {
	Rule steps.Retry `json:"rule"`
	// Used is how often each automatic rule has had the step's job retried, as "each
	// retry rule tracks its own count independently".
	Used []int `json:"used,omitempty"`
}

// Ending is how a job's command ended.
type Ending struct {
	Exit           *int
	Signal, Reason string
	TimedOut       bool // its timeout ended it
}

// check refuses an ending that no job has.
func (e Ending) check() error {
	if e.Exit == nil || *e.Exit < -1 || *e.Exit > 255 {
		return fmt.Errorf("%w: a job that finished has an exit_status, from -1 to 255", eventlog.ErrInvalid)
	}
	reasons := []string{"", "agent_stop", ReasonCancel, "process_run_error", "agent_refused", "signature_rejected", "stack_error", "agent_incompatible"}
	if !slices.Contains(reasons, e.Reason) {
		return fmt.Errorf("%w: signal_reason %q", eventlog.ErrInvalid, e.Reason)
	}
	return nil
}

// neverRan is that the reason is one of those that "indicate that the job never ran in the
// first place", so that a job can end so that was taken and not begun.
func (e Ending) neverRan() bool {
	return slices.Contains([]string{"agent_refused", "agent_incompatible", "signature_rejected", "stack_error", "process_run_error"}, e.Reason)
}

// Standing is what of a job and its build decides whether an automatic retry can be made
// at all. "Automatic retries never run for jobs that finish in the canceled state, or for
// any job in a canceled build", and "pending automatic retries are not attempted" once
// the build has reached its maximum lifetime.
type Standing struct {
	Canceled bool // the job or its build
	Lifetime time.Time
	Jobs     int // that the build has made
}

// Automatic says whether a job that ended so, at a time, is retried automatically, and
// gives what its retry has of its rules. "All conditions must match for that rule to
// trigger a retry", and "the first matching rule is applied": where that one has made its
// retries, no other is asked (believed).
func (r Retries) Automatic(s Standing, e Ending, at time.Time) (next Retries, ok bool) {
	i := slices.IndexFunc(r.Rule.Automatic, e.matches)
	if i < 0 || s.Canceled || !at.Before(s.Lifetime) || s.Jobs >= MaxJobs {
		return Retries{}, false
	}
	used := make([]int, len(r.Rule.Automatic))
	copy(used, r.Used)
	used[i]++
	return Retries{Rule: r.Rule, Used: used}, used[i] <= r.Rule.Automatic[i].Limit
}

// matches says whether a rule is for a job that ended so. A "*" for the exit status is
// "any value between 1 and 255", so not the -1 of a lost agent; the other two match a job
// with no signal and no reason too, and "none" those alone. A job that timed out is one that
// a rule for the reason cancel is about, so its status isn't asked if the rule says none.
func (e Ending) matches(rule steps.RetryRule) bool {
	if e.Exit == nil {
		return false
	}
	one := func(wanted []string, got string) bool {
		if got == "" {
			got = "none"
		}
		return wanted == nil || slices.Contains(wanted, got)
	}
	exit := slices.Contains(rule.ExitStatuses, *e.Exit) || rule.ExitStatuses == nil && *e.Exit >= 1 || rule.TimedOut && e.TimedOut
	return exit && one(rule.Signals, strings.TrimPrefix(strings.ToLower(e.Signal), "sig")) && one(rule.SignalReasons, e.Reason)
}

// JobFacts is what of a job and its build decides what somebody can do with it.
type JobFacts struct {
	Kind        steps.Kind
	State       jobs.State
	Exit        *int
	Unblockable bool
	Retried     bool // already
	Manual      steps.ManualRetry
	// BuildCanceled is that the build was, and Past that it has reached its maximum
	// lifetime. Jobs is how many it has made.
	BuildCanceled, Past bool
	Jobs                int
}

// JobRefusal is why somebody can't do something with a job, as REST answers it. Those with
// no quotation marks beside them are the twin's words (docs/buildkite.md).
type JobRefusal struct {
	Status int
	Words  string
}

func (r *JobRefusal) err() error {
	if r == nil {
		return nil
	}
	return fmt.Errorf("%w: %s", eventlog.ErrInvalid, r.Words)
}

// The pages' words that a build's retries and a job's share.
const (
	WordsRetryPast     = "This job can't be retried because the build has reached its maximum lifetime"
	WordsRetryCanceled = "Jobs from canceled builds cannot be retried"
)

// RetryRefusal is why a job can't be retried by hand, or nil.
func (f JobFacts) RetryRefusal() *JobRefusal {
	const only = "Only failed, timed out or canceled jobs can be retried"
	passed := f.State == jobs.Finished && (f.Exit == nil || *f.Exit == 0)
	switch {
	case f.Kind != steps.KindCommand:
		return &JobRefusal{http.StatusBadRequest, only}
	case f.Past:
		return &JobRefusal{http.StatusBadRequest, WordsRetryPast}
	case f.BuildCanceled:
		return &JobRefusal{http.StatusUnprocessableEntity, WordsRetryCanceled}
	case f.Retried: // "You can only retry each job.id once"
		return &JobRefusal{http.StatusBadRequest, "This job has already been retried"}
	case !f.State.Ended(), passed && (f.Manual.PermitOnPassed == nil || !*f.Manual.PermitOnPassed):
		return &JobRefusal{http.StatusBadRequest, only}
	case !f.Manual.Allowed:
		words := "This job's step doesn't allow it to be retried"
		if f.Manual.Reason != "" {
			words += ": " + f.Manual.Reason
		}
		return &JobRefusal{http.StatusBadRequest, words}
	}
	return f.QuotaRefusal()
}

// QuotaRefusal is that the build has made as many jobs as it can, "including job retries",
// or nil.
func (f JobFacts) QuotaRefusal() *JobRefusal {
	if f.Jobs < MaxJobs {
		return nil
	}
	return &JobRefusal{http.StatusUnprocessableEntity, fmt.Sprintf("A build has %d jobs at most", MaxJobs)}
}

// CancelRefusal is why a job can't be cancelled, or nil.
func (f JobFacts) CancelRefusal() *JobRefusal {
	switch {
	case f.Kind != steps.KindCommand:
		return &JobRefusal{http.StatusUnprocessableEntity, "Only `command` jobs can be canceled"}
	case f.State == jobs.Canceling:
		return &JobRefusal{http.StatusUnprocessableEntity, "This job is already being canceled"}
	case f.State != jobs.Scheduled && f.State != jobs.Accepted && f.State != jobs.Running:
		return &JobRefusal{http.StatusUnprocessableEntity, "You can only cancel jobs that have started"}
	}
	return nil
}

// facts are a job's, at a time.
func (b *build) facts(j *job, at time.Time) JobFacts {
	f := JobFacts{
		Kind: j.step.Kind, State: j.now.State, Exit: j.report.Exit, Unblockable: j.now.Unblockable, Retried: j.retried,
		BuildCanceled: b.told.Canceled, Past: b.past(at), Jobs: len(b.made),
	}
	if j.step.Command != nil {
		f.Manual = j.step.Command.Retry.Manual
	}
	return f
}

// JobRetried is a job being retried: by a user, or, with Auto, by the twin as an
// automatic rule of its step has it. It makes a new job of the same step, and the one
// before it stays as it was.
type JobRetried struct {
	JobRef

	Auto bool `json:"auto,omitempty"`
}

// EventType implements eventlog.Payload.
func (JobRetried) EventType() eventlog.Type { return TypeJobRetried }

func (p JobRetried) check(d *Domain, ev eventlog.Event) error {
	if !p.Auto {
		if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	}
	b, j, err := d.job(p.JobRef)
	switch {
	case err != nil:
		return err
	case !p.Auto:
		return b.facts(j, ev.At).RetryRefusal().err()
	case ev.Actor != eventlog.HarnessActor:
		return ownAlone(ev)
	case d.owed == nil || d.owed.job != j:
		return fmt.Errorf("%w: no rule of job %d's step has it retried now", eventlog.ErrInvalid, *p.Job)
	}
	return nil
}

func (p JobRetried) apply(d *Domain, ev eventlog.Event) {
	b, j, err := d.job(p.JobRef)
	if err != nil {
		return
	}
	next := j.retries
	if p.Auto {
		next, d.owed = d.owed.next, nil
	}
	b.retry(j, next, MinutesAfter(ev.At, d.settingsOf(p.Organization).Expiry))
	d.derive(b)
}

// retry makes another job of a job's step.
func (b *build) retry(j *job, next Retries, expires time.Time) {
	again := &job{step: j.step, rule: j.rule, queue: j.queue, number: len(b.made), expires: expires, retries: next, attempt: j.attempt + 1, before: j.agent, scheduled: j.scheduled, place: j.place}
	again.report.Turn = j.report.Turn // the step's
	j.retried = true
	b.made = append(b.made, again)
	b.list[slices.Index(b.list, j)] = again
}

// JobsRetried is a user retrying several jobs of a build at once, as they do all that
// failed: one change of the build, and not one for each job.
type JobsRetried struct {
	BuildRef

	// Jobs are their numbers. The new jobs are made in the same order.
	Jobs []int `json:"jobs"`
}

// EventType implements eventlog.Payload.
func (JobsRetried) EventType() eventlog.Type { return TypeJobsRetried }

func (p JobsRetried) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	if len(p.Jobs) == 0 {
		return fmt.Errorf("%w: which jobs of build %d isn't said", eventlog.ErrInvalid, p.Build)
	}
	for i, number := range p.Jobs {
		b, j, err := d.job(JobRef{BuildRef: p.BuildRef, Job: &number})
		if err != nil {
			return err
		}
		if slices.Contains(p.Jobs[:i], number) {
			return fmt.Errorf("%w: job %d is named twice", eventlog.ErrInvalid, number)
		}
		facts := b.facts(j, ev.At)
		facts.Jobs += i
		if err := facts.RetryRefusal().err(); err != nil {
			return fmt.Errorf("job %d: %w", number, err)
		}
	}
	return nil
}

func (p JobsRetried) apply(d *Domain, ev eventlog.Event) {
	b, err := d.build(p.BuildRef)
	if err != nil {
		return
	}
	expires := MinutesAfter(ev.At, d.settingsOf(p.Organization).Expiry)
	for _, number := range p.Jobs {
		j := b.made[number]
		b.retry(j, j.retries, expires)
	}
	d.derive(b)
}

// owed is an automatic retry that the last event has called for.
type owed struct {
	build *build
	job   *job
	next  Retries
}

// end is a job's command ending, as it was told or as the twin has it.
func (d *Domain) end(b *build, j *job, e Ending, at time.Time) {
	if a := j.agent; a != nil {
		a.finished = d.turn
		if e.Exit != nil && *e.Exit == 0 {
			a.succeeded = d.turn
		}
	}
	j.report.Exit, j.report.Late, e.TimedOut = e.Exit, b.told.Canceled, j.report.TimedOut
	standing := Standing{Canceled: b.told.Canceled || j.report.Canceled, Lifetime: b.lifetime, Jobs: len(b.made)}
	if next, ok := j.retries.Automatic(standing, e, at); ok {
		j.report.Retrying, d.owed = true, &owed{b, j, next}
	}
	d.derive(b)
}

var _ eventlog.Follower = (*Domain)(nil)

// Follow implements eventlog.Follower: the retry of the job that just ended.
func (d *Domain) Follow(eventlog.Event) (eventlog.Draft, bool) {
	if d.owed == nil {
		return eventlog.Draft{}, false
	}
	ref, there := d.refOf(d.owed.build)
	return eventlog.Draft{Actor: eventlog.HarnessActor, Payload: JobRetried{JobRef: JobRef{BuildRef: ref, Job: &d.owed.job.number}, Auto: true}}, there
}

// refOf is what names a build by now, if its pipeline is still there.
func (d *Domain) refOf(b *build) (BuildRef, bool) {
	organization, slug, there := d.pipes.Named(b.pipeline)
	return BuildRef{Organization: organization, Pipeline: slug, Build: b.number}, there
}

// JobCanceled is a user stopping one job.
type JobCanceled struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobCanceled) EventType() eventlog.Type { return TypeJobCanceled }

func (p JobCanceled) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	b, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	return b.facts(j, ev.At).CancelRefusal().err()
}

func (p JobCanceled) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.Canceled = true })
}
