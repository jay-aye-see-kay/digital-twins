package builddomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

// reported is the build and its job, if whoever reports it may, and the job is in one
// of the states it has to be in. The agent that took a job reports of it, and the
// harness of any.
func (d state) reported(ev eventlog.Event, r JobRef, what string, from ...jobs.State) (b build, j job, err error) {
	if b, j, err = r.find(d.DB); err != nil {
		return b, j, err
	}
	name := AgentName(r.Organization, ev.Actor)
	a, there := agentNamed(d.DB, r.Organization, name)
	switch {
	case ev.Actor == eventlog.HarnessActor:
	case !strings.HasPrefix(ev.Actor, orgdomain.AgentPrefix):
		return b, j, fmt.Errorf("%w: %q can't report of a job: agents do, and the harness", eventlog.ErrNotAllowed, ev.Actor)
	case name == "":
		return b, j, fmt.Errorf("%w: %q is no agent of %s's", eventlog.ErrNotAllowed, ev.Actor, r.Organization)
	case !there:
		return b, j, fmt.Errorf("%w: %q isn't connected", eventlog.ErrReference, ev.Actor)
	case j.state.AtWork() && (j.agent == nil || *j.agent != a.id):
		return b, j, fmt.Errorf("%w: job %d isn't %q's", eventlog.ErrNotAllowed, *r.Job, ev.Actor)
	}
	if !slices.Contains(from, j.state) {
		return b, j, fmt.Errorf("%w: job %d is %s, and can't be %s", eventlog.ErrInvalid, *r.Job, j.state, what)
	}
	return b, j, nil
}

// working are the states of a job whose command runs, or is being stopped.
func working() []jobs.State { return []jobs.State{jobs.Running, jobs.Canceling, jobs.TimingOut} }

// report writes what was reported of the job.
func (r JobRef) report(tx projection.Tx, ev eventlog.Event, set string, args ...any) {
	b, j := r.checked(tx)
	tx.Exec(`UPDATE jobs SET `+set+` WHERE id = ?`, append(args, j.id)...)
	derive(tx, ev, b.id, cause{})
}

// JobAccepted is an agent taking a job that is scheduled. By the harness, it says
// nothing of which agent did.
type JobAccepted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobAccepted) EventType() eventlog.Type { return TypeJobAccepted }

func (p JobAccepted) check(d state, ev eventlog.Event) error {
	b, j, err := d.reported(ev, p.JobRef, "accepted", jobs.Scheduled)
	if err != nil {
		return err
	}
	if j.paused {
		return fmt.Errorf("%w: dispatch of queue %q is paused", eventlog.ErrInvalid, j.queueKey)
	}
	if a, there := agentNamed(d.DB, p.Organization, AgentName(p.Organization, ev.Actor)); there {
		return a.takes(b, j, ev.At)
	}
	return nil
}

func (p JobAccepted) apply(tx projection.Tx, ev eventlog.Event) {
	b, j := p.checked(tx)
	a, there := agentNamed(tx.DB, p.Organization, AgentName(p.Organization, ev.Actor))
	tx.Exec(`UPDATE jobs SET accepted_at = ?, agent_id = iif(?, ?, NULL) WHERE id = ?`, projection.FormatTime(ev.At), there, a.id, j.id)
	id := runnerJob(j.id)
	runners.Take(tx, ev.At, id)
	if due, ok := runners.Of[Outcome](tx.DB, id); ok && due.Outcome != nil && due.Outcome.ending().neverRan() {
		runners.Start(tx, ev.At, id) // nobody will say that it did
	}
	derive(tx, ev, b.id, cause{})
}

// JobStarted is an agent beginning a job that it took.
type JobStarted struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobStarted) EventType() eventlog.Type { return TypeJobStarted }

func (p JobStarted) check(d state, ev eventlog.Event) error {
	_, _, err := d.reported(ev, p.JobRef, "started", jobs.Accepted)
	return err
}

func (p JobStarted) apply(tx projection.Tx, ev eventlog.Event) {
	p.report(tx, ev, `started_at = ?, (uploads_env, unblocker_id) = (SELECT uploads_env, unblocker_id FROM builds WHERE id = jobs.build_id)`, projection.FormatTime(ev.At))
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

func (p JobLogWritten) check(d state, ev eventlog.Event) error {
	_, j, err := d.reported(ev, p.JobRef, "writing a log", working()...)
	if err != nil {
		return err
	}
	if p.Log.Digest == "" {
		return fmt.Errorf("%w: there is no log", eventlog.ErrInvalid)
	}
	return d.checkLog(j.log, p.Log)
}

func (p JobLogWritten) apply(tx projection.Tx, ev eventlog.Event) {
	_, j := p.checked(tx)
	addLog(tx, ev, j.id, p.Log)
}

func addLog(tx projection.Tx, ev eventlog.Event, job int64, log blob.Content) {
	tx.Exec(`INSERT INTO log_parts (id, job_id, digest, size, written_at) VALUES (?, ?, ?, ?, ?)`, ev.Seq, job, string(log.Digest), log.Size, projection.FormatTime(ev.At))
	tx.Exec(`UPDATE jobs SET log_size = log_size + ? WHERE id = ?`, log.Size, job)
}

// checkLog refuses what a job can't add to its log, of which there are so many bytes.
func (d state) checkLog(there int64, log blob.Content) error {
	if err := d.checkContent(log); err != nil {
		return err
	}
	if there+log.Size > MaxLog { // "Pipelines cancels jobs whose logs exceed the per-job limit"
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

func (p JobFinished) check(d state, ev eventlog.Event) error {
	from := working()
	if p.Ending().neverRan() {
		from = append(from, jobs.Accepted)
	}
	_, j, err := d.reported(ev, p.JobRef, "finished", from...)
	if err != nil {
		return err
	}
	if err := p.Ending().check(); err != nil {
		return err
	}
	if p.Log != nil {
		if err := d.checkLog(j.log, *p.Log); err != nil {
			return err
		}
	}
	return nil
}

// ReasonCancel is the signal's reason of a job that was stopped: "which also happens when a
// job times out".
const ReasonCancel = "cancel"

// Ending is how the job ended.
func (p JobFinished) Ending() Ending {
	return Ending{Exit: p.ExitStatus, Signal: p.Signal, Reason: p.SignalReason}
}

func (p JobFinished) apply(tx projection.Tx, ev eventlog.Event) {
	b, j := p.checked(tx)
	if p.Log != nil {
		addLog(tx, ev, j.id, *p.Log)
	}
	b.end(tx, ev, j, p.Ending())
}
