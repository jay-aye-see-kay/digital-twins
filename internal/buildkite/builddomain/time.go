package builddomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

func settingsOf(db projection.DB, organization string) Settings {
	s := DefaultSettings()
	db.Get(`SELECT default_timeout, maximum_timeout, expiry, lifetime FROM timeouts WHERE organization_id = (SELECT id FROM organizations WHERE slug = ?)`, []any{organization},
		&s.Timeouts.Default, &s.Timeouts.Maximum, &s.Expiry, &s.Lifetime)
	return s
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

func (p TimeoutsSet) check(d state, ev eventlog.Event) error {
	if ev.Actor == eventlog.HarnessActor {
		if err := orgdomain.RequireOrganization(d.DB, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	} else if err := orgdomain.RequireAdministrator(d.DB, ev, p.Organization); err != nil {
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

func (p TimeoutsSet) apply(tx projection.Tx, _ eventlog.Event) {
	s := p.over(settingsOf(tx.DB, p.Organization))
	tx.Exec(`INSERT OR REPLACE INTO timeouts (organization_id, default_timeout, maximum_timeout, expiry, lifetime) SELECT id, ?, ?, ?, ? FROM organizations WHERE slug = ?`,
		s.Timeouts.Default, s.Timeouts.Maximum, s.Expiry, s.Lifetime, p.Organization)
}

// over is the settings once these are set.
func (p TimeoutsSet) over(s Settings) Settings {
	for _, one := range []struct{ to, from *int }{{&s.Timeouts.Default, p.Default}, {&s.Timeouts.Maximum, p.Maximum}, {&s.Expiry, p.Expiry}, {&s.Lifetime, p.Lifetime}} {
		if one.from != nil {
			*one.to = *one.from
		}
	}
	return s
}

// deadline is what time alone brings on of a build, and when: to one of its jobs, by what that
// is doing, or to the build itself, whose lifetime ends.
type deadline struct {
	at    time.Time
	comes bool
	job   *int // its number
	order int  // of deadlines at one second a lesser comes first: so a job that expires as its build's lifetime ends has failed it (twin)
}

// before is whether it is to come before another of the build's. Of several jobs' that are
// alike the first job's in the build does.
func (d deadline) before(o deadline) bool {
	return d.comes && (!o.comes || d.at.Before(o.at) || d.at.Equal(o.at) && (o.job == nil || d.order < o.order))
}

// deadline is what time alone brings on of a job that does something by now.
func (r jobRow) deadline(now jobs.State) (d deadline) {
	since := func(text string) time.Time {
		at, err := projection.ParseTime(text)
		if err != nil {
			panic(err)
		}
		return at
	}
	switch d = (deadline{comes: true, job: &r.number}); {
	case now == jobs.TimingOut:
		d.at = since(*r.timedOutAt).Add(StopGrace)
	case now == jobs.Running && r.timeout > 0:
		d.at, d.order = MinutesAfter(since(*r.startedAt), r.timeout), 1
	case now == jobs.Scheduled:
		d.at, d.order = MinutesAfter(since(r.created), r.expiry), 2
	default:
		return deadline{}
	}
	return d
}

// deadlines are what time alone brings on: each build has what comes first of it.
func deadlines(db projection.DB, _ time.Time, offer func(time.Time, func() eventlog.Draft) bool) {
	for i := 0; ; i++ {
		var (
			build int64
			at    time.Time
		)
		if !db.Get(`SELECT id, due_at FROM builds WHERE due_at IS NOT NULL ORDER BY due_at, id LIMIT 1 OFFSET ?`, []any{i}, &build, projection.ScanTime(&at)) ||
			!offer(at, func() eventlog.Draft { return overdue(db, build) }) {
			return
		}
	}
}

// overdue is what the build's deadline brings on.
func overdue(db projection.DB, build int64) eventlog.Draft {
	var (
		ref   JobRef
		doing jobs.State
	)
	db.Get(`SELECT `+buildName+`, b.due_job, coalesce(j.state, '') FROM builds b`+ofBuild+` LEFT JOIN jobs j ON j.build_id = b.id AND j.number = b.due_job WHERE b.id = ?`,
		[]any{build}, append(names(&ref.BuildRef), &ref.Job, &doing)...)
	draft := eventlog.Draft{Actor: eventlog.HarnessActor}
	switch doing { //nolint:exhaustive // time does nothing to the others
	case jobs.Running:
		draft.Payload = JobTimedOut{ref}
	case jobs.Scheduled:
		draft.Payload = JobExpired{ref}
	case jobs.TimingOut:
		draft.Payload = stopped(ref)
	default:
		draft.Payload = BuildLifetimeReached{ref.BuildRef}
	}
	return draft
}

// ages is whether the end of its lifetime still does something to the build.
func ages(now jobs.BuildState) bool {
	switch now {
	case jobs.BuildScheduled, jobs.BuildRunning, jobs.BuildFailing, jobs.BuildBlocked:
		return true
	case jobs.BuildPassed, jobs.BuildFailed, jobs.BuildNotRun, jobs.BuildCanceling, jobs.BuildCanceled:
	}
	return false
}

// past is whether the build has reached its maximum lifetime.
func (b build) past(at time.Time) bool { return !at.Before(b.lifetime) }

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

func (p JobTimedOut) check(d state, ev eventlog.Event) error {
	_, j, err := p.find(d.DB)
	if err != nil {
		return err
	}
	return comes(ev, MinutesAfter(j.started, j.timeout), j.state == jobs.Running && j.timeout > 0)
}

func (p JobTimedOut) apply(tx projection.Tx, ev eventlog.Event) {
	p.report(tx, ev, `timed_out_at = ?`, projection.FormatTime(ev.At))
}

// JobExpired is a job that nobody has taken for so long that Buildkite gives it up.
type JobExpired struct{ JobRef }

// EventType implements eventlog.Payload.
func (JobExpired) EventType() eventlog.Type { return TypeJobExpired }

func (p JobExpired) check(d state, ev eventlog.Event) error {
	_, j, err := p.find(d.DB)
	if err != nil {
		return err
	}
	return comes(ev, j.expires, j.state == jobs.Scheduled)
}

func (p JobExpired) apply(tx projection.Tx, ev eventlog.Event) { p.report(tx, ev, `expired = 1`) }

// BuildLifetimeReached is a build that isn't over reaching its maximum lifetime.
type BuildLifetimeReached struct{ BuildRef }

// EventType implements eventlog.Payload.
func (BuildLifetimeReached) EventType() eventlog.Type { return TypeBuildLifetimeReached }

func (p BuildLifetimeReached) check(d state, ev eventlog.Event) error {
	b, err := p.find(d.DB)
	if err != nil {
		return err
	}
	return comes(ev, b.lifetime, ages(b.state))
}

func (p BuildLifetimeReached) apply(tx projection.Tx, ev eventlog.Event) {
	b := p.checked(tx)
	if Closes(b.state, b.rest) {
		tx.Exec(`UPDATE builds SET closed = 1 WHERE id = ?`, b.id)
	} else {
		tx.Exec(cancelBuild, projection.FormatTime(ev.At), string(ReasonLifetime), b.id)
	}
	derive(tx, ev, b.id, cause{})
}

// Closes says whether a build that reaches its lifetime ends as its blocked_state has it,
// and isn't cancelled: a blocked one whose REST state isn't running.
func Closes(state jobs.BuildState, rest string) bool {
	return state == jobs.BuildBlocked && rest != string(jobs.BuildRunning)
}
