package builddomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of time.
const (
	TypeTimeoutsSet          write.Type = "timeouts_set"
	TypeJobTimedOut          write.Type = "job_timed_out"
	TypeJobExpired           write.Type = "job_expired"
	TypeBuildLifetimeReached write.Type = "build_lifetime_reached"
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

func settingsOf(db statedb.DB, organization string) Settings {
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

// WriteType implements write.Payload.
func (TimeoutsSet) WriteType() write.Type { return TypeTimeoutsSet }

func checkTimeoutsSet(db statedb.DB, w write.Write, p TimeoutsSet) error {
	if w.Actor == write.HarnessActor {
		if err := orgdomain.RequireOrganization(db, p.Organization); err != nil {
			return err //nolint:wrapcheck // it says what it is
		}
	} else if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return err //nolint:wrapcheck // as above
	} else if p.Lifetime != nil {
		return fmt.Errorf("%w: only the harness sets a lifetime, as Buildkite's support does", write.ErrNotAllowed)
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
			return fmt.Errorf("%w: %s is 1 to %d minutes", write.ErrInvalid, one.name, one.most)
		}
	}
	if !set {
		return fmt.Errorf("%w: no timeout is given", write.ErrInvalid)
	}
	return nil
}

func applyTimeoutsSet(tx statedb.Tx, _ write.Write, p TimeoutsSet) {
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
		at, err := statedb.ParseTime(text)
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
func deadlines(db statedb.DB, _ time.Time, offer func(time.Time, func() write.Draft) bool) {
	for i := 0; ; i++ {
		var (
			build int64
			at    time.Time
		)
		if !db.Get(`SELECT id, due_at FROM builds WHERE due_at IS NOT NULL ORDER BY due_at, id LIMIT 1 OFFSET ?`, []any{i}, &build, statedb.ScanTime(&at)) ||
			!offer(at, func() write.Draft { return overdue(db, build) }) {
			return
		}
	}
}

// overdue is what the build's deadline brings on.
func overdue(db statedb.DB, build int64) write.Draft {
	var (
		ref   JobRef
		doing jobs.State
	)
	db.Get(`SELECT `+buildName+`, b.due_job, coalesce(j.state, '') FROM builds b`+ofBuild+` LEFT JOIN jobs j ON j.build_id = b.id AND j.number = b.due_job WHERE b.id = ?`,
		[]any{build}, append(names(&ref.BuildRef), &ref.Job, &doing)...)
	draft := write.Draft{Actor: write.HarnessActor}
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
func ownAlone(w write.Write) error {
	if w.Actor == write.HarnessActor {
		return nil
	}
	return fmt.Errorf("%w: %s is Buildkite's own doing, and so the harness's to tell", write.ErrNotAllowed, w.Type())
}

// comes refuses a deadline that isn't one, or hasn't come.
func comes(w write.Write, from time.Time, ok bool) error {
	switch {
	case !ok:
		return fmt.Errorf("%w: there is no %s to come", write.ErrInvalid, w.Type())
	case w.At.Before(from):
		return fmt.Errorf("%w: %s comes at %s, by itself", write.ErrInvalid, w.Type(), from.Format(time.RFC3339))
	}
	return ownAlone(w)
}

// JobTimedOut is a job having run for as long as it may. Its agent is told to stop it, and
// what it then reports is how the job ended; if it reports nothing, the job ends after
// StopGrace.
type JobTimedOut struct{ JobRef }

// WriteType implements write.Payload.
func (JobTimedOut) WriteType() write.Type { return TypeJobTimedOut }

func checkJobTimedOut(db statedb.DB, w write.Write, p JobTimedOut) error {
	_, j, err := p.find(db)
	if err != nil {
		return err
	}
	return comes(w, MinutesAfter(j.started, j.timeout), j.state == jobs.Running && j.timeout > 0)
}

func applyJobTimedOut(tx statedb.Tx, w write.Write, p JobTimedOut) {
	p.report(tx, w, `timed_out_at = ?`, statedb.FormatTime(w.At))
}

// JobExpired is a job that nobody has taken for so long that Buildkite gives it up.
type JobExpired struct{ JobRef }

// WriteType implements write.Payload.
func (JobExpired) WriteType() write.Type { return TypeJobExpired }

func checkJobExpired(db statedb.DB, w write.Write, p JobExpired) error {
	_, j, err := p.find(db)
	if err != nil {
		return err
	}
	return comes(w, j.expires, j.state == jobs.Scheduled)
}

func applyJobExpired(tx statedb.Tx, w write.Write, p JobExpired) { p.report(tx, w, `expired = 1`) }

// BuildLifetimeReached is a build that isn't over reaching its maximum lifetime.
type BuildLifetimeReached struct{ BuildRef }

// WriteType implements write.Payload.
func (BuildLifetimeReached) WriteType() write.Type { return TypeBuildLifetimeReached }

func checkBuildLifetimeReached(db statedb.DB, w write.Write, p BuildLifetimeReached) error {
	b, err := p.find(db)
	if err != nil {
		return err
	}
	return comes(w, b.lifetime, ages(b.state))
}

func applyBuildLifetimeReached(tx statedb.Tx, w write.Write, p BuildLifetimeReached) {
	b := p.checked(tx)
	if Closes(b.state, b.rest) {
		tx.Exec(`UPDATE builds SET closed = 1 WHERE id = ?`, b.id)
	} else {
		tx.Exec(cancelBuild, statedb.FormatTime(w.At), string(ReasonLifetime), b.id)
	}
	derive(tx, w, b.id, cause{})
}

// Closes says whether a build that reaches its lifetime ends as its blocked_state has it,
// and isn't cancelled: a blocked one whose REST state isn't running.
func Closes(state jobs.BuildState, rest string) bool {
	return state == jobs.BuildBlocked && rest != string(jobs.BuildRunning)
}
