// Package jobs says what a build's jobs are doing, and the build: one pure function,
// Plan.Derive, of the build's steps and of what was reported of each job. Its rules,
// and how sure each is, are in docs/buildkite.md, "Builds and jobs".
//
// It remembers nothing: the same steps and reports give the same states, whatever
// order the reports came in, so a report that is taken back (a job retried) needs no
// rule of its own. When a state was reached is for whoever keeps a build to say, as it
// sees the states change.
package jobs

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

// ErrCycle means steps that wait for each other, so that none could ever run. No page
// says what Buildkite does with them.
var ErrCycle = errors.New("steps that wait for each other")

// State is a job's, by Buildkite's internal names, which are the GraphQL API's.
type State string

// The states a job can be in so far. docs/buildkite.md has the others.
const (
	Waiting         State = "waiting"
	WaitingFailed   State = "waiting_failed"
	Blocked         State = "blocked"
	BlockedFailed   State = "blocked_failed"
	Unblocked       State = "unblocked"
	UnblockedFailed State = "unblocked_failed"
	Broken          State = "broken"
	Scheduled       State = "scheduled"
	Accepted        State = "accepted"
	Running         State = "running"
	Finished        State = "finished"
	Canceling       State = "canceling"
	Canceled        State = "canceled"
)

// REST is the state as the REST API has it, which "flattens finished into passed or
// failed based on the job's exit status". A wait that is over has none, and passed.
func (s State) REST(exit *int) string {
	switch {
	case s != Finished:
		return string(s)
	case exit == nil || *exit == 0:
		return "passed"
	}
	return "failed"
}

// BuildState is a build's, by the internal names too.
type BuildState string

// The states a build can be in so far.
const (
	BuildScheduled BuildState = "scheduled"
	BuildRunning   BuildState = "running"
	BuildFailing   BuildState = "failing"
	BuildBlocked   BuildState = "blocked"
	BuildPassed    BuildState = "passed"
	BuildFailed    BuildState = "failed"
	BuildNotRun    BuildState = "not_run"
	BuildCanceling BuildState = "canceling"
	BuildCanceled  BuildState = "canceled"
)

// Over says whether the build is marked as finished: "passed, failed, paused,
// canceled" of the REST pages, where one that is paused is blocked, and not run.
func (s BuildState) Over() bool {
	switch s {
	case BuildBlocked, BuildPassed, BuildFailed, BuildNotRun, BuildCanceled:
		return true
	case BuildScheduled, BuildRunning, BuildFailing, BuildCanceling:
	}
	return false
}

// Step is what of a step decides when its job runs and what comes of it.
type Step struct {
	Kind steps.Kind `json:"kind"`
	Key  string     `json:"key,omitempty"`
	// DependsOn is nil if waits and blocks order the step, as steps.Step has it.
	DependsOn              []steps.Dependency `json:"depends_on"`
	AllowDependencyFailure bool               `json:"allow_dependency_failure,omitempty"`
	ContinueOnFailure      bool               `json:"continue_on_failure,omitempty"` // a wait's
	Skip                   bool               `json:"skip,omitempty"`                // a command's
	SoftFail               steps.SoftFail     `json:"soft_fail,omitzero"`            // a command's
	BlockedState           string             `json:"blocked_state,omitempty"`       // a block's or an input's
}

// Of is what of a step that was read matters here.
func Of(s steps.Step) Step {
	out := Step{Kind: s.Kind, Key: s.Key, DependsOn: s.DependsOn, AllowDependencyFailure: s.AllowDependencyFailure}
	switch s.Kind {
	case steps.KindCommand:
		out.Skip, out.SoftFail = s.Command.Skip, s.Command.SoftFail
	case steps.KindWait:
		out.ContinueOnFailure = s.Wait.ContinueOnFailure
	case steps.KindBlock, steps.KindInput:
		out.BlockedState = s.Block.BlockedState
	}
	return out
}

// Soft says whether an exit status is a failure that the step allows.
func (s Step) Soft(exit int) bool {
	if exit == 0 {
		return false
	}
	return s.SoftFail.Any || slices.Contains(s.SoftFail.ExitStatuses, exit)
}

// gate is a step that somebody has to open: a block or an input.
func (s Step) gate() bool { return s.Kind == steps.KindBlock || s.Kind == steps.KindInput }

// barrier is a step that those after it wait for: a wait or a block.
func (s Step) barrier() bool { return s.Kind == steps.KindBlock || s.Kind == steps.KindWait }

// Report is what was reported of a job. The zero value is nothing.
type Report struct {
	Accepted, Started bool // by an agent
	Exit              *int // the status its command ended with, or nil
	// Late is that it ended once the build had been cancelled.
	Late      bool
	Unblocked bool // by a person
}

// Job is what a job is doing.
type Job struct {
	State      State
	SoftFailed bool
	// Unblockable is that a block's or an input's turn has come.
	Unblockable bool
}

// Build is what a build is doing, and each of its jobs, in the order of the steps.
type Build struct {
	State BuildState
	// BlockedState is what a blocked build is meanwhile, and empty for any other.
	BlockedState string
	Jobs         []Job
}

// REST is the build's state as the REST API has it, where "the state of a build does
// not return the value blocked".
func (b Build) REST() string {
	if b.State == BuildBlocked {
		return b.BlockedState
	}
	return string(b.State)
}

// Plan is a build's steps with what each waits for worked out. Create one with New.
type Plan struct {
	steps []Step
	needs [][]need
	order []int  // every step after those it needs
	lacks []bool // whether a step depends on one that isn't in the build
	// doomed are the steps that wait, however far, for one that lacks its dependency.
	doomed []bool
}

// need is one step that another waits for.
type need struct {
	on int
	// named is that depends_on says so, and leave that its failure is allowed. The
	// others are waits, blocks, and what a wait or a block comes after.
	named, leave bool
}

// New is the plan of a build's steps, in the build's order.
func New(list []Step) (Plan, error) {
	p := Plan{steps: list, needs: make([][]need, len(list)), lacks: make([]bool, len(list)), doomed: make([]bool, len(list))}
	p.link()
	users, missing := make([][]int, len(list)), make([]int, len(list))
	for i, needs := range p.needs {
		missing[i] = len(needs)
		for _, n := range needs {
			users[n.on] = append(users[n.on], i)
		}
	}
	for i := range list {
		if missing[i] == 0 {
			p.order = append(p.order, i)
		}
	}
	for at := 0; at < len(p.order); at++ {
		i := p.order[at]
		p.doomed[i] = p.doomed[i] || p.lacks[i]
		for _, user := range users[i] {
			p.doomed[user] = p.doomed[user] || p.doomed[i]
			if missing[user]--; missing[user] == 0 {
				p.order = append(p.order, user)
			}
		}
	}
	for i := range list {
		if missing[i] > 0 {
			return Plan{}, fmt.Errorf("%w: steps[%d] is one", ErrCycle, i)
		}
	}
	return p, nil
}

// link finds what each step needs. A step with no depends_on is ordered by the waits
// and blocks before it, and one of those by everything before it; an input is ordered
// by nothing and orders nothing. It is enough to need the last wait or block that is
// itself ordered so, which has all before it behind it, and what came since.
func (p Plan) link() {
	keys := map[string]int{}
	for i, s := range p.steps {
		if s.Key != "" {
			keys[s.Key] = i
		}
	}
	last, barriers, since := -1, []int(nil), []int(nil)
	for i, s := range p.steps {
		implicit := func(on []int) {
			if last >= 0 {
				p.needs[i] = append(p.needs[i], need{on: last})
			}
			for _, j := range on {
				p.needs[i] = append(p.needs[i], need{on: j})
			}
		}
		switch {
		case s.DependsOn != nil:
			p.name(i, keys)
		case s.barrier():
			implicit(since)
			last, barriers, since = i, nil, nil
			continue
		case s.Kind == steps.KindCommand:
			implicit(barriers)
		}
		if s.Kind == steps.KindInput {
			continue
		}
		since = append(since, i)
		if s.barrier() {
			barriers = append(barriers, i)
		}
	}
}

// name links a step to those its depends_on names.
func (p Plan) name(i int, keys map[string]int) {
	s := p.steps[i]
	for _, d := range s.DependsOn {
		on, ok := keys[d.Step]
		if !ok {
			p.lacks[i] = true
			continue
		}
		leave := s.AllowDependencyFailure || s.ContinueOnFailure
		if d.AllowFailure != nil {
			leave = *d.AllowFailure
		}
		p.needs[i] = append(p.needs[i], need{on: on, named: true, leave: leave})
	}
}

// outcome is what a step is to those that wait for it.
type outcome int

const (
	pending outcome = iota
	good            // passed, failed softly, skipped, or unblocked
	bad             // failed, or can never run
)

// derivation is one reading of a plan's reports.
type derivation struct {
	Plan

	reports  []Report
	outcomes []outcome
	// despite are the waits that end though something before them failed, which a
	// later wait or block doesn't forgive.
	despite []bool
	jobs    []Job
	// hard is that a job failed and no soft_fail allows it, active that a job is an
	// agent's or could be, and started that one has been.
	hard, active, started bool
}

// Derive is what the build and its jobs are doing, given a report for each step, and
// whether the build was cancelled.
func (p Plan) Derive(reports []Report, canceled bool) Build {
	d := p.read(reports, false)
	// A dependency may yet be uploaded while a step that doesn't wait for it, too, has
	// still to run. After that it never comes, which fails the build.
	hopeless := false
	for i, lacks := range p.lacks {
		hopeless = hopeless || lacks
		if !p.doomed[i] && d.outcomes[i] == pending {
			hopeless = false
			break
		}
	}
	if hopeless {
		d = p.read(reports, true)
		d.hard = true
	}
	if canceled {
		return d.canceled()
	}
	return d.build()
}

// read gives each step's state, without regard to what the build comes to.
func (p Plan) read(reports []Report, hopeless bool) *derivation {
	n := len(p.steps)
	d := &derivation{Plan: p, reports: reports, outcomes: make([]outcome, n), despite: make([]bool, n), jobs: make([]Job, n)}
	held := d.held()
	for _, i := range p.order {
		var ready outcome
		ready, d.despite[i] = d.ready(i, hopeless)
		d.outcomes[i], d.jobs[i] = d.step(i, ready, held[i])
	}
	return d
}

// held says of each step whether it waits for somebody to open a block or an input,
// and not only for steps to end: "blocked", and not "waiting".
func (d *derivation) held() []bool {
	held, closed := make([]bool, len(d.steps)), false
	for i, s := range d.steps {
		if s.DependsOn == nil {
			held[i] = closed // which means nothing to an input: its turn is come
		}
		for _, n := range d.needs[i] {
			if n.named && d.steps[n.on].gate() && !d.reports[n.on].Unblocked {
				held[i] = true
			}
		}
		if s.Kind == steps.KindBlock && !d.reports[i].Unblocked {
			closed = true
		}
	}
	return held
}

// ready is whether what a step waits for is over, and if so whether the step can run.
// despite is that something before it failed, which it lets by.
func (d *derivation) ready(i int, hopeless bool) (_ outcome, despite bool) {
	out, s := good, d.steps[i]
	if d.lacks[i] {
		if hopeless {
			return bad, false
		}
		out = pending
	}
	for _, n := range d.needs[i] {
		got, failed := d.outcomes[n.on], false
		switch {
		case n.named:
			failed = got == bad && !n.leave
		case d.steps[n.on].barrier():
			// Nothing gets past a wait that can never end. One that ends despite a
			// failure lets a command by, and the next wait or block looks behind it.
			failed = got == bad || d.despite[n.on] && s.barrier() && !s.ContinueOnFailure
			despite = despite || d.despite[n.on]
		case got == bad:
			failed, despite = !s.ContinueOnFailure, true
		}
		if got == pending {
			out = pending
		}
		if failed {
			return bad, false
		}
	}
	return out, despite && s.barrier()
}

// step is what a job is doing, by what was reported of it, or else by whether it could
// run.
func (d *derivation) step(i int, ready outcome, held bool) (outcome, Job) {
	s, r := d.steps[i], d.reports[i]
	d.started = d.started || r.Started
	switch {
	case s.Skip:
		return good, Job{State: Broken}
	case r.Exit != nil && !r.Late:
		if soft := s.Soft(*r.Exit); *r.Exit == 0 || soft {
			return good, Job{State: Finished, SoftFailed: soft}
		}
		d.hard = true
		return bad, Job{State: Finished}
	case r.Started:
		d.active = true
		return pending, Job{State: Running}
	case r.Accepted:
		d.active = true
		return pending, Job{State: Accepted}
	case r.Unblocked:
		return good, Job{State: Unblocked}
	case ready == good && s.gate():
		return pending, Job{State: Blocked, Unblockable: true}
	case ready == good && s.Kind == steps.KindWait:
		return good, Job{State: Finished}
	case ready == good:
		d.active = true
		return pending, Job{State: Scheduled}
	}
	state := Waiting
	if held {
		state = Blocked
	}
	if ready == bad {
		state = state.failed()
	}
	return ready, Job{State: state}
}

// failed is what becomes of a state when the build fails, or the job can never run.
func (s State) failed() State {
	switch s { //nolint:exhaustive // the others stay
	case Waiting:
		return WaitingFailed
	case Blocked:
		return BlockedFailed
	case Unblocked:
		return UnblockedFailed
	default:
		return s
	}
}

func (d *derivation) build() Build {
	b := Build{Jobs: d.jobs}
	first := -1
	for i, j := range d.jobs {
		if j.Unblockable {
			first = i
			break
		}
	}
	switch {
	case d.hard && d.active:
		b.State = BuildFailing
	case d.hard:
		b.State = BuildFailed
		for i, j := range b.Jobs {
			b.Jobs[i] = Job{State: j.State.failed(), SoftFailed: j.SoftFailed}
		}
	case d.active && d.started:
		b.State = BuildRunning
	case d.active:
		b.State = BuildScheduled
	case first >= 0:
		b.State, b.BlockedState = BuildBlocked, d.steps[first].BlockedState
		if b.BlockedState == "" {
			b.BlockedState = string(BuildPassed) // "The default is passed"
		}
	case d.allSkipped():
		b.State = BuildNotRun
	default:
		b.State = BuildPassed
	}
	return b
}

// allSkipped is whether every step but the waits between them was.
func (d *derivation) allSkipped() bool {
	skipped := false
	for _, s := range d.steps {
		if !s.Skip && s.Kind != steps.KindWait {
			return false
		}
		skipped = skipped || s.Skip
	}
	return skipped
}

// canceled is a build that was cancelled: a job that runs is stopped by its agent, and
// any other that isn't over is cancelled at once.
func (d *derivation) canceled() Build {
	b := Build{State: BuildCanceled, Jobs: d.jobs}
	for i, j := range d.jobs {
		switch j.State {
		case Running:
			if d.reports[i].Exit != nil {
				b.Jobs[i] = Job{State: Canceled}
				continue
			}
			b.Jobs[i], b.State = Job{State: Canceling}, BuildCanceling
		case Waiting, Blocked, Scheduled, Accepted:
			b.Jobs[i] = Job{State: Canceled}
		case WaitingFailed, BlockedFailed, Unblocked, UnblockedFailed, Broken, Finished, Canceling, Canceled:
		}
	}
	return b
}
