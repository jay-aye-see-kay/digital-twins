package builddomain

import (
	"fmt"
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

// The words of these refusals are what REST answers. Those with no quotation marks beside
// them are the twin's (docs/buildkite.md).

// retriable refuses a job that can't be retried by hand at a time, when more jobs are to be
// made before its own.
func (b *build) retriable(j *job, at time.Time, more int) error {
	const only = "Only failed, timed out or canceled jobs can be retried"
	if j.step.Kind != steps.KindCommand {
		return why(NotRetriable, only)
	}
	if err := b.retries(at); err != nil {
		return err
	}
	manual := j.step.Command.Retry.Manual
	passed := j.now.State == jobs.Finished && (j.report.Exit == nil || *j.report.Exit == 0)
	switch {
	case j.retried: // "You can only retry each job.id once"
		return why(RetriedAlready, "This job has already been retried")
	case !j.now.State.Ended(), passed && (manual.PermitOnPassed == nil || !*manual.PermitOnPassed):
		return why(NotRetriable, only)
	case !manual.Allowed:
		words := "This job's step doesn't allow it to be retried"
		if manual.Reason != "" {
			words += ": " + manual.Reason
		}
		return why(RetryDisabled, words)
	case len(b.made)+more >= MaxJobs: // "including job retries"
		return why(JobQuota, fmt.Sprintf("A build has %d jobs at most", MaxJobs))
	}
	return nil
}

// retries refuses a build none of whose jobs can be retried by hand.
func (b *build) retries(at time.Time) error {
	switch {
	case b.past(at):
		return why(RetryPast, "This job can't be retried because the build has reached its maximum lifetime")
	case b.told.Canceled:
		return why(RetryCanceled, "Jobs from canceled builds cannot be retried")
	}
	return nil
}

// cancelable refuses a job that can't be cancelled.
func (j *job) cancelable() error {
	switch now := j.now.State; {
	case j.step.Kind != steps.KindCommand:
		return why(CancelNoCommand, "Only `command` jobs can be canceled")
	case now == jobs.Canceling:
		return why(CancelingAlready, "This job is already being canceled")
	case now != jobs.Scheduled && now != jobs.Accepted && now != jobs.Running:
		return why(NothingToCancel, "You can only cancel jobs that have started")
	}
	return nil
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
		return b.retriable(j, ev.At, 0)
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
	b, err := d.build(p.BuildRef)
	if err != nil {
		return err
	}
	if err := b.retries(ev.At); err != nil {
		return err
	}
	if len(p.Jobs) == 0 {
		return why(NothingToRetry, fmt.Sprintf("which jobs of build %d isn't said", p.Build))
	}
	for i, number := range p.Jobs {
		_, j, err := d.job(JobRef{BuildRef: p.BuildRef, Job: &number})
		if err != nil {
			return err
		}
		if slices.Contains(p.Jobs[:i], number) {
			return fmt.Errorf("%w: job %d is named twice", eventlog.ErrInvalid, number)
		}
		if err := b.retriable(j, ev.At, i); err != nil {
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
func (d *Domain) Follow(last eventlog.Event, skip eventlog.Skip) (eventlog.Draft, bool) {
	if d.owed == nil {
		return eventlog.Draft{}, false
	}
	ref, there := d.refOf(d.owed.build)
	retry := eventlog.Draft{Actor: eventlog.HarnessActor, Payload: JobRetried{JobRef: JobRef{BuildRef: ref, Job: &d.owed.job.number}, Auto: true}}
	return retry, there && !skip(last.At, retry)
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
	_, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	return j.cancelable()
}

func (p JobCanceled) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.Canceled = true })
}
