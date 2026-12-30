package prproj

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Workflows on `schedule` (card 346, docs/actions.md#schedules). The clock brings each on by
// a write of its own, WorkflowScheduleDue, that a run follows as it does a push; so a file the twin
// can't make a run of is told of too. A schedule is one from the moment that the default
// branch has it, and starts again whenever it stopped: with the file, the workflow, the
// repository or the switch.

func scheduleTables() []string {
	return []string{
		`CREATE TABLE schedules (
		repo_id INTEGER NOT NULL REFERENCES repos (id) ON DELETE CASCADE,
		path TEXT NOT NULL,
		cron TEXT NOT NULL,
		timezone TEXT NOT NULL,
		place INTEGER NOT NULL, -- among the repository's, by the files' paths and in each
		actor TEXT NOT NULL, -- who its runs are by: whoever brought it to the default branch
		since TEXT NOT NULL, -- when it last came due, or when it came to be
		next TEXT, -- the time after that, NULL for none ever
		PRIMARY KEY (repo_id, path, cron, timezone)
	) STRICT, WITHOUT ROWID`,
		`CREATE INDEX schedules_next ON schedules (next, repo_id, place) WHERE next IS NOT NULL`,
	}
}

// schedule is one that is on.
type schedule struct {
	prdomain.WorkflowScheduleDue

	repo        int64
	actor       string
	since, next time.Time // next is zero for none ever
}

// timetable is when the schedule is due. A time zone that can't be told is unknown, by which its
// run is told of by name, and it then comes due by UTC. ok is false for a cron that GitHub refuses,
// whose file is told of where it is pushed.
func (s schedule) timetable() (times workflowfile.Timetable, unknown string, ok bool) {
	times, err := (workflowfile.Schedule{Cron: s.Cron, Timezone: s.Timezone}).Timetable()
	if err != nil {
		unknown = err.Error()
		times, err = (workflowfile.Schedule{Cron: s.Cron}).Timetable()
	}
	return times, unknown, err == nil
}

// schedulesWhere are schedules, in the order in which they come due at one time.
func schedulesWhere(db projection.DB, where string, args ...any) []schedule {
	return projection.All(db, func(r *sql.Rows) (s schedule, err error) {
		var next *string
		if err = r.Scan(&s.repo, &s.Repo, &s.Path, &s.Cron, &s.Timezone, &s.actor, projection.ScanTime(&s.since), &next); err == nil && next != nil {
			s.next, err = projection.ParseTime(*next)
		}
		return s, err //nolint:wrapcheck // All says what it is of
	}, `SELECT s.repo_id, o.login || '/' || r.name, s.path, s.cron, s.timezone, s.actor, s.since, s.next FROM schedules s JOIN repos r ON r.id = s.repo_id JOIN actors o ON o.id = r.owner_id
		WHERE `+where, args...)
}

const inOrder = ` ORDER BY s.next, s.repo_id, s.place`

func scheduleOf(db projection.DB, p prdomain.WorkflowScheduleDue) (s schedule, ok bool) {
	all := schedulesWhere(db, `r.full_name_key = ? AND s.path = ? AND s.cron = ? AND s.timezone = ?`, key(p.Repo), p.Path, p.Cron, p.Timezone)
	if len(all) == 0 {
		return s, false
	}
	return all[0], true
}

// moveOn has the schedule be due next after a time.
func (s schedule) moveOn(tx projection.Tx, to time.Time) {
	times, _, _ := s.timetable()
	tx.Exec(`UPDATE schedules SET since = ?, next = ? WHERE repo_id = ? AND path = ? AND cron = ? AND timezone = ?`,
		projection.FormatTime(to), nextOf(times, to), s.repo, s.Path, s.Cron, s.Timezone)
}

func nextOf(times workflowfile.Timetable, after time.Time) any {
	if next, ok := times.Next(after); ok {
		return projection.FormatTime(next)
	}
	return nil
}

// runSchedules is the schedules system: it keeps those of each repository as its default branch has
// them, after a write that may have changed that.
func runSchedules(tx projection.Tx, ev eventlog.Event) error {
	const named = `SELECT id FROM repos WHERE full_name_key = ?`
	where, args := `SELECT r.id FROM ref_moves m JOIN repos r ON r.id = m.repo_id AND m.name = '`+gitmodel.HeadsPrefix+`' || r.default_branch WHERE m.seq = ?`, []any{ev.Seq}
	switch p := ev.Payload.(type) {
	case prdomain.WorkflowDisabled:
		where, args = named, []any{key(p.Repo)}
	case prdomain.WorkflowEnabled:
		where, args = named, []any{key(p.Repo)}
	case orgdomain.RepoSettingsChanged:
		where, args = named, []any{key(p.Repo)}
	case orgdomain.RepoArchived:
		where, args = named, []any{key(p.Repo)}
	case orgdomain.RepoUnarchived:
		where, args = named, []any{key(p.Repo)}
	case orgdomain.WorkflowRunsSet, orgdomain.ActionsPermissionsSet:
		where, args = `SELECT DISTINCT repo_id FROM workflows ORDER BY repo_id`, nil
	default:
		if !prdomain.MovesRefs(ev.Payload) {
			return nil
		}
	}
	for _, repo := range projection.All(tx.DB, scanOne[int64], where, args...) {
		if err := schedulesOf(tx, ev, repo); err != nil {
			return err
		}
	}
	return nil
}

func schedulesOf(tx projection.Tx, ev eventlog.Event, repo int64) error {
	place := 0
	tx.ExecAll(`UPDATE schedules SET place = 0 WHERE repo_id = ?`, repo) // until it is found again
	a, err := repoAt(tx.DB, repo)
	if err != nil {
		return err
	}
	var tip string
	var files []workflowAt
	if tx.Get(`SELECT tip_sha FROM git_branches WHERE repo_id = ? AND name = ?`, []any{repo, a.DefaultBranch}, &tip) && !a.Archived {
		files = workflowsAt(tx.DB, repo, tip)
	}
	if len(files) > 0 && !orgproj.StartsRuns(tx.DB, repo) {
		files = nil
	}
	for _, f := range files {
		if !f.known || workflowOff(tx.DB, repo, f.path) {
			continue
		}
		for _, on := range f.on {
			for _, at := range on.Schedules {
				s := schedule{repo: repo, WorkflowScheduleDue: prdomain.WorkflowScheduleDue{Path: f.path, Cron: at.Cron, Timezone: at.Timezone}}
				times, _, ok := s.timetable()
				if !ok {
					continue
				}
				place++
				tx.Exec(`INSERT INTO schedules (repo_id, path, cron, timezone, place, actor, since, next) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT DO UPDATE SET place = IIF(place = 0, excluded.place, place)`, // the first of one that is named twice
					repo, s.Path, s.Cron, s.Timezone, place, scheduler(tx.DB, ev, a), ts(ev), nextOf(times, ev.At))
			}
		}
	}
	tx.ExecAll(`DELETE FROM schedules WHERE repo_id = ? AND place = 0`, repo)
	return nil
}

// scheduler is who a schedule's runs are by: who changed its cron, or the default branch
// (documented, of one that was off). For what the harness turned on it is who last moved the
// branch, else who made the repository.
func scheduler(db projection.DB, ev eventlog.Event, a orgproj.RepoAccess) string {
	if ev.Actor != orgdomain.HarnessActor {
		return ev.Actor
	}
	login := orgdomain.ActionsBot
	db.Get(`SELECT COALESCE((SELECT a.login FROM git_branches b JOIN actors a ON a.id = b.moved_by_id WHERE b.repo_id = r.id AND b.name = r.default_branch),
			(SELECT a.login FROM repo_origins o JOIN actors a ON a.id = o.creator_id WHERE o.repo_id = r.id), ?) FROM repos r WHERE r.id = ?`, []any{orgdomain.ActionsBot, a.ID}, &login)
	return login
}

// schedulesDue offers the first time that a schedule names, and before that, of a clock that goes
// past more of them than are wanted, that some are left out.
func schedulesDue(db projection.DB, until time.Time, offer func(time.Time, func() eventlog.Draft) (goOn bool)) {
	by := func(p eventlog.Payload) func() eventlog.Draft {
		return func() eventlog.Draft { return eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: p} }
	}
	if !until.IsZero() {
		if left, ok := surplus(db, until); ok {
			if _, last := db.LastWrite(); !offer(last, by(left)) {
				return
			}
		}
	}
	for i := 0; ; i++ {
		first := schedulesWhere(db, `s.next IS NOT NULL`+inOrder+` LIMIT 1 OFFSET ?`, i)
		if len(first) == 0 || !offer(first[0].next, by(first[0].WorkflowScheduleDue)) {
			return
		}
	}
}

// surplus is what is left out of the times that schedules name before one: all but the latest
// MaxSchedulesDue.
func surplus(db projection.DB, before time.Time) (left prdomain.WorkflowSchedulesLeftOut, ok bool) {
	all := schedulesWhere(db, `s.next < ? ORDER BY s.repo_id, s.place`, projection.FormatTime(before))
	atMost := 0
	for _, s := range all {
		atMost += int(before.Sub(s.next)/workflowfile.MinScheduled) + 1
	}
	if atMost <= prdomain.MaxSchedulesDue { // as nearly always
		return left, false
	}
	var due []time.Time
	for _, s := range all {
		times, _, _ := s.timetable()
		due = append(due, times.Last(s.since, before, prdomain.MaxSchedulesDue+1)...)
	}
	if len(due) <= prdomain.MaxSchedulesDue {
		return left, false
	}
	slices.SortFunc(due, func(a, b time.Time) int { return b.Compare(a) })
	left.Until = due[prdomain.MaxSchedulesDue]
	for _, s := range all {
		if !s.next.After(left.Until) {
			left.Schedules = append(left.Schedules, prdomain.LeftOutSchedule{WorkflowScheduleDue: s.WorkflowScheduleDue, From: s.next})
		}
	}
	return left, true
}

func checkWorkflowScheduleDue(db projection.DB, ev eventlog.Event, p prdomain.WorkflowScheduleDue) error {
	if err := onlyActions(ev); err != nil {
		return err
	}
	a, err := orgproj.InRepo(db, ev, p.Repo)
	if err != nil {
		return err //nolint:wrapcheck // the refusal
	}
	s, ok := scheduleOf(db, p)
	if !ok {
		return fmt.Errorf("%w: %s has no schedule %q in %s that is on", eventlog.ErrReference, a.FullName, p.Cron, p.Path)
	}
	if s.next.IsZero() || ev.At.Before(s.next) {
		return fmt.Errorf("%w: the schedule %q of %s isn't due before %s", eventlog.ErrInvalid, p.Cron, p.Path, s.next.Format(time.RFC3339))
	}
	return nil
}

func applyWorkflowScheduleDue(_ context.Context, tx projection.Tx, ev eventlog.Event, p prdomain.WorkflowScheduleDue) error {
	s, _ := scheduleOf(tx.DB, p)
	s.moveOn(tx, ev.At)
	return nil
}

func checkWorkflowSchedulesLeftOut(db projection.DB, ev eventlog.Event, p prdomain.WorkflowSchedulesLeftOut) error {
	if err := onlyActions(ev); err != nil {
		return err
	}
	for _, l := range p.Schedules {
		if _, ok := scheduleOf(db, l.WorkflowScheduleDue); !ok {
			return fmt.Errorf("%w: %s has no schedule %q in %s that is on", eventlog.ErrReference, l.Repo, l.Cron, l.Path)
		}
	}
	if len(p.Schedules) == 0 {
		return fmt.Errorf("%w: no schedule is left out", eventlog.ErrInvalid)
	}
	return nil
}

// applyWorkflowSchedulesLeftOut passes over the times.
func applyWorkflowSchedulesLeftOut(_ context.Context, tx projection.Tx, _ eventlog.Event, p prdomain.WorkflowSchedulesLeftOut) error {
	for _, l := range p.Schedules {
		if s, _ := scheduleOf(tx.DB, l.WorkflowScheduleDue); p.Until.After(s.since) {
			s.moveOn(tx, p.Until)
		}
	}
	return nil
}

// leftOut has each of those schedules seen where the runs are that weren't started. No list is
// refused for them: they are as many as a clock was moved past.
func (s *starting) leftOut(tx projection.Tx, p prdomain.WorkflowSchedulesLeftOut) error {
	for _, l := range p.Schedules {
		is, _ := scheduleOf(tx.DB, l.WorkflowScheduleDue)
		n := prdomain.NotStarted{
			Seq: s.ev.Seq, At: s.ev.At, Actor: is.actor, Repo: is.Repo, Path: l.Path, Event: workflowfile.EventSchedule, Whose: workflowfile.Twin, None: true,
			Why: []string{fmt.Sprintf("schedules-too-many: the clock was moved past more than %d times of schedules at once, and %q made no run from %s to %s",
				prdomain.MaxSchedulesDue, l.Cron, l.From.Format(time.RFC3339), p.Until.Format(time.RFC3339))},
		}
		tx.Get(`SELECT r.default_branch, COALESCE(b.tip_sha, '') FROM repos r LEFT JOIN git_branches b ON b.repo_id = r.id AND b.name = r.default_branch WHERE r.id = ?`, []any{is.repo}, &n.Branch, &n.SHA)
		if err := s.note(tx, is.repo, n); err != nil {
			return err
		}
	}
	return nil
}

// schedules are what a schedule that is due starts: that one workflow, at the default
// branch's last commit.
func (h happened) schedules() ([]trigger, error) {
	p, ok := h.ev.Payload.(prdomain.WorkflowScheduleDue)
	if !ok {
		return nil, nil
	}
	s, ok := scheduleOf(h.db, p)
	if !ok {
		return nil, nil
	}
	repo, err := repoAt(h.db, s.repo)
	if err != nil {
		return nil, err
	}
	_, unknown, _ := s.timetable()
	// No page has the payload of this one but for its cron: the rest isn't known.
	t, ok := h.other(repo, otherActivity{event: workflowfile.EventSchedule, unknown: unknown, payload: []workflowplan.Field{
		field("schedule", workflowplan.Text(p.Cron)), {Name: "repository"}, {Name: "sender"}, {Name: "organization"},
	}}, s.actor)
	if !ok {
		return nil, nil
	}
	t.path = p.Path
	return []trigger{t}, nil
}
