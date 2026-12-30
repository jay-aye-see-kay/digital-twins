package runners

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// Module has the rules and the jobs they are for as rows. A twin gives it to its state
// beside the module that has its jobs, for each outcome type O that they end with. valid
// refuses a rule that has an outcome no job can have, or a runner there can't be, wrapping
// eventlog.ErrInvalid.
func Module[O any](valid func(db projection.DB, r Rule[O]) error) projection.Module {
	return projection.Module{
		Name:     "runners",
		Payloads: []eventlog.Payload{Scripted[O]{}, Cleared{}},
		Schema: []string{
			`CREATE TABLE runner_rules (
				id INTEGER PRIMARY KEY, -- the number of the write that scripted it
				at TEXT NOT NULL,
				rule TEXT NOT NULL, -- a Rule, as JSON
				matched INTEGER NOT NULL DEFAULT 0,
				fired INTEGER NOT NULL DEFAULT 0,
				cleared INTEGER NOT NULL DEFAULT 0 -- it takes no more jobs, and ends those that it began
			) STRICT`,
			// The jobs that aren't over, but for those that somebody other than a rule started.
			`CREATE TABLE runner_jobs (
				told INTEGER PRIMARY KEY, -- in the order that they began to wait
				id TEXT NOT NULL UNIQUE, -- the rest is Job's
				names TEXT NOT NULL, -- a JSON list
				labels TEXT NOT NULL, -- a JSON list
				priority INTEGER NOT NULL,
				place TEXT NOT NULL,
				lane TEXT NOT NULL,
				held INTEGER NOT NULL DEFAULT 0, -- it has to wait for something else first (Hold)
				stage TEXT NOT NULL DEFAULT 'waiting', -- or taken, running or stopping
				rule_id INTEGER REFERENCES runner_rules (id) ON DELETE NO ACTION, -- the rule that has it, null while none does
				runner TEXT NOT NULL DEFAULT '', -- that rule's
				due TEXT, -- when that rule starts it, or once it has started, ends it
				-- Those whose next step the service would have, or wouldn't, all alike (Next).
				line TEXT AS (CASE WHEN due IS NOT NULL AND NOT held THEN json_array(stage = 'waiting', lane, runner) END)
			) STRICT`,
			`CREATE INDEX runner_jobs_due ON runner_jobs (line, due, priority DESC, place, told) WHERE line IS NOT NULL`,
			`CREATE INDEX runner_jobs_rank ON runner_jobs (line, priority DESC, place, told, due) WHERE line IS NOT NULL`,
		},
		Check: func(db projection.DB, ev eventlog.Event) error {
			if ev.Actor != eventlog.HarnessActor {
				return fmt.Errorf("%w: only the harness (%q) scripts runners, not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, ev.Actor)
			}
			p, ok := ev.Payload.(Scripted[O])
			if !ok {
				return nil
			}
			if err := p.Validate(); err != nil {
				return err
			}
			return valid(db, p.Rule)
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			p, ok := ev.Payload.(Scripted[O])
			if !ok {
				tx.ExecAll(`UPDATE runner_rules SET cleared = 1`)
				tx.ExecAll(`UPDATE runner_jobs SET rule_id = NULL, runner = '', due = NULL WHERE stage = 'waiting'`)
				return nil
			}
			said, err := json.Marshal(p.Rule)
			if err != nil {
				return err //nolint:wrapcheck // the state says whose fault it is
			}
			tx.Exec(`INSERT INTO runner_rules (id, at, rule) VALUES (?, ?, ?)`, ev.Seq, projection.FormatTime(ev.At), string(said))
			meet(tx, ev.At, inForce(tx.DB, ev.Seq), projection.All(tx.DB, scanJob, `SELECT `+jobColumns+`, rule_id IS NOT NULL FROM runner_jobs j WHERE stage = 'waiting' ORDER BY told`))
			return nil
		},
	}
}

// Job is a job that waits for a runner, as the twin describes it to the rules.
type Job struct {
	// ID is the twin's own name for it, given back in a Due. A job that is retried
	// is another job, with another ID.
	ID string
	// Names are all that a rule may call it by: its own name, and one it shares with
	// others, as the jobs of a matrix share a key.
	Names []string
	// Labels are what it asks of a runner, and whatever else a rule should tell jobs
	// apart by, in the twin's words ("queue=default").
	Labels []string
	// Priority puts it before jobs of a lower one, whatever came first: when several
	// begin to wait at once, when a rule finds several waiting, and of what is due at
	// one second.
	Priority int
	// Order puts it before jobs of its priority whose Order is a greater text, where the
	// service has more to go by than which began to wait first. That decides the rest.
	Order string
	// Lane is which jobs the service holds up together, whatever holds them, such as those
	// for one queue. Next asks the twin once for each lane, and so not of every job that
	// waits.
	Lane string
}

const jobColumns = `j.id, j.names, j.labels, j.priority, j.place, j.lane, j.told`

// known is a job that waits.
type known struct {
	Job

	told  int64
	taken bool // a rule has it
}

func (j *known) columns() []any {
	return []any{&j.ID, projection.ScanJSON(&j.Names), projection.ScanJSON(&j.Labels), &j.Priority, &j.Order, &j.Lane, &j.told}
}

func scanJob(row *sql.Rows) (j known, err error) {
	return j, row.Scan(append(j.columns(), &j.taken)...) //nolint:wrapcheck // All says what it is of
}

// rank is the order a runner takes jobs in.
func rank(a, b known) int {
	return cmp.Or(cmp.Compare(b.Priority, a.Priority), strings.Compare(a.Order, b.Order), cmp.Compare(a.told, b.told))
}

// force is a rule in force, whose outcome nobody reads.
type force struct {
	Rule[json.RawMessage]

	id    int64
	draws *rng.Source // what its share is drawn from, nil for all
}

// inForce are the rules in force from one on, the oldest first.
func inForce(db projection.DB, from int64) []force {
	return projection.All(db, func(row *sql.Rows) (f force, err error) {
		var said string
		if err = row.Scan(&f.id, &said); err == nil {
			err = json.Unmarshal([]byte(said), &f.Rule)
		}
		if f.Share != nil {
			f.draws = rng.New(f.Seed).Fork(said)
		}
		return f, err //nolint:wrapcheck // All says what it is of
	}, `SELECT id, rule FROM runner_rules WHERE NOT cleared AND id >= ? ORDER BY id`, from)
}

// RuleID implements rules.Rule.
func (f force) RuleID() int64 { return f.id }

// InWindow implements rules.Rule: the nth job that the rule matched is in its window, and is
// drawn, if it is for a share of them.
func (f force) InWindow(n int64) bool {
	const all = 1 << 53 // which a float64 can count to
	return f.Window.InWindow(n) && (f.draws == nil || float64(f.draws.Fork(strconv.FormatInt(n, 10)).Uint64()%all) < *f.Share*all)
}

// meet counts waiting jobs against rules they haven't met, in the order a runner takes them,
// and gives each to the one that is for it, unless one has it.
func meet(tx projection.Tx, at time.Time, unmet []force, jobs []known) {
	if len(unmet) == 0 {
		return
	}
	hits := rules.Counts{}
	for _, f := range unmet {
		var h rules.Hits
		tx.Get(`SELECT matched, fired FROM runner_rules WHERE id = ?`, []any{f.id}, &h.Matched, &h.Fired)
		hits[f.id] = h
	}
	slices.SortFunc(jobs, rank)
	for _, j := range jobs {
		taker := rules.Count(hits, unmet, func(f force) bool { return f.Matches(j.Job) })
		if taker == nil || j.taken {
			continue
		}
		hits.Fire(taker.id)
		tx.Exec(`UPDATE runner_jobs SET rule_id = ?, runner = ?, due = ? WHERE id = ?`, taker.id, taker.Runner, after(at, taker.StartAfter), j.ID)
	}
	for _, f := range unmet {
		tx.Exec(`UPDATE runner_rules SET matched = ?, fired = ? WHERE id = ?`, hits[f.id].Matched, hits[f.id].Fired, f.id)
	}
}

// after is some seconds after a time, as a column has it, or the last second there is.
func after(at time.Time, seconds int64) string {
	if at = at.Add(time.Duration(seconds) * time.Second); !eventlog.Holds(at) {
		at = time.Date(9999, 12, 31, 23, 59, 59, 0, time.UTC)
	}
	return projection.FormatTime(at)
}

// Wait says the jobs wait for a runner, from now on: anyone could start them. Those
// that begin to wait at once are told together. One it was told of, and that isn't
// over, isn't told twice, and is held no more.
func Wait(tx projection.Tx, at time.Time, jobs ...Job) {
	var all []known
	for _, j := range jobs {
		if tx.ExecAll(`UPDATE runner_jobs SET held = 0 WHERE id = ?`, j.ID) > 0 {
			continue
		}
		one := known{Job: j}
		tx.Get(`INSERT INTO runner_jobs (id, names, labels, priority, place, lane) VALUES (?, ?, ?, ?, ?, ?) RETURNING told`,
			[]any{j.ID, list(j.Names), list(j.Labels), j.Priority, j.Order, j.Lane}, &one.told)
		all = append(all, one)
	}
	if len(all) > 0 {
		meet(tx, at, inForce(tx.DB, 0), all)
	}
}

func list(texts []string) string {
	encoded, _ := json.Marshal(append([]string{}, texts...)) //nolint:errchkjson // texts always do
	return string(encoded)
}

// Hold says a job that waited has to wait for something else first, until Wait says that
// it waits again. Its rule keeps it.
func Hold(tx projection.Tx, job string) {
	tx.ExecAll(`UPDATE runner_jobs SET held = 1 WHERE id = ? AND stage = 'waiting'`, job)
}

// Take says a runner has the job and hasn't started it, where the service tells the two
// apart. If it is the start a rule has due, the rule has the job, whose start is due still.
// One before that is somebody else's, who starts it and ends it.
func Take(tx projection.Tx, at time.Time, job string) {
	tx.ExecAll(`DELETE FROM runner_jobs WHERE id = ? AND stage IN ('waiting', 'taken') AND (due IS NULL OR due > ?)`, job, projection.FormatTime(at))
	tx.ExecAll(`UPDATE runner_jobs SET stage = 'taken' WHERE id = ? AND stage = 'waiting'`, job)
}

// Start says a runner has started the job, whoever says so. If it is the start a rule has
// due, that rule ends it, counting from now. One before that is somebody else's, who
// ends it.
func Start(tx projection.Tx, at time.Time, job string) {
	var (
		runFor *int64
		early  bool
	)
	if !tx.Get(`SELECT r.rule ->> 'run_for', j.due IS NULL OR j.due > ? FROM runner_jobs j LEFT JOIN runner_rules r ON r.id = j.rule_id WHERE j.id = ? AND j.stage IN ('waiting', 'taken')`,
		[]any{projection.FormatTime(at), job}, &runFor, &early) {
		return
	}
	if early || runFor == nil {
		Over(tx, job)
		return
	}
	tx.Exec(`UPDATE runner_jobs SET stage = 'running', due = ? WHERE id = ?`, after(at, *runFor), job)
}

// Stop says a running job is asked to stop, but isn't over until its runner says
// so, which is at the time given: now, or later if it has something to finish first. A
// rule that would have ended it after that ends it then. One that never would still
// doesn't, as a runner that was lost. A service that ends the job itself says Over.
func Stop(tx projection.Tx, at time.Time, job string) {
	tx.ExecAll(`UPDATE runner_jobs SET stage = 'stopping', due = min(due, ?) WHERE id = ? AND stage IN ('running', 'stopping')`, projection.FormatTime(at), job)
}

// Over says the jobs wait for nobody and nobody runs them: they ended, however and by
// whoever's word, or were cancelled, or are gone with what they were part of. No rule
// says any more of them. What their rules counted stays counted.
func Over(tx projection.Tx, jobs ...string) {
	for _, job := range jobs {
		tx.ExecAll(`DELETE FROM runner_jobs WHERE id = ?`, job)
	}
}

// Due is something a rule has a job do next.
type Due[O any] struct {
	At  time.Time
	Job string
	// Rule is the ID of the rule that has the job, and Runner its own (Rule.Runner).
	Rule   int64
	Runner string
	// Ends says the job ends, with Outcome. Else it starts, and Outcome is what is to
	// come, or nil if nothing is.
	Ends    bool
	Outcome *O
	// RunFor is how many seconds the rule has the job run, unless it is stopped.
	RunFor int64
	// Stopped says it ends because it was asked to (Stop), so not as the
	// outcome says.
	Stopped bool
}

// given is a job that a rule has, and what that has it do next.
type given[O any] struct {
	known

	due   Due[O]
	stage string
}

const (
	givenColumns = jobColumns + `, j.stage, j.due, j.runner, r.id, r.rule`
	fromGiven    = ` FROM runner_jobs j JOIN runner_rules r ON r.id = j.rule_id `
)

func (g *given[O]) scan(row func(into ...any) error) error {
	var rule Rule[O]
	if err := row(append(g.columns(), &g.stage, projection.ScanTime(&g.due.At), &g.due.Runner, &g.due.Rule, projection.ScanJSON(&rule))...); err != nil {
		return err
	}
	g.due.Job, g.due.Outcome = g.ID, rule.Outcome
	if g.due.Stopped = g.stage == "stopping"; g.due.Stopped || g.stage == "running" {
		g.due.Ends = true
	}
	if rule.RunFor != nil {
		g.due.RunFor = *rule.RunFor
	}
	return nil
}

// Of is what a job's rule has it do next, whenever that is, if a rule has it.
func Of[O any](db projection.DB, job string) (due Due[O], ok bool) {
	g, ok := first[O](db, `WHERE j.id = ? AND j.due IS NOT NULL`, job)
	return g.due, ok
}

func first[O any](db projection.DB, where string, args ...any) (g given[O], ok bool) {
	all := projection.All(db, func(row *sql.Rows) (g given[O], err error) { return g, g.scan(row.Scan) }, `SELECT `+givenColumns+fromGiven+where, args...)
	if len(all) == 0 {
		return g, false
	}
	return all[0], true
}

// Next offers what the rules have jobs do next, the first first, with At the time it can
// happen, for as long as offer says to go on, and as it is before until, which is the zero time
// for ever: it is for a projection.Deadline of the twin's, which makes a write of its own of a
// Due. could says of one whether the service would have it now, and
// from when, the zero time for always. It is asked once for all that are of one Lane, whose
// rules name one Runner, and that all wait or all don't. What the service wouldn't have
// now, as in an archived repository or on a paused queue, is passed over, and is still due
// once it would.
//
// Nothing happens before the last write, so jobs that were held up until then go in the
// order a runner takes them, and not in that of their seconds.
func Next[O any](db projection.DB, until time.Time, could func(Due[O]) (from time.Time, ok bool), offer func(Due[O]) (goOn bool)) {
	var (
		last  time.Time
		lines []*line[O]
	)
	later := func(l *line[O]) bool { return !until.IsZero() && !l.next.due.At.Before(until) }
	for at := ""; db.Get(`SELECT line FROM runner_jobs WHERE line > ? ORDER BY line LIMIT 1`, []any{at}, &at); {
		if lines == nil {
			db.Get(`SELECT last_at FROM meta`, nil, projection.ScanTime(&last))
		}
		l := &line[O]{name: at, from: last}
		if l.find(db); later(l) {
			continue
		}
		from, ok := could(l.next.due)
		if !ok {
			continue
		}
		if from.After(last) {
			l.from = from
			if l.find(db); later(l) {
				continue
			}
		}
		lines = append(lines, l)
	}
	for len(lines) > 0 {
		soonest := slices.MinFunc(lines, func(a, b *line[O]) int {
			return cmp.Or(a.next.due.At.Compare(b.next.due.At), rank(a.next.known, b.next.known))
		})
		if !offer(soonest.next.due) {
			return
		}
		if soonest.passed++; !soonest.find(db) || later(soonest) {
			lines = slices.DeleteFunc(lines, func(l *line[O]) bool { return l == soonest })
		}
	}
}

// line is the jobs that the service would have go on alike, from a time on.
type line[O any] struct {
	name   string
	from   time.Time
	next   given[O]
	passed int // how many before next aren't to be offered
}

// find is the next job of the line. Many can be held up, which are due by now, and many can
// be due later: an index finds the first of either. Neither does for both, which is for when
// one was passed over.
func (l *line[O]) find(db projection.DB) (ok bool) {
	const (
		byRank = `priority DESC, place, told LIMIT 1`
		oneOf  = `WHERE j.told = (SELECT told FROM runner_jobs `
	)
	from := projection.FormatTime(l.from)
	if l.passed > 0 {
		l.next, ok = first[O](db, oneOf+`WHERE line = ? ORDER BY max(due, ?), `+byRank+` OFFSET ?)`, l.name, from, l.passed)
	} else if l.next, ok = first[O](db, oneOf+`INDEXED BY runner_jobs_due WHERE line = ? ORDER BY due, `+byRank+`)`, l.name); ok && l.next.due.At.Before(l.from) {
		l.next, ok = first[O](db, oneOf+`INDEXED BY runner_jobs_rank WHERE line = ? AND due <= ? ORDER BY `+byRank+`)`, l.name, from)
	}
	if l.next.due.At.Before(l.from) {
		l.next.due.At = l.from
	}
	return ok
}

// InForce is a rule in force and what it has done.
type InForce[O any] struct {
	// ID is the number of the write that scripted it.
	ID int64
	At time.Time
	Rule[O]
	// Hits are the jobs it matched, and those it took: a job cancelled before the
	// rule started it was taken too.
	rules.Hits
}

// Rules are the rules in force, oldest first, for the control plane.
func Rules[O any](db projection.DB) []InForce[O] {
	return projection.All(db, func(row *sql.Rows) (r InForce[O], err error) {
		return r, row.Scan(&r.ID, projection.ScanTime(&r.At), projection.ScanJSON(&r.Rule), &r.Matched, &r.Fired)
	}, `SELECT id, at, rule, matched, fired FROM runner_rules WHERE NOT cleared ORDER BY id`)
}

// Waiting is a job that isn't over, as the control plane shows it: which rule has it, or that
// none has.
type Waiting[O any] struct {
	Job
	// Started is that it runs. One that somebody other than a rule started isn't here.
	Started bool
	// Next is what its rule has it do next, nil if none has it.
	Next *Due[O]
}

// Jobs are the jobs that aren't over, but for those that somebody other than a rule started,
// as they were told.
func Jobs[O any](db projection.DB) []Waiting[O] {
	all := projection.All(db, scanJob, `SELECT `+jobColumns+`, rule_id IS NOT NULL FROM runner_jobs j ORDER BY told`)
	out := make([]Waiting[O], len(all))
	for i, j := range all {
		out[i].Job = j.Job
		if due, ok := Of[O](db, j.ID); ok {
			out[i].Next, out[i].Started = &due, due.Ends
		}
	}
	return out
}
