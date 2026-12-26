package builddomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of what is reported of a job.
const (
	TypeJobAccepted   eventlog.Type = "job_accepted"
	TypeJobStarted    eventlog.Type = "job_started"
	TypeJobLogWritten eventlog.Type = "job_log_written"
	TypeJobFinished   eventlog.Type = "job_finished"
)

// MaxLog is "the maximum file size of a job's log" (docs/buildkite.md, B6).
const MaxLog = 1024 << 20

// JobRef names a job of a build.
type JobRef struct {
	BuildRef

	// Job is its number in the build: how many were made before it. It says nothing of
	// where the job is listed, and an upload changes it for none. It has to be said.
	Job *int `json:"job"`
}

// job is the build and its job.
func (d *Domain) job(r JobRef) (*build, *job, error) {
	b, err := d.build(r.BuildRef)
	if err != nil {
		return nil, nil, err
	}
	if r.Job == nil {
		return nil, nil, fmt.Errorf("%w: which job of build %d isn't said", eventlog.ErrInvalid, r.Build)
	}
	if *r.Job < 0 || *r.Job >= len(b.made) {
		return nil, nil, fmt.Errorf("%w: build %d of %s has no job %d", eventlog.ErrReference, r.Build, r.Pipeline, *r.Job)
	}
	j := b.made[*r.Job]
	if j == nil {
		return nil, nil, fmt.Errorf("%w: job %d of build %d of %s was replaced by an upload", eventlog.ErrReference, *r.Job, r.Build, r.Pipeline)
	}
	return b, j, nil
}

// reported is the build and its job, if whoever reports it may, and the job is in one
// of the states it has to be in. The agent that took a job reports of it, and the
// harness of any.
func (d *Domain) reported(ev eventlog.Event, r JobRef, what string, from ...jobs.State) (*build, *job, error) {
	b, j, err := d.job(r)
	if err != nil {
		return nil, nil, err
	}
	switch a := d.agents[ev.Actor]; {
	case ev.Actor == eventlog.HarnessActor:
	case !strings.HasPrefix(ev.Actor, orgdomain.AgentPrefix):
		return nil, nil, fmt.Errorf("%w: %q can't report of a job: agents do, and the harness", eventlog.ErrNotAllowed, ev.Actor)
	case AgentName(r.Organization, ev.Actor) == "":
		return nil, nil, fmt.Errorf("%w: %q is no agent of %s's", eventlog.ErrNotAllowed, ev.Actor, r.Organization)
	case a == nil:
		return nil, nil, fmt.Errorf("%w: %q isn't connected", eventlog.ErrReference, ev.Actor)
	case j.now.State.AtWork() && j.agent != a:
		return nil, nil, fmt.Errorf("%w: job %d isn't %q's", eventlog.ErrNotAllowed, *r.Job, ev.Actor)
	}
	if now := j.now.State; !slices.Contains(from, now) {
		return nil, nil, fmt.Errorf("%w: job %d is %s, and can't be %s", eventlog.ErrInvalid, *r.Job, now, what)
	}
	return b, j, nil
}

func (d *Domain) report(r JobRef, change func(b *build, j *job)) {
	if b, j, err := d.job(r); err == nil {
		change(b, j)
		b.derive()
	}
}

// JobAccepted is an agent taking a job that is scheduled. By the harness, it says
// nothing of which agent did.
type JobAccepted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobAccepted) EventType() eventlog.Type { return TypeJobAccepted }

func (p JobAccepted) check(d *Domain, ev eventlog.Event) error {
	b, j, err := d.reported(ev, p.JobRef, "accepted", jobs.Scheduled)
	if err != nil {
		return err
	}
	if j.queue != "" && d.pipes.Dispatch(b.cluster).Queues[j.queue] {
		return fmt.Errorf("%w: dispatch of queue %q is paused", eventlog.ErrInvalid, j.queue)
	}
	if a := d.agents[ev.Actor]; a != nil {
		return d.takes(a, b, j, ev.At)
	}
	return nil
}

func (p JobAccepted) apply(d *Domain, ev eventlog.Event) {
	d.report(p.JobRef, func(b *build, j *job) {
		j.report.Accepted = true
		if a := d.agents[ev.Actor]; a != nil {
			j.agent, a.job, a.build = a, j, b
			a.pipeline, _, _ = d.pipes.Buildable(p.Organization, p.Pipeline)
		}
	})
}

// JobStarted is an agent beginning a job that it took.
type JobStarted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobStarted) EventType() eventlog.Type { return TypeJobStarted }

func (p JobStarted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.reported(ev, p.JobRef, "started", jobs.Accepted)
	return err
}

func (p JobStarted) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.Started = true })
}

// JobLogWritten is a job that runs writing to its log: what it wrote since the last
// time it was told. The bytes are kept as they are, with the codes for colours, the
// agent's timestamps and the marks of groups in them.
type JobLogWritten struct {
	JobRef

	Log blob.Content `json:"log"`
}

// EventType implements eventlog.Payload.
func (JobLogWritten) EventType() eventlog.Type { return TypeJobLogWritten }

// Blobs implements blob.Namer.
func (p JobLogWritten) Blobs() []blob.Ref { return []blob.Ref{p.Log.Ref} }

func (p JobLogWritten) check(d *Domain, ev eventlog.Event) error {
	_, j, err := d.reported(ev, p.JobRef, "writing a log", jobs.Running, jobs.Canceling)
	if err != nil {
		return err
	}
	if p.Log.Digest == "" {
		return fmt.Errorf("%w: there is no log", eventlog.ErrInvalid)
	}
	return d.checkLog(j, p.Log)
}

func (p JobLogWritten) apply(d *Domain, _ eventlog.Event) {
	if _, j, err := d.job(p.JobRef); err == nil {
		j.log += p.Log.Size
	}
}

// checkLog refuses what a job can't add to its log.
func (d *Domain) checkLog(j *job, log blob.Content) error {
	if err := d.checkContent(log); err != nil {
		return err
	}
	if j.log+log.Size > MaxLog { // "Pipelines cancels jobs whose logs exceed the per-job limit"
		return fmt.Errorf("%w: %w: a log over 1,024 MiB, which cancels its job", eventlog.ErrInvalid, orgdomain.ErrNotImplemented)
	}
	return nil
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
	// Log is what the job wrote that wasn't told before: all of its log, if nothing was.
	Log *blob.Content `json:"log,omitempty"`
}

// EventType implements eventlog.Payload.
func (JobFinished) EventType() eventlog.Type { return TypeJobFinished }

// Blobs implements blob.Namer.
func (p JobFinished) Blobs() []blob.Ref {
	if p.Log == nil {
		return nil
	}
	return []blob.Ref{p.Log.Ref}
}

func (p JobFinished) check(d *Domain, ev eventlog.Event) error {
	b, j, err := d.reported(ev, p.JobRef, "finished", jobs.Running, jobs.Canceling)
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
	if p.Log != nil {
		if err := d.checkLog(j, *p.Log); err != nil {
			return err
		}
	}
	return p.checkRetry(b, j)
}

// checkRetry refuses an end that a rule of the job's step would have retried.
func (p JobFinished) checkRetry(b *build, j *job) error {
	// "Automatic retries never run … for any job in a canceled build."
	if rule := p.retry(j.step.Command.Retry.Automatic); !b.canceled && rule != nil && rule.Limit > 0 {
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

func (p JobFinished) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(b *build, j *job) {
		j.report.Exit, j.report.Late = p.ExitStatus, b.canceled
		if p.Log != nil {
			j.log += p.Log.Size
		}
	})
}
