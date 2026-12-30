package builddomain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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
func (b build) retriable(db projection.DB, j job, at time.Time, more int) error {
	const only = "Only failed, timed out or canceled jobs can be retried"
	if j.kind != steps.KindCommand {
		return why(NotRetriable, only)
	}
	if err := b.rerunnable(at); err != nil {
		return err
	}
	manual := j.retries(db).Rule.Manual
	passed := j.state == jobs.Finished && (j.exit == nil || *j.exit == 0)
	switch {
	case j.retried: // "You can only retry each job.id once"
		return why(RetriedAlready, "This job has already been retried")
	case !j.state.Ended(), passed && (manual.PermitOnPassed == nil || !*manual.PermitOnPassed):
		return why(NotRetriable, only)
	case !manual.Allowed:
		words := "This job's step doesn't allow it to be retried"
		if manual.Reason != "" {
			words += ": " + manual.Reason
		}
		return why(RetryDisabled, words)
	case b.made+more >= MaxJobs: // "including job retries"
		return why(JobQuota, fmt.Sprintf("A build has %d jobs at most", MaxJobs))
	}
	return nil
}

// retries is what the job's step says of retrying it.
func (j job) retries(db projection.DB) (r Retries) {
	db.Get(`SELECT retries FROM jobs WHERE id = ?`, []any{j.id}, projection.ScanJSON(&r))
	return r
}

// rerunnable refuses a build none of whose jobs can be retried by hand.
func (b build) rerunnable(at time.Time) error {
	switch {
	case b.past(at):
		return why(RetryPast, "This job can't be retried because the build has reached its maximum lifetime")
	case b.canceled:
		return why(RetryCanceled, "Jobs from canceled builds cannot be retried")
	}
	return nil
}

// cancelable refuses a job that can't be cancelled.
func (j job) cancelable() error {
	switch now := j.state; {
	case j.kind != steps.KindCommand:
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

func (p JobRetried) check(d state, ev eventlog.Event) error {
	if !p.Auto {
		if err := orgdomain.RequireAdministrator(d.DB, ev, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	}
	b, j, err := p.find(d.DB)
	switch {
	case err != nil:
		return err
	case !p.Auto:
		return b.retriable(d.DB, j, ev.At, 0)
	case ev.Actor != eventlog.HarnessActor:
		return ownAlone(ev)
	case !j.retrying:
		return fmt.Errorf("%w: no rule of job %d's step has it retried now", eventlog.ErrInvalid, *p.Job)
	}
	return nil
}

func (p JobRetried) apply(tx projection.Tx, ev eventlog.Event) {
	b, j := p.checked(tx)
	b.retry(tx, ev, j, p.Auto, 1, settingsOf(tx.DB, p.Organization).Expiry)
	derive(tx, ev, b.id, cause{retried: true})
}

// The ways that a job is retried, as REST has them.
const (
	RetryManual    = "manual"
	RetryAutomatic = "automatic"
)

// retry makes another job of a job's step, which is the i-th thing that the write makes: in
// the place of the first among the build's. "A retry retains the original job's scheduling
// timestamp".
func (b build) retry(tx projection.Tx, ev eventlog.Event, j job, auto bool, i, expiry int) {
	how, uuid, at := RetryManual, ids.UUID(ev.At, ev.Seq, i), projection.FormatTime(ev.At)
	if auto {
		how = RetryAutomatic
	}
	tx.Exec(`INSERT INTO jobs (uuid, number, retries, attempt, retry_of, created_at, expiry,
			build_id, place, rule, step_uuid, kind, step_key, label, command, agents, artifact_paths, priority, env, timeout, cluster_id, queue_id, scheduled_at, turn)
		SELECT ?, (SELECT jobs_made FROM builds WHERE id = jobs.build_id), iif(?, retrying, retries), attempt + 1, id, ?, ?,
			build_id, place, rule, step_uuid, kind, step_key, label, command, agents, artifact_paths, priority, env, timeout, cluster_id, queue_id, scheduled_at, turn
		FROM jobs WHERE id = ?`, uuid, auto, at, expiry, j.id)
	tx.Exec(`UPDATE jobs SET retried_in = ?, retry_type = ?, retried_by = (SELECT id FROM users WHERE email_key = ?), retrying = NULL WHERE id = ?`,
		uuid, how, orgdomain.Fold(ev.Actor), j.id) // the harness is no user
	tx.Exec(`UPDATE builds SET jobs_made = jobs_made + 1 WHERE id = ?`, b.id)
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

func (p JobsRetried) check(d state, ev eventlog.Event) error {
	if err := orgdomain.RequireAdministrator(d.DB, ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	b, err := p.find(d.DB)
	if err != nil {
		return err
	}
	if err := b.rerunnable(ev.At); err != nil {
		return err
	}
	if len(p.Jobs) == 0 {
		return why(NothingToRetry, fmt.Sprintf("which jobs of build %d isn't said", p.Build))
	}
	for i, number := range p.Jobs {
		_, j, err := JobRef{BuildRef: p.BuildRef, Job: &number}.find(d.DB)
		if err != nil {
			return err
		}
		if slices.Contains(p.Jobs[:i], number) {
			return fmt.Errorf("%w: job %d is named twice", eventlog.ErrInvalid, number)
		}
		if err := b.retriable(d.DB, j, ev.At, i); err != nil {
			return fmt.Errorf("job %d: %w", number, err)
		}
	}
	return nil
}

func (p JobsRetried) apply(tx projection.Tx, ev eventlog.Event) {
	b, expiry := p.checked(tx), settingsOf(tx.DB, p.Organization).Expiry
	for i, number := range p.Jobs {
		_, j := JobRef{BuildRef: p.BuildRef, Job: &number}.checked(tx)
		b.retry(tx, ev, j, false, 1+i, expiry)
	}
	derive(tx, ev, b.id, cause{retried: true})
}

// end is a job's command ending, as it was told or as the twin has it. If a rule of its step
// has it retried, what the retry has of its rules is kept with it until that is made.
func (b build) end(tx projection.Tx, ev eventlog.Event, j job, e Ending) {
	if j.agent != nil {
		tx.Exec(`UPDATE agents SET last_finished = ?1, last_succeeded = iif(?2, ?1, last_succeeded) WHERE id = ?3`, ev.Seq, e.Exit != nil && *e.Exit == 0, *j.agent)
	}
	e.TimedOut = j.timedOut
	var retrying any
	if next, ok := j.retries(tx.DB).Automatic(Standing{Canceled: b.canceled || j.canceled, Lifetime: b.lifetime, Jobs: b.made}, e, ev.At); ok {
		retrying = encoded(next)
	}
	tx.Exec(`UPDATE jobs SET exit_status = ?, signal = nullif(?, ''), signal_reason = nullif(?, ''), late = ?, retrying = ? WHERE id = ?`,
		e.Exit, e.Signal, e.Reason, b.canceled, retrying, j.id)
	derive(tx, ev, b.id, cause{})
}

// retries offers the automatic retries of the jobs that ended.
func retries(db projection.DB, offer func(eventlog.Draft) bool) {
	for i := 0; ; i++ {
		p := JobRetried{Auto: true}
		if !db.Get(`SELECT `+buildName+`, j.number FROM jobs j JOIN builds b ON b.id = j.build_id`+ofBuild+` WHERE j.retrying IS NOT NULL ORDER BY j.id LIMIT 1 OFFSET ?`,
			[]any{i}, append(names(&p.BuildRef), &p.Job)...) || !offer(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p}) {
			return
		}
	}
}

// JobCanceled is a user stopping one job.
type JobCanceled struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobCanceled) EventType() eventlog.Type { return TypeJobCanceled }

func (p JobCanceled) check(d state, ev eventlog.Event) error {
	if err := orgdomain.RequireAdministrator(d.DB, ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	_, j, err := p.find(d.DB)
	if err != nil {
		return err
	}
	return j.cancelable()
}

func (p JobCanceled) apply(tx projection.Tx, ev eventlog.Event) { p.report(tx, ev, `canceled = 1`) }
