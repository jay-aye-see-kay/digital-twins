package runners

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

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
	// Stopped says it ends because it was asked to (Domain.Stop), so not as the
	// outcome says.
	Stopped bool
}

// InForce is a rule in force.
type InForce[O any] struct {
	// ID is the sequence number of the event that scripted it.
	ID int64
	At time.Time
	Rule[O]

	draws *rng.Source // what its share is drawn from, nil for all
}

// RuleID implements rules.Rule.
func (r InForce[O]) RuleID() int64 { return r.ID }

// InWindow implements rules.Rule: the nth job that the rule matched is in its window, and is
// drawn, if it is for a share of them.
func (r InForce[O]) InWindow(n int64) bool {
	const all = 1 << 53 // which a float64 can count to
	return r.Window.InWindow(n) && (r.draws == nil || float64(r.draws.Fork(strconv.FormatInt(n, 10)).Uint64()%all) < *r.Share*all)
}

// work is a job that waits, or that a rule has started and will end.
type work[O any] struct {
	Job
	told int // how many were told before it
	// by is the rule that has it, nil while none does, and due is when that rule
	// starts it, or once it has started, ends it.
	by      *InForce[O]
	due     time.Time
	begun   bool // its runner has it, and is to start it (Domain.Take)
	started bool
	stopped bool
}

// rank is the order a runner takes jobs in.
func (w *work[O]) rank(o *work[O]) int {
	return cmp.Or(cmp.Compare(o.Priority, w.Priority), strings.Compare(w.Order, o.Order), cmp.Compare(w.told, o.told))
}

// next is what the job does next, by its rule.
func (w *work[O]) next() Due[O] {
	due := Due[O]{At: w.due, Job: w.ID, Rule: w.by.ID, Runner: w.by.Runner, Ends: w.started, Outcome: w.by.Outcome, Stopped: w.stopped}
	if w.by.RunFor != nil {
		due.RunFor = *w.by.RunFor
	}
	return due
}

// Domain implements eventlog.Domain. A twin gives it to its log beside the domain
// that has its jobs, which holds it: its state is a function of the rules' events
// and of what that domain says as it applies its own.
type Domain[O any] struct {
	valid   func(Rule[O]) error
	why     func(Due[O]) string
	blobs   blob.Source
	inForce []InForce[O]
	hits    rules.Counts
	jobs    map[string]*work[O]
	told    int
	// line has the jobs that a rule has, the first due first, and of one second in the
	// order a runner takes them. There can be ten thousand, and something is asked of the
	// first with every event.
	line []*work[O]
}

var _ eventlog.Completer = (*Domain[int])(nil)

// New returns the domain. valid refuses a rule that has an outcome no job can have, or a
// runner there can't be, wrapping eventlog.ErrInvalid. An outcome that gets past it, and that
// the twin's Check then refuses as the job ends, is passed over (Next), and the job never
// ends. blobs has the bytes that
// outcomes name, where O is a blob.Namer: blob.InlineOnly for one that isn't.
func New[O any](valid func(Rule[O]) error, blobs blob.Source) *Domain[O] {
	return &Domain[O]{valid: valid, blobs: blobs, hits: rules.Counts{}, jobs: map[string]*work[O]{}}
}

// Payloads implements eventlog.Domain.
func (*Domain[O]) Payloads() []eventlog.Payload {
	return []eventlog.Payload{Scripted[O]{}, Cleared{}}
}

// Missing implements eventlog.Completer: the blobs of a rule's outcome that aren't there.
func (d *Domain[O]) Missing(p eventlog.Payload) []string { return blob.Missing(d.blobs, p) }

// Check implements eventlog.Domain.
func (d *Domain[O]) Check(ev eventlog.Event) error {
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
	return d.valid(p.Rule)
}

// Apply implements eventlog.Domain. A new rule meets the jobs that wait already.
func (d *Domain[O]) Apply(ev eventlog.Event) {
	switch p := ev.Payload.(type) {
	case Scripted[O]:
		rule := InForce[O]{ID: ev.Seq, At: ev.At, Rule: p.Rule, draws: p.draws()}
		d.inForce = append(d.inForce, rule)
		for _, w := range d.waiting() {
			d.meet(ev.At, w, []InForce[O]{rule})
		}
	case Cleared:
		d.inForce, d.hits = nil, rules.Counts{}
		d.line = slices.DeleteFunc(d.line, func(w *work[O]) bool {
			if w.begun || w.started {
				return false
			}
			w.by = nil
			return true
		})
	}
}

// waiting are the jobs that no runner has, in the order one would take them.
func (d *Domain[O]) waiting() []*work[O] {
	var out []*work[O]
	for _, w := range d.jobs {
		if !w.begun && !w.started {
			out = append(out, w)
		}
	}
	slices.SortFunc(out, (*work[O]).rank)
	return out
}

// meet counts a waiting job against rules it hasn't met, and gives it to the one
// that is for it, unless one has it.
func (d *Domain[O]) meet(at time.Time, w *work[O], unmet []InForce[O]) {
	taker := rules.Count(d.hits, unmet, func(r InForce[O]) bool { return r.Matches(w.Job) })
	if taker == nil || w.by != nil {
		return
	}
	rule := *taker
	d.hits.Fire(rule.ID)
	w.by = &rule
	d.enter(w, at.Add(seconds(rule.StartAfter)))
}

func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }

// at is where in the line a job is, or would be.
func (d *Domain[O]) at(w *work[O]) (int, bool) {
	return slices.BinarySearchFunc(d.line, w, func(a, b *work[O]) int { return cmp.Or(a.due.Compare(b.due), a.rank(b)) })
}

// enter puts a job in the line, or elsewhere in it, by when it is due.
func (d *Domain[O]) enter(w *work[O], due time.Time) {
	d.leave(w)
	w.due = due
	i, _ := d.at(w)
	d.line = slices.Insert(d.line, i, w)
}

func (d *Domain[O]) leave(w *work[O]) {
	if i, there := d.at(w); there {
		d.line = slices.Delete(d.line, i, i+1)
	}
}

func (d *Domain[O]) forget(w *work[O]) {
	d.leave(w)
	delete(d.jobs, w.ID)
}

// Wait says the jobs wait for a runner, from now on: anyone could start them. Those
// that begin to wait at once are told together. One it was told of, and that isn't
// over, isn't told twice.
func (d *Domain[O]) Wait(at time.Time, jobs ...Job) {
	var all []*work[O]
	for _, j := range jobs {
		if d.jobs[j.ID] == nil {
			w := &work[O]{Job: j, told: d.told}
			d.told++
			d.jobs[j.ID] = w
			all = append(all, w)
		}
	}
	slices.SortFunc(all, (*work[O]).rank)
	for _, w := range all {
		d.meet(at, w, d.inForce)
	}
}

// Take says a runner has the job and hasn't started it, where the service tells the two
// apart. If it is the start a rule has due, the rule has the job, whose start is due still.
// One before that is somebody else's, who starts it and ends it.
func (d *Domain[O]) Take(at time.Time, job string) {
	switch w := d.jobs[job]; {
	case w == nil || w.started:
	case w.by == nil || at.Before(w.due):
		d.forget(w)
	default:
		w.begun = true
	}
}

// Start says a runner has started the job, whoever says so. If it is the start a rule has
// due, that rule ends it, counting from now. One before that is somebody else's, who
// ends it.
func (d *Domain[O]) Start(at time.Time, job string) {
	w := d.jobs[job]
	if w == nil || w.started {
		return
	}
	if w.by == nil || at.Before(w.due) || w.by.RunFor == nil {
		d.forget(w)
		return
	}
	w.started = true
	d.enter(w, at.Add(seconds(*w.by.RunFor)))
}

// Stop says a running job is asked to stop, but isn't over until its runner says
// so, which is at the time given: now, or later if it has something to finish first. A
// rule that would have ended it after that ends it then. One that never would still
// doesn't, as a runner that was lost. A service that ends the job itself says Over.
func (d *Domain[O]) Stop(at time.Time, job string) {
	w := d.jobs[job]
	if w == nil || !w.started {
		return
	}
	w.stopped = true
	if at.Before(w.due) {
		d.enter(w, at)
	}
}

// Over says the jobs wait for nobody and nobody runs them: they ended, however and by
// whoever's word, or were cancelled, or are gone with what they were part of. No rule
// says any more of them. What their rules counted stays counted.
func (d *Domain[O]) Over(jobs ...string) {
	for _, job := range jobs {
		if w := d.jobs[job]; w != nil {
			d.forget(w)
		}
	}
}

// Of is what a job's rule has it do next, whenever that is, if a rule has it.
func (d *Domain[O]) Of(job string) (Due[O], bool) {
	if w := d.jobs[job]; w != nil && w.by != nil {
		return w.next(), true
	}
	return Due[O]{}, false
}

// Next is what the rules have a job do next, with At the time it can happen: the twin's
// Wake. could says of what is due whether the service would have it, and from when: at
// due.At, or later if it knows of a later time. What it wouldn't have now, as in an
// archived repository or on a paused queue, is passed over, and is still due once it
// would.
//
// now is the time of the last event that the twin knows of. Nothing happens before it, so
// jobs that were held up until then go in the order a runner takes them, and not in that
// of their seconds.
func (d *Domain[O]) Next(now time.Time, could func(Due[O]) (time.Time, bool)) (Due[O], bool) {
	var (
		first *work[O]
		at    time.Time
	)
	for _, w := range d.line {
		if first != nil && (w.due.After(at) || first.due.Equal(at)) {
			break // those after it come later, or are taken later
		}
		soonest := later(w.due, now)
		if first != nil && !soonest.Before(at) && w.rank(first) > 0 {
			continue
		}
		due := w.next()
		due.At = soonest
		from, ok := could(due)
		from = later(from, soonest)
		if ok && (first == nil || from.Before(at) || from.Equal(at) && w.rank(first) < 0) {
			first, at = w, from
		}
	}
	if first == nil {
		return Due[O]{}, false
	}
	due := first.next()
	due.At = at
	return due, true
}

func later(a, b time.Time) time.Time {
	if a.Before(b) {
		return b
	}
	return a
}

// State is a rule in force and what it has done.
type State[O any] struct {
	InForce[O]
	// Hits are the jobs it matched, and those it took: a job cancelled before the
	// rule started it was taken too.
	rules.Hits
}

// Rules are the rules in force, oldest first, for the control plane.
func (d *Domain[O]) Rules() []State[O] {
	out := make([]State[O], 0, len(d.inForce))
	for _, r := range d.inForce {
		out = append(out, State[O]{r, d.hits[r.ID]})
	}
	return out
}

// Waiting is a job that isn't over, as the control plane shows it: which rule has it, or that
// none has.
type Waiting[O any] struct {
	Job
	// Started is that it runs. One that somebody other than a rule started isn't here.
	Started bool
	// Next is what its rule has it do next, nil if none has it.
	Next *Due[O]
	// Held is why the service won't have that, in the twin's words, or "".
	Held string
}

// Why has the twin say why the service wouldn't have what is due of a job (Next's could), ""
// if it would.
func (d *Domain[O]) Why(why func(Due[O]) string) { d.why = why }

// Jobs are the jobs that aren't over, but for those that somebody other than a rule started,
// as they were told.
func (d *Domain[O]) Jobs() []Waiting[O] {
	all := slices.SortedFunc(maps.Values(d.jobs), func(a, b *work[O]) int { return cmp.Compare(a.told, b.told) })
	out := make([]Waiting[O], len(all))
	for i, w := range all {
		out[i] = Waiting[O]{Job: w.Job, Started: w.started}
		if w.by == nil {
			continue
		}
		next := w.next()
		out[i].Next = &next
		if d.why != nil {
			out[i].Held = d.why(next)
		}
	}
	return out
}
