package builddomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of what is reported of a job.
const (
	TypeJobAccepted eventlog.Type = "job_accepted"
	TypeJobStarted  eventlog.Type = "job_started"
	TypeJobFinished eventlog.Type = "job_finished"
)

// JobRef names a job of a build.
type JobRef struct {
	BuildRef

	// Job is its place among the build's jobs, from 0, in the order they were made. It
	// has to be said.
	Job *int `json:"job"`
}

// reported is the build and its job, if whoever reports it may, and the job is in one
// of the states it has to be in.
//
// The harness reports, as there are no agents yet to do it.
func (d *Domain) reported(ev eventlog.Event, r JobRef, what string, from ...jobs.State) (*build, error) {
	if ev.Actor != eventlog.HarnessActor {
		return nil, fmt.Errorf("%w: %q can't report of a job: agents aren't modelled, and the harness reports", eventlog.ErrNotAllowed, ev.Actor)
	}
	b, err := d.build(r.BuildRef)
	if err != nil {
		return nil, err
	}
	if r.Job == nil {
		return nil, fmt.Errorf("%w: which job of build %d isn't said", eventlog.ErrInvalid, r.Build)
	}
	if *r.Job < 0 || *r.Job >= len(b.now.Jobs) {
		return nil, fmt.Errorf("%w: build %d of %s has no job %d", eventlog.ErrReference, r.Build, r.Pipeline, *r.Job)
	}
	if now := b.now.Jobs[*r.Job].State; !slices.Contains(from, now) {
		return nil, fmt.Errorf("%w: job %d is %s, and can't be %s", eventlog.ErrInvalid, *r.Job, now, what)
	}
	return b, nil
}

func (d *Domain) report(r JobRef, change func(b *build, to *jobs.Report)) {
	if b, err := d.build(r.BuildRef); err == nil {
		change(b, &b.reports[*r.Job])
		b.derive()
	}
}

// JobAccepted is an agent taking a job that is scheduled.
type JobAccepted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobAccepted) EventType() eventlog.Type { return TypeJobAccepted }

func (p JobAccepted) check(d *Domain, ev eventlog.Event) error {
	b, err := d.reported(ev, p.JobRef, "accepted", jobs.Scheduled)
	if err != nil {
		return err
	}
	if queue := b.planned.Queues[*p.Job]; b.queues[queue] {
		return fmt.Errorf("%w: dispatch of queue %q is paused", eventlog.ErrInvalid, queue)
	}
	return nil
}

func (p JobAccepted) apply(d *Domain) {
	d.report(p.JobRef, func(_ *build, to *jobs.Report) { to.Accepted = true })
}

// JobStarted is an agent beginning a job that it took.
type JobStarted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobStarted) EventType() eventlog.Type { return TypeJobStarted }

func (p JobStarted) check(d *Domain, ev eventlog.Event) error {
	_, err := d.reported(ev, p.JobRef, "started", jobs.Accepted)
	return err
}

func (p JobStarted) apply(d *Domain) {
	d.report(p.JobRef, func(_ *build, to *jobs.Report) { to.Started = true })
}

// JobFinished is a job's command ending.
type JobFinished struct {
	JobRef

	// ExitStatus is -1 to 255, and has to be said.
	ExitStatus *int `json:"exit_status"`
	// Signal is what stopped the process, such as SIGTERM, and SignalReason why it was
	// sent.
	Signal       string `json:"signal,omitempty"`
	SignalReason string `json:"signal_reason,omitempty"`
}

// EventType implements eventlog.Payload.
func (JobFinished) EventType() eventlog.Type { return TypeJobFinished }

func (p JobFinished) check(d *Domain, ev eventlog.Event) error {
	b, err := d.reported(ev, p.JobRef, "finished", jobs.Running, jobs.Canceling)
	if err != nil {
		return err
	}
	if p.ExitStatus == nil || *p.ExitStatus < -1 || *p.ExitStatus > 255 {
		return fmt.Errorf("%w: a job that finished has an exit_status, from -1 to 255", eventlog.ErrInvalid)
	}
	reasons := []string{"", "agent_stop", "cancel", "process_run_error", "agent_refused", "signature_rejected", "stack_error", "agent_incompatible"}
	if !slices.Contains(reasons, p.SignalReason) {
		return fmt.Errorf("%w: signal_reason %q", eventlog.ErrInvalid, p.SignalReason)
	}
	// "Automatic retries never run … for any job in a canceled build."
	if rule := p.retry(b.planned.Steps[*p.Job].Command.Retry.Automatic); !b.canceled && rule != nil && rule.Limit > 0 {
		return fmt.Errorf("%w: %w: the job's step retries it, which makes a new job", eventlog.ErrInvalid, orgdomain.ErrNotImplemented)
	}
	return nil
}

// retry is the first rule for retrying a job that ended so, or nil: "all conditions
// must match", and "the first matching rule is applied".
func (p JobFinished) retry(rules []steps.RetryRule) *steps.RetryRule {
	signal := strings.TrimPrefix(strings.ToLower(p.Signal), "sig")
	matches := func(wanted []string, got string) bool {
		if got == "" {
			got = "none"
		}
		return wanted == nil || slices.Contains(wanted, got)
	}
	for i, rule := range rules {
		exit := slices.Contains(rule.ExitStatuses, *p.ExitStatus) || rule.ExitStatuses == nil && *p.ExitStatus >= 1
		if exit && matches(rule.Signals, signal) && matches(rule.SignalReasons, p.SignalReason) {
			return &rules[i]
		}
	}
	return nil
}

func (p JobFinished) apply(d *Domain) {
	d.report(p.JobRef, func(b *build, to *jobs.Report) { to.Exit, to.Late = p.ExitStatus, b.canceled })
}
