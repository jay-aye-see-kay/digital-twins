package prdomain

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Workflows on `schedule` (card 346, docs/actions.md#schedules). The clock brings each on by
// an event, WorkflowScheduleDue, that a run follows as it does a push; so a file the twin
// can't make a run of is told of too. A schedule is one from the moment that the default
// branch has it, and starts again whenever it stopped: with the file, the workflow, the
// repository or the switch.

// Event types for schedules.
const (
	// TypeWorkflowScheduleDue is a time that a workflow file on the default branch names.
	TypeWorkflowScheduleDue eventlog.Type = "workflow_schedule_due"
	// TypeWorkflowSchedulesLeftOut is the twin leaving out times of schedules, as one move
	// of the clock would have brought on too many.
	TypeWorkflowSchedulesLeftOut eventlog.Type = "workflow_schedules_left_out"
)

// MaxSchedulesDue is how many times of schedules, of all repositories together, come due
// between one event and what is next: the twin's own number. Of more, the latest are kept.
const MaxSchedulesDue = 500

// WorkflowScheduleDue is GitHub starting a workflow at a time that its file on the default
// branch names. Only the twin says so.
type WorkflowScheduleDue struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	// Cron and Timezone are the schedule, as the file has it.
	Cron     string `json:"cron"`
	Timezone string `json:"timezone,omitempty"`
}

// WorkflowSchedulesLeftOut is the twin not starting what these schedules named up to a
// time. On GitHub it all ran.
type WorkflowSchedulesLeftOut struct {
	Until     time.Time         `json:"until"`
	Schedules []LeftOutSchedule `json:"schedules"`
}

// LeftOutSchedule is a schedule with the first of its times that is left out.
type LeftOutSchedule struct {
	WorkflowScheduleDue

	From time.Time `json:"from"`
}

// EventType implements eventlog.Payload.
func (WorkflowScheduleDue) EventType() eventlog.Type { return TypeWorkflowScheduleDue }

// EventType implements eventlog.Payload.
func (WorkflowSchedulesLeftOut) EventType() eventlog.Type { return TypeWorkflowSchedulesLeftOut }

// schedule is one that is on.
type schedule struct {
	WorkflowScheduleDue

	rs    *repoState
	times workflowfile.Timetable
	// unknown is why its time zone can't be told, "" if it can: it then comes due by UTC, and
	// its run is told of by name.
	unknown string
	// since is when it last came due, or when it came to be, and next the time after that,
	// zero for none ever.
	since, next time.Time
	// actor is who its runs are by: whoever brought it to the default branch.
	actor string
}

func (s *schedule) moveOn(to time.Time) {
	s.since = to
	s.next, _ = s.times.Next(to)
}

// schedulesOf keeps a repository's schedules as its default branch has them, after an event
// that may have changed it.
func (d *Domain) schedulesOf(ev eventlog.Event, rs *repoState) {
	was := rs.schedules
	defer func() {
		if delete(d.onSchedule, rs); len(rs.schedules) > 0 {
			d.onSchedule[rs] = true
		}
	}()
	info, there := d.org.Repo(rs.fullName)
	tip, ok := d.git(rs).Tip(info.DefaultBranch)
	if !there || !ok || d.current(rs.fullName) != rs || info.Archived || !d.org.StartsRuns(rs.fullName) {
		rs.schedules = nil
		return
	}
	var now []*schedule
	for _, at := range d.workflowsOf(tip) {
		if wf := rs.checks().workflow(at.path); !at.known || wf != nil && wf.disabled {
			continue
		}
		for _, on := range at.on {
			for _, s := range on.Schedules {
				is := WorkflowScheduleDue{Repo: rs.fullName, Path: at.path, Cron: s.Cron, Timezone: s.Timezone}
				if findSchedule(now, is) != nil {
					continue // named twice
				}
				old := findSchedule(was, is)
				if old == nil {
					old = d.newSchedule(ev, rs, is)
				}
				if old != nil {
					now = append(now, old)
				}
			}
		}
	}
	rs.schedules = now
}

func findSchedule(in []*schedule, is WorkflowScheduleDue) *schedule {
	i := slices.IndexFunc(in, func(s *schedule) bool { return s.WorkflowScheduleDue == is })
	if i < 0 {
		return nil
	}
	return in[i]
}

// newSchedule is one that begins with an event, nil for a cron that GitHub refuses, whose
// file is told of where it is pushed.
func (d *Domain) newSchedule(ev eventlog.Event, rs *repoState, is WorkflowScheduleDue) *schedule {
	s := &schedule{WorkflowScheduleDue: is, rs: rs, actor: d.scheduler(ev, rs)}
	var err error
	if s.times, err = (workflowfile.Schedule{Cron: is.Cron, Timezone: is.Timezone}).Timetable(); err != nil {
		s.unknown = err.Error()
		if s.times, err = (workflowfile.Schedule{Cron: is.Cron}).Timetable(); err != nil {
			return nil
		}
	}
	s.moveOn(ev.At)
	return s
}

// scheduler is who a schedule's runs are by: who changed its cron, or the default branch
// (documented, of one that was off). For what the harness turned on it is who last moved the
// branch, else who made the repository.
func (d *Domain) scheduler(ev eventlog.Event, rs *repoState) string {
	if ev.Actor != orgdomain.HarnessActor {
		return ev.Actor
	}
	info, _ := d.org.Repo(rs.fullName)
	if by := rs.movers[info.DefaultBranch].by; by != "" {
		if u, ok := d.org.OwnerByLogin("", by); ok {
			return u.Login // as it is spelled
		}
		return by
	}
	if info.Origin != nil {
		return info.Origin.Creator
	}
	return orgdomain.ActionsBot
}

// schedulesMoved brings the schedules to where an event of this domain leaves them.
func (d *Domain) schedulesMoved(ev eventlog.Event) {
	switch p := ev.Payload.(type) {
	case WorkflowDisabled:
		d.schedulesOf(ev, d.state(p.Repo))
	case WorkflowEnabled:
		d.schedulesOf(ev, d.state(p.Repo))
	default:
		if MovesRefs(p) {
			d.allSchedules(ev)
		}
	}
}

func (d *Domain) allSchedules(ev eventlog.Event) {
	for _, rs := range d.repos {
		d.schedulesOf(ev, rs)
	}
}

// scheduled are all the schedules, by repository, path and place in the file.
func (d *Domain) scheduled() []*schedule {
	var out []*schedule
	for rs := range d.onSchedule {
		out = append(out, rs.schedules...)
	}
	slices.SortStableFunc(out, func(a, b *schedule) int { return cmp.Compare(a.rs.repoID, b.rs.repoID) })
	return out
}

// wakeSchedules offers the first time that a schedule names (Domain.Wake).
func (d *Domain) wakeSchedules(offer func(time.Time, eventlog.Draft)) {
	for _, s := range d.scheduled() {
		if !s.next.IsZero() {
			offer(s.next, eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: s.WorkflowScheduleDue})
		}
	}
}

var _ eventlog.Omitter = (*Domain)(nil)

// Omit implements eventlog.Omitter: of the times that schedules name before one, all but the
// latest MaxSchedulesDue.
func (d *Domain) Omit(before time.Time, skip eventlog.Skip) (eventlog.Draft, bool) {
	all := d.scheduled()
	atMost := 0
	for _, s := range all {
		if !s.next.IsZero() && s.next.Before(before) {
			atMost += int(before.Sub(s.next)/workflowfile.MinScheduled) + 1
		}
	}
	if atMost <= MaxSchedulesDue { // as nearly always
		return eventlog.Draft{}, false
	}
	var times []time.Time
	for _, s := range all {
		if !s.next.IsZero() && s.next.Before(before) {
			times = append(times, s.times.Last(s.since, before, MaxSchedulesDue+1)...)
		}
	}
	if len(times) <= MaxSchedulesDue {
		return eventlog.Draft{}, false
	}
	slices.SortFunc(times, func(a, b time.Time) int { return b.Compare(a) })
	out := WorkflowSchedulesLeftOut{Until: times[MaxSchedulesDue]}
	for _, s := range all {
		if !s.next.IsZero() && !s.next.After(out.Until) {
			out.Schedules = append(out.Schedules, LeftOutSchedule{s.WorkflowScheduleDue, s.next})
		}
	}
	draft := eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: out}
	return draft, !skip(d.latest(), draft)
}

// latest is when the last event was that this domain knows of.
func (d *Domain) latest() time.Time {
	if at := d.org.Last(); at.After(d.last) {
		return at
	}
	return d.last
}

func (p WorkflowScheduleDue) check(d *Domain, ev eventlog.Event) error {
	if !orgdomain.IsActions(ev.Actor) {
		return fmt.Errorf("%w: a %s by %q: only %s makes one", eventlog.ErrNotAllowed, ev.Type(), ev.Actor, orgdomain.ActionsBot)
	}
	rs := d.current(p.Repo)
	if rs == nil {
		return fmt.Errorf("%w: repository %q", eventlog.ErrReference, p.Repo)
	}
	p.Repo = rs.fullName
	s := findSchedule(rs.schedules, p)
	if s == nil {
		return fmt.Errorf("%w: %s has no schedule %q in %s that is on", eventlog.ErrReference, p.Repo, p.Cron, p.Path)
	}
	if s.next.IsZero() || ev.At.Before(s.next) {
		return fmt.Errorf("%w: the schedule %q of %s isn't due before %s", eventlog.ErrInvalid, p.Cron, p.Path, s.next.Format(time.RFC3339))
	}
	return nil
}

func (p WorkflowScheduleDue) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	p.Repo = rs.fullName
	findSchedule(rs.schedules, p).moveOn(ev.At)
}

func (p WorkflowSchedulesLeftOut) check(d *Domain, ev eventlog.Event) error {
	if !orgdomain.IsActions(ev.Actor) {
		return fmt.Errorf("%w: a %s by %q: only %s makes one", eventlog.ErrNotAllowed, ev.Type(), ev.Actor, orgdomain.ActionsBot)
	}
	for _, l := range p.Schedules {
		rs := d.current(l.Repo)
		if rs == nil || findSchedule(rs.schedules, l.WorkflowScheduleDue) == nil {
			return fmt.Errorf("%w: %s has no schedule %q in %s that is on", eventlog.ErrReference, l.Repo, l.Cron, l.Path)
		}
	}
	if len(p.Schedules) == 0 {
		return fmt.Errorf("%w: no schedule is left out", eventlog.ErrInvalid)
	}
	return nil
}

// apply passes over the times, and has each schedule seen where the runs are that weren't
// started. No list is refused for them: they are as many as a clock was moved past.
func (p WorkflowSchedulesLeftOut) apply(d *Domain, ev eventlog.Event) {
	for _, l := range p.Schedules {
		rs := d.state(l.Repo)
		s := findSchedule(rs.schedules, l.WorkflowScheduleDue)
		if p.Until.After(s.since) {
			s.moveOn(p.Until)
		}
		info, _ := d.org.Repo(l.Repo)
		n := NotStarted{
			Seq: ev.Seq, At: ev.At, Actor: s.actor, Repo: rs.fullName, Path: l.Path, Event: workflowfile.EventSchedule, Branch: info.DefaultBranch,
			Whose: workflowfile.Twin, None: true,
			Why: []string{fmt.Sprintf("schedules-too-many: the clock was moved past more than %d times of schedules at once, and %q made no run from %s to %s",
				MaxSchedulesDue, l.Cron, l.From.Format(time.RFC3339), p.Until.Format(time.RFC3339))},
		}
		if tip, ok := d.git(rs).Tip(info.DefaultBranch); ok {
			n.SHA = tip.SHA
		}
		rs.miss(n)
	}
}

// scheduleTriggers are what a schedule that is due starts: that one workflow, at the default
// branch's last commit.
func (d *Domain) scheduleTriggers(ev eventlog.Event) []trigger {
	p, ok := ev.Payload.(WorkflowScheduleDue)
	if !ok {
		return nil
	}
	rs := d.state(p.Repo)
	p.Repo = rs.fullName
	s := findSchedule(rs.schedules, p)
	info, _ := d.org.Repo(p.Repo)
	tip, there := d.git(rs).Tip(info.DefaultBranch)
	if s == nil || !there {
		return nil
	}
	t := d.onDefault(rs, tip, info.DefaultBranch, workflowfile.EventSchedule, "", s.actor, func() []workflowplan.Field {
		// No page has the payload of this one but for its cron: the rest isn't known.
		return []workflowplan.Field{field("schedule", workflowplan.Text(p.Cron)), {Name: "repository"}, {Name: "sender"}, {Name: "organization"}}
	})
	t.path, t.unknown = p.Path, s.unknown
	return []trigger{t}
}

// onDefault is something that the files of the default branch are asked about, with a run at
// its last commit: "Last commit on default branch". payload is what the event has beside
// what all have.
func (d *Domain) onDefault(rs *repoState, tip *gitmodel.Commit, branch, event, activity, actor string, payload func() []workflowplan.Field) trigger {
	return trigger{
		rs: rs, event: event, activity: activity, actor: actor, sha: tip.SHA, branch: branch, from: tip, ref: gitmodel.HeadsPrefix + branch,
		admits: anyDispatch,
		known: func() map[string]workflowplan.Value {
			return d.withEvent(rs, event, actor, d.knownOf(rs, tip, branch, refBranch), activity, payload()...)
		},
	}
}
