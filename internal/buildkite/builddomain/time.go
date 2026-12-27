package builddomain

import (
	"container/heap"
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of time.
const (
	TypeTimeoutsSet          eventlog.Type = "timeouts_set"
	TypeJobTimedOut          eventlog.Type = "job_timed_out"
	TypeJobExpired           eventlog.Type = "job_expired"
	TypeBuildLifetimeReached eventlog.Type = "build_lifetime_reached"
)

// MaxWait is how long a job waits for an agent, and a build lives, in minutes: 30 days,
// which an organisation can have less of and not more.
const MaxWait = 30 * 24 * 60

// StopGrace is what "the agent allows … by default for the process to handle the cancel
// signal before forcefully killing it". A job that timed out ends then, if nobody has said
// how it did.
const StopGrace = 10 * time.Second

// MinutesAfter is a time some minutes later. A timeout can be longer than a
// time.Duration holds, and end past the years that a log can: that never comes.
func MinutesAfter(t time.Time, minutes int) time.Time {
	return time.Unix(t.Unix()+int64(minutes)*60, 0).UTC()
}

// Settings are an organisation's, in minutes.
type Settings struct {
	Timeouts pipedomain.Timeouts
	Expiry   int // of a job that nobody takes, from when it was made
	Lifetime int // of a build
}

// DefaultSettings are those of an organisation that has changed none.
func DefaultSettings() Settings { return Settings{Expiry: MaxWait, Lifetime: MaxWait} }

func (d *Domain) settingsOf(organization string) Settings {
	if s, ok := d.settings[organization]; ok {
		return s
	}
	return DefaultSettings()
}

// TimeoutsSet is an administrator setting the organisation's timeouts, or Buildkite its
// builds' lifetime. One left out stays as it is. They are for what is made from then on.
type TimeoutsSet struct {
	Organization string `json:"organization"`
	// Default and Maximum are for the commands of all its pipelines.
	Default *int `json:"default_command_step_timeout,omitempty"`
	Maximum *int `json:"maximum_command_step_timeout,omitempty"`
	// Expiry is for a job that nobody takes, and Lifetime for a build: "your
	// organization's limit can be lowered by contacting support".
	Expiry   *int `json:"scheduled_job_expiry,omitempty"`
	Lifetime *int `json:"maximum_build_lifetime,omitempty"`
}

// EventType implements eventlog.Payload.
func (TimeoutsSet) EventType() eventlog.Type { return TypeTimeoutsSet }

func (p TimeoutsSet) check(d *Domain, ev eventlog.Event) error {
	if ev.Actor == eventlog.HarnessActor {
		if err := d.org.RequireOrganization(p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	} else if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // as above
	} else if p.Lifetime != nil {
		return fmt.Errorf("%w: only the harness sets a lifetime, as Buildkite's support does", eventlog.ErrNotAllowed)
	}
	set := false
	for _, one := range []struct {
		name    string
		minutes *int
		most    int
	}{
		{"default_command_step_timeout", p.Default, steps.MaxInteger}, {"maximum_command_step_timeout", p.Maximum, steps.MaxInteger},
		{"scheduled_job_expiry", p.Expiry, MaxWait}, {"maximum_build_lifetime", p.Lifetime, MaxWait},
	} {
		if one.minutes == nil {
			continue
		}
		set = true
		if *one.minutes < 1 || *one.minutes > one.most {
			return fmt.Errorf("%w: %s is 1 to %d minutes", eventlog.ErrInvalid, one.name, one.most)
		}
	}
	if !set {
		return fmt.Errorf("%w: no timeout is given", eventlog.ErrInvalid)
	}
	return nil
}

func (p TimeoutsSet) apply(d *Domain, _ eventlog.Event) {
	d.settings[p.Organization] = p.Over(d.settingsOf(p.Organization))
}

// Over is the settings after the event.
func (p TimeoutsSet) Over(s Settings) Settings {
	for _, one := range []struct{ to, from *int }{{&s.Timeouts.Default, p.Default}, {&s.Timeouts.Maximum, p.Maximum}, {&s.Expiry, p.Expiry}, {&s.Lifetime, p.Lifetime}} {
		if one.from != nil {
			*one.to = *one.from
		}
	}
	return s
}

// deadline is what time alone brings on next of a build, and when.
type deadline struct {
	at   time.Time
	what brings
	job  *job // which it is about, but for a lifetime
}

// brings is what time does. Of deadlines at one second the first here comes first: so a job
// that expires as its build's lifetime ends has failed it (twin).
type brings int

const (
	nothing brings = iota
	stop           // of a job that timed out, and says nothing
	timeout
	expiry
	lifetime
)

// next is the build's first deadline, and of several jobs' at one second the first job's in
// the build. Those that skip says are left out, if it isn't nil.
func (b *build) next(skip func(deadline) bool) deadline {
	var first deadline
	offer := func(at time.Time, what brings, j *job) {
		one := deadline{at, what, j}
		if (first.what == nothing || at.Before(first.at) || what < first.what && at.Equal(first.at)) && (skip == nil || !skip(one)) {
			first = one
		}
	}
	for _, j := range b.list {
		switch j.now.State { //nolint:exhaustive // time does nothing to the others
		case jobs.TimingOut:
			offer(j.timedOut.Add(StopGrace), stop, j)
		case jobs.Running:
			if minutes := j.step.Command.Timeout; minutes > 0 {
				offer(MinutesAfter(j.started, minutes), timeout, j)
			}
		case jobs.Scheduled:
			offer(j.expires, expiry, j)
		}
	}
	if b.ages() {
		offer(b.lifetime, lifetime, nil)
	}
	return first
}

// draft is the deadline's event as Buildkite makes it.
func (d deadline) draft(b BuildRef) eventlog.Draft {
	return eventlog.Draft{Actor: eventlog.HarnessActor, Payload: d.event(b)}
}

// event is the deadline's, of a build by its name now.
func (d deadline) event(b BuildRef) eventlog.Payload {
	if d.what == lifetime {
		return BuildLifetimeReached{b}
	}
	ref := JobRef{BuildRef: b, Job: &d.job.number}
	switch d.what {
	case timeout:
		return JobTimedOut{ref}
	case expiry:
		return JobExpired{ref}
	case stop, lifetime, nothing:
	}
	// "Terminated with signal SIGTERM (because the job timed out). Exit status -1"
	return JobFinished{JobRef: ref, ExitStatus: new(-1), Signal: "SIGTERM", SignalReason: ReasonCancel}
}

// ages is whether the end of its lifetime still does something to the build.
func (b *build) ages() bool {
	switch b.now.State {
	case jobs.BuildScheduled, jobs.BuildRunning, jobs.BuildFailing, jobs.BuildBlocked:
		return true
	case jobs.BuildPassed, jobs.BuildFailed, jobs.BuildNotRun, jobs.BuildCanceling, jobs.BuildCanceled:
	}
	return false
}

// past is whether the build has reached its maximum lifetime.
func (b *build) past(at time.Time) bool { return !at.Before(b.lifetime) }

// line is the builds that have a deadline, the soonest first: container/heap's.
type line []*build

func (l *line) Len() int { return len(*l) }
func (l *line) Less(i, j int) bool {
	a, b := (*l)[i], (*l)[j]
	if !a.due.at.Equal(b.due.at) {
		return a.due.at.Before(b.due.at)
	}
	return a.order < b.order
}
func (l *line) Swap(i, j int) {
	(*l)[i], (*l)[j] = (*l)[j], (*l)[i]
	(*l)[i].place, (*l)[j].place = i, j
}
func (l *line) Push(v any) {
	if b, ok := v.(*build); ok {
		b.place = len(*l)
		*l = append(*l, b)
	}
}
func (l *line) Pop() any {
	last := (*l)[len(*l)-1]
	*l, last.place = (*l)[:len(*l)-1], -1
	return last
}

// derive works out again what a build and its jobs are doing, and what time brings on.
func (d *Domain) derive(b *build) {
	b.derive()
	d.tell(b)
	b.due = b.next(nil)
	switch waits := b.due.what != nothing; {
	case b.place >= 0 && waits:
		heap.Fix(&d.line, b.place)
	case b.place >= 0:
		heap.Remove(&d.line, b.place)
	case waits:
		heap.Push(&d.line, b)
	}
}

var _ eventlog.Waker = (*Domain)(nil)

// Wake implements eventlog.Waker. What a runner rule has a job do at a second comes before
// what time brings on at it: a job that ends as its timeout does has made it (twin).
func (d *Domain) Wake(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	at, draft, ok := d.deadline(skip)
	if due, does, rule := d.ruled(skip); rule && (!ok || !due.After(at)) {
		return due, does, true
	}
	return at, draft, ok
}

// deadline is what time brings on next. Builds that went with their pipeline leave the line
// here, as nothing else can tell them from the others.
func (d *Domain) deadline(skip eventlog.Skip) (time.Time, eventlog.Draft, bool) {
	for len(d.line) > 0 {
		b := d.line[0]
		if ref, there := d.refOf(b); there {
			if draft := b.due.draft(ref); !skip(b.due.at, draft) {
				return b.due.at, draft, true
			}
			return d.behind(skip)
		}
		heap.Pop(&d.line)
	}
	return time.Time{}, eventlog.Draft{}, false
}

// behind is the deadline that comes next once those that skip says are left out: a look at
// every build, as the line has only the first of each.
func (d *Domain) behind(skip eventlog.Skip) (at time.Time, next eventlog.Draft, ok bool) {
	var first *build
	for _, b := range d.line {
		ref, there := d.refOf(b)
		if !there {
			continue
		}
		due := b.next(func(one deadline) bool { return skip(one.at, one.draft(ref)) })
		if due.what != nothing && (!ok || due.at.Before(at) || due.at.Equal(at) && b.order < first.order) {
			first, at, next, ok = b, due.at, due.draft(ref), true
		}
	}
	return at, next, ok
}

// ownAlone refuses somebody who tells what only Buildkite does.
func ownAlone(ev eventlog.Event) error {
	if ev.Actor == eventlog.HarnessActor {
		return nil
	}
	return fmt.Errorf("%w: %s is Buildkite's own doing, and so the harness's to tell", eventlog.ErrNotAllowed, ev.Type())
}

// comes refuses a deadline that isn't one, or hasn't come.
func comes(ev eventlog.Event, from time.Time, ok bool) error {
	switch {
	case !ok:
		return fmt.Errorf("%w: there is no %s to come", eventlog.ErrInvalid, ev.Type())
	case ev.At.Before(from):
		return fmt.Errorf("%w: %s comes at %s, by itself", eventlog.ErrInvalid, ev.Type(), from.Format(time.RFC3339))
	}
	return ownAlone(ev)
}

// JobTimedOut is a job having run for as long as it may. Its agent is told to stop it, and
// what it then reports is how the job ended; if it reports nothing, the job ends after
// StopGrace.
type JobTimedOut struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobTimedOut) EventType() eventlog.Type { return TypeJobTimedOut }

func (p JobTimedOut) check(d *Domain, ev eventlog.Event) error {
	_, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	if j.now.State != jobs.Running || j.step.Command.Timeout == 0 {
		return comes(ev, time.Time{}, false)
	}
	return comes(ev, MinutesAfter(j.started, j.step.Command.Timeout), true)
}

func (p JobTimedOut) apply(d *Domain, ev eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.TimedOut, j.timedOut = true, ev.At })
}

// JobExpired is a job that nobody has taken for so long that Buildkite gives it up.
type JobExpired struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobExpired) EventType() eventlog.Type { return TypeJobExpired }

func (p JobExpired) check(d *Domain, ev eventlog.Event) error {
	_, j, err := d.job(p.JobRef)
	if err != nil {
		return err
	}
	return comes(ev, j.expires, j.now.State == jobs.Scheduled)
}

func (p JobExpired) apply(d *Domain, _ eventlog.Event) {
	d.report(p.JobRef, func(_ *build, j *job) { j.report.Expired = true })
}

// BuildLifetimeReached is a build that isn't over reaching its maximum lifetime.
type BuildLifetimeReached struct{ BuildRef }

// EventType implements eventlog.Payload.
func (BuildLifetimeReached) EventType() eventlog.Type { return TypeBuildLifetimeReached }

func (p BuildLifetimeReached) check(d *Domain, ev eventlog.Event) error {
	b, err := d.build(p.BuildRef)
	if err != nil {
		return err
	}
	return comes(ev, b.lifetime, b.ages())
}

func (p BuildLifetimeReached) apply(d *Domain, _ eventlog.Event) {
	if b, err := d.build(p.BuildRef); err == nil {
		b.told.Closed = Closes(b.now.State, b.now.REST())
		b.told.Canceled = !b.told.Closed
		d.derive(b)
	}
}

// Closes says whether a build that reaches its lifetime ends as its blocked_state has it,
// and isn't cancelled: a blocked one whose REST state isn't running.
func Closes(state jobs.BuildState, rest string) bool {
	return state == jobs.BuildBlocked && rest != string(jobs.BuildRunning)
}
