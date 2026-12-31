package builddomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of what is reported of a job.
const (
	TypeJobAccepted   write.Type = "job_accepted"
	TypeJobStarted    write.Type = "job_started"
	TypeJobLogWritten write.Type = "job_log_written"
	TypeJobFinished   write.Type = "job_finished"
)

// MaxLog is "the maximum file size of a job's log" (docs/buildkite.md, B6).
const MaxLog = 1024 << 20

// reported is the build and its job, if whoever reports it may, and the job is in one
// of the states it has to be in. The agent that took a job reports of it, and the
// harness of any.
func reported(db statedb.DB, w write.Write, r JobRef, what string, from ...jobs.State) (b build, j job, err error) {
	if b, j, err = r.find(db); err != nil {
		return b, j, err
	}
	name := AgentName(r.Organization, w.Actor)
	a, there := agentNamed(db, r.Organization, name)
	switch {
	case w.Actor == write.HarnessActor:
	case !strings.HasPrefix(w.Actor, orgdomain.AgentPrefix):
		return b, j, fmt.Errorf("%w: %q can't report of a job: agents do, and the harness", write.ErrNotAllowed, w.Actor)
	case name == "":
		return b, j, fmt.Errorf("%w: %q is no agent of %s's", write.ErrNotAllowed, w.Actor, r.Organization)
	case !there:
		return b, j, fmt.Errorf("%w: %q isn't connected", write.ErrReference, w.Actor)
	case j.state.AtWork() && (j.agent == nil || *j.agent != a.id):
		return b, j, fmt.Errorf("%w: job %d isn't %q's", write.ErrNotAllowed, *r.Job, w.Actor)
	}
	if !slices.Contains(from, j.state) {
		return b, j, fmt.Errorf("%w: job %d is %s, and can't be %s", write.ErrInvalid, *r.Job, j.state, what)
	}
	return b, j, nil
}

// working are the states of a job whose command runs, or is being stopped.
func working() []jobs.State { return []jobs.State{jobs.Running, jobs.Canceling, jobs.TimingOut} }

// report writes what was reported of the job.
func (r JobRef) report(tx statedb.Tx, w write.Write, set string, args ...any) {
	b, j := r.checked(tx)
	tx.Exec(`UPDATE jobs SET `+set+` WHERE id = ?`, append(args, j.id)...)
	derive(tx, w, b.id, cause{jobs: []int64{j.id}})
}

// JobAccepted is an agent taking a job that is scheduled. By the harness, it says
// nothing of which agent did.
type JobAccepted struct{ JobRef }

// WriteType implements write.Payload.
func (JobAccepted) WriteType() write.Type { return TypeJobAccepted }

func checkJobAccepted(db statedb.DB, w write.Write, p JobAccepted) error {
	b, j, err := reported(db, w, p.JobRef, "accepted", jobs.Scheduled)
	if err != nil {
		return err
	}
	if j.paused {
		return fmt.Errorf("%w: dispatch of queue %q is paused", write.ErrInvalid, j.queueKey)
	}
	if a, there := agentNamed(db, p.Organization, AgentName(p.Organization, w.Actor)); there {
		return a.takes(b, j, w.At)
	}
	return nil
}

func applyJobAccepted(tx statedb.Tx, w write.Write, p JobAccepted) {
	b, j := p.checked(tx)
	a, there := agentNamed(tx.DB, p.Organization, AgentName(p.Organization, w.Actor))
	tx.Exec(`UPDATE jobs SET accepted_at = ?, agent_id = iif(?, ?, NULL) WHERE id = ?`, statedb.FormatTime(w.At), there, a.id, j.id)
	id := runnerJob(j.id)
	runners.Take(tx, w.At, id)
	if due, ok := runners.Of[Outcome](tx.DB, id); ok && due.Outcome != nil && due.Outcome.ending().neverRan() {
		runners.Start(tx, w.At, id) // nobody will say that it did
	}
	derive(tx, w, b.id, cause{jobs: []int64{j.id}})
}

// JobStarted is an agent beginning a job that it took.
type JobStarted struct{ JobRef }

// WriteType implements write.Payload.
func (JobStarted) WriteType() write.Type { return TypeJobStarted }

func checkJobStarted(db statedb.DB, w write.Write, p JobStarted) error {
	_, _, err := reported(db, w, p.JobRef, "started", jobs.Accepted)
	return err
}

func applyJobStarted(tx statedb.Tx, w write.Write, p JobStarted) {
	p.report(tx, w, `started_at = ?, (uploads_env, unblocker_id) = (SELECT uploads_env, unblocker_id FROM builds WHERE id = jobs.build_id)`, statedb.FormatTime(w.At))
}

// JobLogWritten is a job that runs writing to its log: what it wrote since the last
// time it was told. The bytes are kept as they are, with the codes for colours, the
// agent's timestamps and the marks of groups in them.
type JobLogWritten struct {
	JobRef

	Log blob.Content `json:"log"`
}

// WriteType implements write.Payload.
func (JobLogWritten) WriteType() write.Type { return TypeJobLogWritten }

// Blobs implements blob.Namer.
func (p JobLogWritten) Blobs() []blob.Ref { return []blob.Ref{p.Log.Ref} }

func checkJobLogWritten(db statedb.DB, w write.Write, p JobLogWritten) error {
	_, j, err := reported(db, w, p.JobRef, "writing a log", working()...)
	if err != nil {
		return err
	}
	if p.Log.Digest == "" {
		return fmt.Errorf("%w: there is no log", write.ErrInvalid)
	}
	return checkLog(db, j.log, p.Log)
}

func applyJobLogWritten(tx statedb.Tx, w write.Write, p JobLogWritten) {
	_, j := p.checked(tx)
	addLog(tx, w, j.id, p.Log)
}

func addLog(tx statedb.Tx, w write.Write, job int64, log blob.Content) {
	tx.Exec(`INSERT INTO log_parts (id, job_id, digest, size, written_at) VALUES (?, ?, ?, ?, ?)`, w.Seq, job, string(log.Digest), log.Size, statedb.FormatTime(w.At))
	tx.Exec(`UPDATE jobs SET log_size = log_size + ? WHERE id = ?`, log.Size, job)
}

// checkLog refuses what a job can't add to its log, of which there are so many bytes.
func checkLog(db statedb.DB, there int64, log blob.Content) error {
	if err := checkContent(db, log); err != nil {
		return err
	}
	if there+log.Size > MaxLog { // "Pipelines cancels jobs whose logs exceed the per-job limit"
		return fmt.Errorf("%w: %w: a log over 1,024 MiB, which cancels its job", write.ErrInvalid, orgdomain.ErrNotImplemented)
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

// WriteType implements write.Payload.
func (JobFinished) WriteType() write.Type { return TypeJobFinished }

// Blobs implements blob.Namer.
func (p JobFinished) Blobs() []blob.Ref {
	if p.Log == nil {
		return nil
	}
	return []blob.Ref{p.Log.Ref}
}

func checkJobFinished(db statedb.DB, w write.Write, p JobFinished) error {
	from := working()
	if p.Ending().neverRan() {
		from = append(from, jobs.Accepted)
	}
	_, j, err := reported(db, w, p.JobRef, "finished", from...)
	if err != nil {
		return err
	}
	if err := p.Ending().check(); err != nil {
		return err
	}
	if p.Log != nil {
		if err := checkLog(db, j.log, *p.Log); err != nil {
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

func applyJobFinished(tx statedb.Tx, w write.Write, p JobFinished) {
	b, j := p.checked(tx)
	if p.Log != nil {
		addLog(tx, w, j.id, *p.Log)
	}
	b.end(tx, w, j, p.Ending())
}
