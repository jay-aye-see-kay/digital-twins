package builddomain

import (
	"database/sql"
	"fmt"
	"reflect"
	"strconv"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Outcome is how a runner rule has a job end, and what the job leaves by then
// (docs/buildkite.md, "Rules that run jobs"): its uploads, then its artifacts, and then its
// end, with the log, in one second.
type Outcome struct {
	// ExitStatus is -1 to 255, and has to be said. With Signal and SignalReason it is
	// JobFinished's.
	ExitStatus   *int   `json:"exit_status"`
	Signal       string `json:"signal,omitempty"`
	SignalReason string `json:"signal_reason,omitempty"`
	// Log is all of the job's log, as its text or by its digest.
	Log *blob.Content `json:"log,omitempty"`
	// Uploads are steps that the job adds to its build, a document each.
	Uploads []OutcomeSteps `json:"uploads,omitempty"`
	// Artifacts are files that it leaves.
	Artifacts []OutcomeFile `json:"artifacts,omitempty"`
}

// OutcomeSteps is an upload of steps, as StepsUploaded has it.
type OutcomeSteps struct {
	Definition string `json:"definition"`
	Replace    bool   `json:"replace,omitempty"`
}

// OutcomeFile is a finished artifact, as ArtifactUploaded has it.
type OutcomeFile struct {
	Path     string        `json:"path"`
	MimeType string        `json:"mime_type"`
	Content  *blob.Content `json:"content"`
	SHA1Sum  string        `json:"sha1sum,omitempty"`
}

// Blobs implements blob.Namer.
func (o Outcome) Blobs() []blob.Ref {
	var out []blob.Ref
	if o.Log != nil {
		out = append(out, o.Log.Ref)
	}
	for _, f := range o.Artifacts {
		if f.Content != nil {
			out = append(out, f.Content.Ref)
		}
	}
	return out
}

func (o Outcome) ending() Ending {
	return Ending{Exit: o.ExitStatus, Signal: o.Signal, Reason: o.SignalReason}
}

// check refuses what no job can end with, as the rule is scripted. What depends on the
// build, such as whether a key is free in it, is only known as the job ends (failure).
func (o Outcome) check(d state) error {
	if err := o.ending().check(); err != nil {
		return err
	}
	if o.ending().neverRan() && len(o.Uploads)+len(o.Artifacts) > 0 {
		return fmt.Errorf("%w: a job that never ran, as %s says, uploads nothing", eventlog.ErrInvalid, o.SignalReason)
	}
	if o.Log != nil {
		if err := d.checkLog(0, *o.Log); err != nil {
			return err
		}
	}
	if len(o.Uploads) > MaxUploads {
		return fmt.Errorf("%w: a build has %d uploads at most", eventlog.ErrInvalid, MaxUploads)
	}
	for i, u := range o.Uploads {
		if _, reasons := steps.Read([]byte(u.Definition)); len(reasons) > 0 {
			return fmt.Errorf("%w: uploads[%d]: %s", eventlog.ErrInvalid, i, reasons[0])
		}
	}
	if len(o.Artifacts) > MaxArtifacts {
		return fmt.Errorf("%w: a job has %d artifacts at most", eventlog.ErrInvalid, MaxArtifacts)
	}
	for i, f := range o.Artifacts {
		if f.Content == nil {
			return fmt.Errorf("%w: artifacts[%d] has no content", eventlog.ErrInvalid, i)
		}
		if err := f.event(JobRef{}).checkFile(d); err != nil {
			return err
		}
	}
	return nil
}

func (f OutcomeFile) event(r JobRef) ArtifactUploaded {
	return ArtifactUploaded{JobRef: r, Path: f.Path, MimeType: f.MimeType, Content: f.Content, SHA1Sum: f.SHA1Sum}
}

// leaves is the nth thing that the job leaves before it ends, or nil.
func (o Outcome) leaves(n int, r JobRef) write {
	if n < len(o.Uploads) {
		return StepsUploaded{JobRef: r, Definition: o.Uploads[n].Definition, Replace: o.Uploads[n].Replace}
	}
	if n -= len(o.Uploads); n < len(o.Artifacts) {
		return o.Artifacts[n].event(r)
	}
	return nil
}

func (o Outcome) finished(r JobRef) JobFinished {
	return JobFinished{JobRef: r, ExitStatus: o.ExitStatus, Signal: o.Signal, SignalReason: o.SignalReason, Log: o.Log}
}

// failure is the end of a job that couldn't leave what its rule says, such as steps with a
// key that its build has: a script that stops at the first failure ends so, as
// "`buildkite-agent pipeline upload` exits non-zero". The log says why, since no answer to
// the harness can.
func (o Outcome) failure(r JobRef, why error) JobFinished {
	if *o.ExitStatus == 0 {
		o.ExitStatus = new(1)
	}
	words := "The runner rule's job could not upload: " + why.Error() + "\n"
	if o.Log != nil && o.Log.Brought() {
		words = string(o.Log.Data) + words
	}
	o.Log = new(blob.Text(words))
	return o.finished(r)
}

// stopped is the end of a job that was running as it was cancelled or timed out: "Terminated
// with signal SIGTERM (because the job timed out). Exit status -1".
func stopped(r JobRef) JobFinished {
	return JobFinished{JobRef: r, ExitStatus: new(ExitLost), Signal: "SIGTERM", SignalReason: ReasonCancel}
}

// ruledJob is a job that a runner rule has, and what names it by now.
type ruledJob struct {
	build
	job

	ref JobRef
}

func ofRule(db projection.DB, due runners.Due[Outcome]) (r ruledJob) {
	id, _ := strconv.ParseInt(due.Job, 10, 64) // as runnerJob has it
	db.Get(`SELECT `+buildName+`, j.number FROM jobs j JOIN builds b ON b.id = j.build_id`+ofBuild+` WHERE j.id = ?`, []any{id}, append(names(&r.ref.BuildRef), &r.ref.Job)...)
	var err error
	if r.build, r.job, err = r.ref.find(db); err != nil {
		panic(err)
	}
	return r
}

// could is whether Buildkite would have the runner rules' next write of a job, and from when: a
// job isn't given out by a paused queue, nor to an agent that can't take it. It is the same
// for all jobs of a lane (offer).
func (r ruledJob) could(db projection.DB, due runners.Due[Outcome]) (from time.Time, ok bool) {
	switch {
	case due.Ends || r.job.state == jobs.Accepted:
		return from, true
	case r.job.state != jobs.Scheduled || r.paused:
		return from, false
	case due.Runner == "":
		return from, true
	}
	_, from, ok = r.pick(db, due)
	return from, ok
}

// WhyNot says why Buildkite wouldn't have what is due of a job now, or nothing.
func WhyNot(db projection.DB, due runners.Due[Outcome]) string {
	r := ofRule(db, due)
	from, ok := r.could(db, due)
	switch {
	case ok && !from.After(due.At):
		return ""
	case r.job.state != jobs.Scheduled && r.job.state != jobs.Accepted:
		return "the job is " + string(r.job.state)
	case r.paused:
		return fmt.Sprintf("dispatch of queue %q is paused", r.queueKey)
	case ok:
		return "every agent that could take it is paused until " + from.Format(time.RFC3339)
	}
	return fmt.Sprintf("no agent %q that could take it is connected and free", due.Runner)
}

// idle is an agent with no job, and what of it decides which of several gets one.
type idle struct {
	id                  int64
	name                string
	tags                []string
	priority            *int
	finished, succeeded int64 // the numbers of the writes by which jobs of its ended last
	from                time.Time
}

// pick is the connected agent that a job is given to, of those whose name the rule has: the
// one that is free first, and of several the best.
func (r ruledJob) pick(db projection.DB, due runners.Due[Outcome]) (actor string, from time.Time, ok bool) {
	var before *int64 // who had the last attempt, where its queue has a retry go to another
	retry := db.Get(`SELECT iif(q.retry_agent_affinity = ?, s.agent_id, NULL) FROM jobs j JOIN jobs s ON s.id = j.retry_of LEFT JOIN queues q ON q.id = j.queue_id WHERE j.id = ?`,
		[]any{string(pipedomain.PreferDifferent), r.job.id}, &before)
	var best *idle
	for _, a := range projection.All(db, func(row *sql.Rows) (a idle, err error) {
		var paused *string
		err = row.Scan(&a.id, &a.name, projection.ScanJSON(&a.tags), &a.priority, &a.finished, &a.succeeded, &paused)
		if a.from = maybeTime(paused); a.from.Before(due.At) {
			a.from = due.At
		}
		return a, err //nolint:wrapcheck // All says what it is of
	}, `SELECT a.id, a.name, a.tags, a.priority, a.last_finished, a.last_succeeded, a.paused_until FROM agents a WHERE a.queue_id = ? AND `+here+` AND a.stopping_at IS NULL AND NOT `+busy+` ORDER BY a.id`, r.queue) {
		if runners.Like(due.Runner, a.name) && unmatched(a.tags, r.agents) == "" && (best == nil || a.from.Before(best.from) || a.from.Equal(best.from) && a.before(*best, retry, before)) {
			best = &a
		}
	}
	if best == nil {
		return "", from, false
	}
	return AgentActor(r.ref.Organization, best.name), best.from, true
}

// before is that an agent gets a job rather than another that could have it too. "Agent
// priority is the primary factor", none is last, and then come those "that have most recently
// completed jobs successfully". A retry goes to "the agent that has most recently finished a
// job", or first of all to another than had it last, if that is given. How these three go
// together is believed.
func (a idle) before(b idle, retry bool, had *int64) bool {
	if had != nil && (a.id == *had) != (b.id == *had) {
		return b.id == *had
	}
	if (a.priority != nil) != (b.priority != nil) {
		return a.priority != nil
	}
	if a.priority != nil && *a.priority != *b.priority {
		return *a.priority > *b.priority
	}
	if retry {
		return a.finished > b.finished
	}
	return a.succeeded > b.succeeded
}

// ruled offers what the runner rules have jobs do, each a write of whoever would report it.
func ruled(d state, until time.Time, offer func(time.Time, func() eventlog.Draft) bool) {
	runners.Next(d.DB, until, func(due runners.Due[Outcome]) (time.Time, bool) {
		if due.Ends { // whoever has the job says so
			return time.Time{}, true
		}
		return ofRule(d.DB, due).could(d.DB, due)
	},
		func(due runners.Due[Outcome]) bool {
			return offer(due.At, func() eventlog.Draft { return ofRule(d.DB, due).does(d, due) })
		})
}

// does is the write that has a job do what is due of it, which it could.
func (r ruledJob) does(d state, due runners.Due[Outcome]) eventlog.Draft {
	draft := eventlog.Draft{Actor: eventlog.HarnessActor}
	if r.agent != nil {
		var name string
		d.Get(`SELECT name FROM agents WHERE id = ?`, []any{*r.agent}, &name)
		draft.Actor = AgentActor(r.ref.Organization, name)
	}
	switch {
	case due.Stopped:
		draft.Payload = stopped(r.ref)
	case due.Ends:
		end := due.Outcome.finished(r.ref)
		if end.Log != nil && r.log+end.Log.Size > MaxLog { // with what somebody else told of it
			end.Log = nil
		}
		draft.Payload = end
		if next := due.Outcome.leaves(r.left, r.ref); next != nil {
			draft.Payload = next
			if err := next.check(d, eventlog.Event{At: due.At, Actor: draft.Actor, Payload: next}); err != nil {
				draft.Payload = due.Outcome.failure(r.ref, err)
			}
		}
	case r.job.state == jobs.Accepted:
		draft.Payload = JobStarted{r.ref}
	default:
		if due.Runner != "" {
			draft.Actor, _, _ = r.pick(d.DB, due)
		}
		draft.Payload = JobAccepted{r.ref}
	}
	return draft
}

// leaves notes that the job has left the next of what its rule says, whoever told it.
func (j job) leaves(tx projection.Tx, r JobRef, p eventlog.Payload) {
	due, ok := runners.Of[Outcome](tx.DB, runnerJob(j.id))
	if ok && due.Ends && due.Outcome != nil && reflect.DeepEqual(due.Outcome.leaves(j.left, r), p) {
		tx.Exec(`UPDATE jobs SET rule_left = rule_left + 1 WHERE id = ?`, j.id)
	}
}
