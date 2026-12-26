package runners

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/rules"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
}

// Due is something a rule has a job do next.
type Due[O any] struct {
	At  time.Time
	Job string
	// Rule is the ID of the rule that has the job.
	Rule int64
	// Ends says the job ends, with Outcome. Else it starts, and Outcome is what is to
	// come, or nil if nothing is.
	Ends    bool
	Outcome *O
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
}

// RuleID implements rules.Rule.
func (r InForce[O]) RuleID() int64 { return r.ID }

// work is a job that waits, or that a rule has started and will end.
type work[O any] struct {
	Job
	// by is the rule that has it, nil while none does, and due is when that rule
	// starts it, or once it has started, ends it.
	by      *InForce[O]
	due     time.Time
	started bool
	stopped bool
}

// Domain implements eventlog.Domain. A twin gives it to its log beside the domain
// that has its jobs, which holds it: its state is a function of the rules' events
// and of what that domain says as it applies its own.
type Domain[O any] struct {
	valid   func(O) error
	inForce []InForce[O]
	hits    rules.Counts
	// jobs are in the order a runner takes them: by priority, then as they were told.
	jobs []*work[O]
}

// New returns the domain. valid refuses an outcome no job can have, wrapping
// eventlog.ErrInvalid. One that gets past it, and that the twin's Check then refuses
// as the job ends, is passed over (Dues), and the job never ends.
func New[O any](valid func(O) error) *Domain[O] {
	return &Domain[O]{valid: valid, hits: rules.Counts{}}
}

// Payloads implements eventlog.Domain.
func (*Domain[O]) Payloads() []eventlog.Payload {
	return []eventlog.Payload{Scripted[O]{}, Cleared{}}
}

// Check implements eventlog.Domain.
func (d *Domain[O]) Check(ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) scripts runners, not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, ev.Actor)
	}
	p, ok := ev.Payload.(Scripted[O])
	if !ok {
		return nil
	}
	if err := p.Validate(); err != nil || p.Outcome == nil {
		return err
	}
	return d.valid(*p.Outcome)
}

// Apply implements eventlog.Domain. A new rule meets the jobs that wait already.
func (d *Domain[O]) Apply(ev eventlog.Event) {
	switch p := ev.Payload.(type) {
	case Scripted[O]:
		rule := InForce[O]{ID: ev.Seq, At: ev.At, Rule: p.Rule}
		d.inForce = append(d.inForce, rule)
		for _, w := range d.jobs {
			if !w.started {
				d.meet(ev.At, w, []InForce[O]{rule})
			}
		}
	case Cleared:
		d.inForce, d.hits = nil, rules.Counts{}
		for _, w := range d.jobs {
			if !w.started {
				w.by = nil
			}
		}
	}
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
	w.by, w.due = &rule, at.Add(seconds(rule.StartAfter))
}

func seconds(n int64) time.Duration { return time.Duration(n) * time.Second }

// Wait says the jobs wait for a runner, from now on: anyone could start them. Those
// that begin to wait at once are told together. One it was told of, and that isn't
// over, isn't told twice.
func (d *Domain[O]) Wait(at time.Time, jobs ...Job) {
	jobs = slices.Clone(jobs)
	slices.SortStableFunc(jobs, func(a, b Job) int { return cmp.Compare(b.Priority, a.Priority) })
	for _, j := range jobs {
		if d.find(j.ID) >= 0 {
			continue
		}
		w := &work[O]{Job: j}
		behind := slices.IndexFunc(d.jobs, func(o *work[O]) bool { return o.Priority < j.Priority })
		if behind < 0 {
			behind = len(d.jobs)
		}
		d.jobs = slices.Insert(d.jobs, behind, w)
		d.meet(at, w, d.inForce)
	}
}

// Start says a runner has the job, whoever says so. If it is the start a rule has
// due, that rule ends it, counting from now. One before that is somebody else's, who
// ends it.
func (d *Domain[O]) Start(at time.Time, job string) {
	i := d.find(job)
	if i < 0 || d.jobs[i].started {
		return
	}
	w := d.jobs[i]
	if w.by == nil || at.Before(w.due) || w.by.RunFor == nil {
		d.forget(i)
		return
	}
	w.started, w.due = true, at.Add(seconds(*w.by.RunFor))
}

// Stop says a running job is asked to stop, but isn't over until its runner says
// so. A rule that would have ended it later ends it now. One that never would still
// doesn't, as a runner that was lost. A service that ends the job itself says Over.
func (d *Domain[O]) Stop(at time.Time, job string) {
	i := d.find(job)
	if i < 0 || !d.jobs[i].started {
		return
	}
	w := d.jobs[i]
	w.stopped = true
	if at.Before(w.due) {
		w.due = at
	}
}

// Over says the jobs wait for nobody and nobody runs them: they ended, however and by
// whoever's word, or were cancelled, or are gone with what they were part of. No rule
// says any more of them. What their rules counted stays counted.
func (d *Domain[O]) Over(jobs ...string) {
	for _, job := range jobs {
		if i := d.find(job); i >= 0 {
			d.forget(i)
		}
	}
}

func (d *Domain[O]) find(job string) int {
	return slices.IndexFunc(d.jobs, func(w *work[O]) bool { return w.ID == job })
}

func (d *Domain[O]) forget(i int) { d.jobs = slices.Delete(d.jobs, i, i+1) }

// Dues are what the rules have the jobs do next, the earliest first, and of one
// second in the order a runner takes jobs: the next thing of each, whether or not
// its time has come. The twin's Wake is the first that its own Check takes: one the
// service wouldn't do now, as in an archived repository or on a paused queue, is
// passed over, and is still due once it would.
func (d *Domain[O]) Dues() []Due[O] {
	var out []Due[O]
	for _, w := range d.jobs {
		if w.by != nil {
			out = append(out, Due[O]{At: w.due, Job: w.ID, Rule: w.by.ID, Ends: w.started, Outcome: w.by.Outcome, Stopped: w.stopped})
		}
	}
	slices.SortStableFunc(out, func(a, b Due[O]) int { return a.At.Compare(b.At) })
	return out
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
