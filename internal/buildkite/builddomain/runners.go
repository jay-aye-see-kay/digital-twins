package builddomain

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
func (o Outcome) check(d *Domain) error {
	if err := o.ending().check(); err != nil {
		return err
	}
	if o.ending().neverRan() && len(o.Uploads)+len(o.Artifacts) > 0 {
		return fmt.Errorf("%w: a job that never ran, as %s says, uploads nothing", eventlog.ErrInvalid, o.SignalReason)
	}
	if o.Log != nil {
		if err := d.checkLog(&job{}, *o.Log); err != nil {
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
func (o Outcome) leaves(n int, r JobRef) eventlog.Payload {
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
	if o.Log != nil && o.Log.Inline() && o.Log.Size+int64(len(words)) <= blob.InlineMax {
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

// checkRule refuses a rule whose outcome no job can have.
func (d *Domain) checkRule(r runners.Rule[Outcome]) error {
	if r.Outcome == nil {
		return nil
	}
	return r.Outcome.check(d)
}

// whyNot says why Buildkite wouldn't have what is due of a job now (could).
func (d *Domain) whyNot(due runners.Due[Outcome]) string {
	from, ok := d.could(due)
	b, j := d.byID(due.Job)
	switch {
	case ok && !from.After(due.At):
		return ""
	case j.now.State != jobs.Scheduled && j.now.State != jobs.Accepted:
		return "the job is " + string(j.now.State)
	case j.queue != "" && d.pipes.Dispatch(b.cluster).Queues[j.queue]:
		return fmt.Sprintf("dispatch of queue %q is paused", j.queue)
	case ok:
		return "every agent that could take it is paused until " + from.Format(time.RFC3339)
	}
	return fmt.Sprintf("no agent %q that could take it is connected and free", due.Runner)
}

// Runners is the domain of the runner rules, which the log needs beside this one.
func (d *Domain) Runners() *runners.Domain[Outcome] { return d.rules }

// id is the job's to the runner rules.
func (b *build) id(j *job) string { return strconv.Itoa(b.order) + "/" + strconv.Itoa(j.number) }

func (d *Domain) byID(id string) (*build, *job) {
	order, number, _ := strings.Cut(id, "/")
	at, _ := strconv.Atoi(order)
	n, _ := strconv.Atoi(number)
	b := d.all[at-1]
	return b, b.made[n]
}

// tell has the runner rules know of a build's jobs that could be run, that run, that are to
// stop and that are over. One that was scheduled and has to wait again, as an upload can have
// it, keeps its rule, and is passed over until it is scheduled (could).
func (d *Domain) tell(b *build) {
	var wait []runners.Job
	for _, j := range b.list {
		switch s := j.now.State; {
		case s == jobs.Scheduled && !j.offered:
			j.offered = true
			wait = append(wait, d.offer(b, j))
		case !j.offered:
		case s == jobs.Running:
			d.rules.Start(d.last, b.id(j))
		case s == jobs.Canceling || s == jobs.TimingOut:
			d.rules.Stop(d.last, b.id(j))
		case s.Over() || s == jobs.WaitingFailed || s == jobs.BlockedFailed:
			d.withdraw(b, j)
		}
	}
	d.rules.Wait(d.last, wait...)
}

func (d *Domain) withdraw(b *build, j *job) {
	if j.offered {
		j.offered = false
		d.rules.Over(b.id(j))
	}
}

// offer is a job as the runner rules match it. "1. Job priority in descending order … 2. Date
// and time scheduled … 3. Upload order in pipeline, first to last. 4. Internal id".
func (d *Domain) offer(b *build, j *job) runners.Job {
	out := runners.Job{ID: b.id(j), Order: fmt.Sprintf("%020d %012d %s", j.scheduled.Unix(), b.order, j.place)}
	if j.step.Command.Priority != nil {
		out.Priority = *j.step.Command.Priority
	}
	for _, name := range []string{j.step.Key, j.step.Label} {
		if name != "" {
			out.Names = append(out.Names, name)
		}
	}
	for _, rule := range j.step.Command.Agents {
		if tag, _, _ := strings.Cut(rule, "="); tag != tagQueue || j.queue == "" {
			out.Labels = append(out.Labels, rule)
		}
	}
	if j.queue != "" {
		out.Labels = append(out.Labels, tagQueue+"="+j.queue)
	}
	organization, slug, _ := d.pipes.Named(b.pipeline)
	out.Labels = append(out.Labels, "organization="+organization, "pipeline="+slug, "branch="+b.asked.Branch, "retry="+strconv.Itoa(j.attempt))
	return out
}

// did notes that a job has left the next of what its rule says, whoever told it.
func (d *Domain) did(b *build, j *job, r JobRef, p eventlog.Payload) {
	due, ok := d.rules.Of(b.id(j))
	if ok && due.Ends && reflect.DeepEqual(due.Outcome.leaves(j.left, r), p) {
		j.left++
	}
}

// now is the time of the last event that has a say in who can run what.
func (d *Domain) now() time.Time {
	if at := d.pipes.Last(); at.After(d.last) {
		return at
	}
	return d.last
}

// could is whether Buildkite would have the runner rules' next event of a job, and when: a
// job isn't given out by a paused queue, nor to an agent that can't take it.
func (d *Domain) could(due runners.Due[Outcome]) (time.Time, bool) {
	b, j := d.byID(due.Job)
	switch {
	case due.Ends || j.now.State == jobs.Accepted:
		return due.At, true
	case j.now.State != jobs.Scheduled || j.queue != "" && d.pipes.Dispatch(b.cluster).Queues[j.queue]:
		return time.Time{}, false
	case due.Runner == "":
		return due.At, true
	}
	a, from := d.pick(b, j, due)
	return from, a != nil
}

// pick is the connected agent that a job is given to, of those whose name the rule has: the
// one that is free first, and of several the best.
func (d *Domain) pick(b *build, j *job, due runners.Due[Outcome]) (best *agent, from time.Time) {
	better := d.preference(b, j)
	for _, a := range d.roster {
		if d.busy(a) || !runners.Like(due.Runner, a.name) || a.unsuited(b, j) != "" {
			continue
		}
		free := due.At
		if a.pausedUntil.After(free) {
			free = a.pausedUntil
		}
		if best == nil || free.Before(from) || free.Equal(from) && better(a, best) < 0 {
			best, from = a, free
		}
	}
	return best, from
}

// preference orders two agents that could both have a job. "Agent priority is the primary
// factor", none is last, and then come those "that have most recently completed jobs
// successfully". A retry goes to "the agent that has most recently finished a job", or first
// of all to another than the last attempt's if its queue prefers that. How these three go
// together is believed.
func (d *Domain) preference(b *build, j *job) func(x, y *agent) int {
	retry := j.attempt > 0
	different := retry && j.before != nil && d.pipes.PrefersDifferent(b.cluster, j.queue)
	first := func(x, y bool) int { // the one of which it is true
		switch {
		case x == y:
			return 0
		case x:
			return -1
		}
		return 1
	}
	return func(x, y *agent) int {
		if different && (x == j.before) != (y == j.before) {
			return first(y == j.before, x == j.before)
		}
		if order := first(x.priority != nil, y.priority != nil); order != 0 {
			return order
		}
		if x.priority != nil && *x.priority != *y.priority {
			return cmp.Compare(*y.priority, *x.priority)
		}
		if retry {
			return cmp.Compare(y.finished, x.finished)
		}
		return cmp.Compare(y.succeeded, x.succeeded)
	}
}

// ruled is the next thing that a runner rule has a job do.
func (d *Domain) ruled(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	due, ok := d.rules.Next(d.now(), func(due runners.Due[Outcome]) (time.Time, bool) {
		from, could := d.could(due)
		due.At = from
		return from, could && !skip(from, d.does(due))
	})
	if !ok {
		return time.Time{}, eventlog.Draft{}, false
	}
	return due.At, d.does(due), true
}

// does is the event that has a job do what is due of it, which it could.
func (d *Domain) does(due runners.Due[Outcome]) eventlog.Draft {
	b, j := d.byID(due.Job)
	named, _ := d.refOf(b)
	ref := JobRef{BuildRef: named, Job: &j.number}
	actor := eventlog.HarnessActor
	if j.agent != nil {
		actor = j.agent.actor
	}
	draft := eventlog.Draft{Actor: actor}
	switch {
	case due.Stopped:
		draft.Payload = stopped(ref)
	case due.Ends:
		end := due.Outcome.finished(ref)
		if end.Log != nil && j.log+end.Log.Size > MaxLog { // with what somebody else told of it
			end.Log = nil
		}
		draft.Payload = end
		if next := due.Outcome.leaves(j.left, ref); next != nil {
			draft.Payload = next
			if err := d.Check(eventlog.Event{At: due.At, Actor: actor, Payload: next}); err != nil {
				draft.Payload = due.Outcome.failure(ref, err)
			}
		}
	case j.now.State == jobs.Accepted:
		draft.Payload = JobStarted{ref}
	default:
		if due.Runner != "" {
			a, _ := d.pick(b, j, due)
			draft.Actor = a.actor
		}
		draft.Payload = JobAccepted{ref}
	}
	return draft
}

// gone is a pipeline that was deleted, with all its jobs.
func (d *Domain) gone(pipeline int) {
	for _, b := range d.builds[pipeline] {
		for _, j := range b.list {
			d.withdraw(b, j)
		}
	}
}

// connected puts an agent among those that are, in the order they came.
func (d *Domain) connected(a *agent) {
	d.agents[a.actor] = a
	d.roster = append(d.roster, a)
}

func (d *Domain) disconnected(a *agent) {
	delete(d.agents, a.actor)
	d.roster = slices.DeleteFunc(d.roster, func(o *agent) bool { return o == a })
}
