// Package jobs says what a build's jobs are doing, and the build: one pure function,
// Plan.Derive, of the build's steps and of what was reported of each job. Its rules,
// and how sure each is, are in docs/buildkite.md, "Builds and jobs".
//
// It remembers nothing: the same steps and reports give the same states, whatever
// order the reports came in. One report is the function's own to whoever keeps a build:
// that a step's turn has come (Job.Turn, handed back as Report.Turn), as what is done to
// an earlier step later, a retry of it, takes that back no more than anything else that
// was. An upload alone does, of a job that nobody has taken: it can put a wait before it. When a state was reached is for them to say too, as they see the states change.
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
	TimingOut       State = "timing_out"
	TimedOut        State = "timed_out"
	Expired         State = "expired"
)

// Pending says whether an upload that replaces "the rest of the pipeline" takes away a
// job in this state: all "but jobs that are already running and jobs that have already
// completed". One that an agent has taken is as one that runs, and a block that was
// opened and a step that was skipped are done (believed).
func (s State) Pending() bool {
	switch s {
	case Waiting, WaitingFailed, Blocked, BlockedFailed, Scheduled:
		return true
	case Unblocked, UnblockedFailed, Broken, Accepted, Running, Finished, Canceling, Canceled, TimingOut, TimedOut, Expired:
	}
	return false
}

// AtWork says whether the job is an agent's now.
func (s State) AtWork() bool {
	return s == Accepted || s == Running || s == Canceling || s == TimingOut
}

// Ended says whether the job is over, at the time that is its end: "finished, canceled,
// timed_out, skipped, or expired" of the pages, of which none is skipped here.
func (s State) Ended() bool {
	return s == Finished || s == Canceled || s == TimedOut || s == Expired
}

// Over is Ended, or that the job's configuration means that it never runs.
func (s State) Over() bool { return s.Ended() || s == Broken }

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
	// Number tells the step from the build's others, and Uploader is the number of the
	// step whose job uploaded it, or nil. A plan with no uploads needs neither.
	Number   int  `json:"number,omitempty"`
	Uploader *int `json:"uploader,omitempty"`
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
	// Turn is that the step's turn had come before now (Job.Turn), for whichever job of it.
	Turn bool
	// Canceled is that somebody cancelled the job alone, TimedOut that it ran for as long
	// as it may, and Expired that nobody took it for so long. A job that was at work is
	// still to end after the first two.
	Canceled, TimedOut, Expired bool
	// Retrying is that it ended and is about to be retried automatically, which makes
	// another job of the step: how it ended counts for nothing.
	Retrying bool
}

// Told is what was reported of a build itself.
type Told struct {
	Canceled bool
	// Started is that some job of it has started, one that was retried since too.
	Started bool
	// Closed is that the build was blocked as it reached its maximum lifetime.
	Closed bool
}

// Job is what a job is doing.
type Job struct {
	State      State
	SoftFailed bool
	// Unblockable is that a block's or an input's turn has come.
	Unblockable bool
	// Turn is that all that the step waited for is over and lets it by, now or once.
	Turn bool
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
	// named is that depends_on says so, or that it uploaded the step, and leave that
	// its failure is allowed. The others are waits, blocks, and what a wait or a block
	// comes after.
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
	in := index(p.steps)
	last, barriers, since := -1, []int(nil), []int(nil)
	for i, s := range p.steps {
		if s.Uploader != nil && s.DependsOn == nil {
			// "By default, all steps depend on the step that uploads them. They will not
			// run until the uploading step is finished": that it failed stops none, as a
			// hook of a job that fails can upload another try of it.
			if on, ok := in.numbers[*s.Uploader]; ok {
				p.needs[i] = append(p.needs[i], need{on: on, named: true, leave: true})
			}
		}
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
			p.name(i, in)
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

// indexed is where the steps of a plan are, by their keys and numbers, and which steps
// each uploaded.
type indexed struct {
	keys    map[string]int
	numbers map[int]int
	uploads map[int][]int
}

func index(list []Step) indexed {
	in := indexed{keys: map[string]int{}, numbers: map[int]int{}, uploads: map[int][]int{}}
	for i, s := range list {
		in.numbers[s.Number] = i
		if s.Key != "" {
			in.keys[s.Key] = i
		}
	}
	for i, s := range list {
		if s.Uploader == nil {
			continue
		}
		if by, ok := in.numbers[*s.Uploader]; ok { // or an upload has replaced it since
			in.uploads[by] = append(in.uploads[by], i)
		}
	}
	return in
}

// name links a step to those its depends_on names, and to those that they uploaded: "if
// step B depends on step A, and step A uploads step C, then step B will also depend on
// step C". What A uploaded itself is no such B, or none of two that name A could run.
func (p Plan) name(i int, in indexed) {
	s := p.steps[i]
	for _, d := range s.DependsOn {
		on, ok := in.keys[d.Step]
		if !ok {
			p.lacks[i] = true
			continue
		}
		leave := s.AllowDependencyFailure || s.ContinueOnFailure
		if d.AllowFailure != nil {
			leave = *d.AllowFailure
		}
		p.needs[i] = append(p.needs[i], need{on: on, named: true, leave: leave})
		uploaded := in.under(on)
		if slices.Contains(uploaded, i) {
			continue
		}
		for _, j := range uploaded {
			p.needs[i] = append(p.needs[i], need{on: j, named: true, leave: leave})
		}
	}
}

// under is every step that one uploaded, and those that they did.
func (in indexed) under(i int) []int {
	out := slices.Clone(in.uploads[i])
	for at := 0; at < len(out); at++ {
		out = append(out, in.uploads[out[at]]...)
	}
	return out
}

// outcome is what a step is to those that wait for it.
type outcome int

const (
	good    outcome = iota // passed, failed softly, skipped, or unblocked
	pending                // of several that a step waits for, a greater one counts before a lesser
	bad                    // failed, or can never run
	stopped                // cancelled or expired, or can never run for that: no leave covers it
)

// before is how the steps before a wait or a block stand, whatever it lets by.
type before struct {
	pending bool    // one isn't over, or isn't again, as it is being retried
	ill     outcome // the worst of those that are: good, bad or stopped
}

func (b before) and(got outcome) before {
	if got == pending {
		b.pending = true
		return b
	}
	b.ill = max(b.ill, got)
	return b
}

// derivation is one reading of a plan's reports.
type derivation struct {
	Plan

	reports  []Report
	outcomes []outcome
	// behind is what is before each wait and block: a failure that a wait let by, or a job
	// that is being retried. A command after it doesn't ask, and the next wait or block does.
	behind []before
	jobs   []Job
	// hard is that a job failed and no soft_fail allows it, active that a job is an
	// agent's or could be, and started that one has been.
	hard, active, started bool
}

// Derive is what the build and its jobs are doing, given a report for each step, of its
// latest job, and what was reported of the build.
func (p Plan) Derive(reports []Report, told Told) Build {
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
	d.started = d.started || told.Started
	if told.Canceled {
		return d.canceled()
	}
	return d.build(told.Closed)
}

// read gives each step's state, without regard to what the build comes to.
func (p Plan) read(reports []Report, hopeless bool) *derivation {
	n := len(p.steps)
	d := &derivation{Plan: p, reports: reports, outcomes: make([]outcome, n), behind: make([]before, n), jobs: make([]Job, n)}
	held := d.held()
	for i := range d.outcomes {
		d.outcomes[i] = pending
	}
	for _, i := range p.order {
		var ready outcome
		ready, d.behind[i] = d.ready(i, hopeless)
		if reports[i].Turn {
			ready = good
		}
		d.outcomes[i], d.jobs[i] = d.step(i, ready, held[i])
		d.jobs[i].Turn = ready == good
	}
	return d
}

// held says of each step whether it waits for somebody to open a block or an input,
// and not only for steps to end: "blocked", and not "waiting".
func (d *derivation) held() []bool {
	held, closed := make([]bool, len(d.steps)), false
	for i, s := range d.steps {
		if s.DependsOn == nil {
			held[i] = closed && s.Kind != steps.KindInput // which waits for no block before it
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
// behind is what stands before it.
func (d *derivation) ready(i int, hopeless bool) (out outcome, behind before) {
	s := d.steps[i]
	if d.lacks[i] {
		out = pending
		if hopeless {
			return bad, behind
		}
	}
	for _, n := range d.needs[i] {
		got := d.outcomes[n.on]
		if n.named {
			if got == bad && n.leave {
				got = good
			}
			out = max(out, got)
			continue
		}
		if !d.steps[n.on].barrier() {
			behind = behind.and(got)
			continue
		}
		// Nothing gets past a wait that can never end. One that ends lets a command by, and
		// the next wait or block looks behind it.
		out, behind = max(out, got), behind.and(d.behind[n.on].ill)
		behind.pending = behind.pending || d.behind[n.on].pending
	}
	if s.barrier() && behind.pending {
		out = max(out, pending)
	}
	if s.barrier() && (behind.ill != bad || !s.ContinueOnFailure) {
		out = max(out, behind.ill)
	}
	return out, behind
}

// step is what a job is doing, by what was reported of it, or else by whether it could
// run.
func (d *derivation) step(i int, ready outcome, held bool) (outcome, Job) {
	s, r := d.steps[i], d.reports[i]
	d.started = d.started || r.Started
	switch {
	case s.Skip:
		return good, Job{State: Broken}
	case r.Canceled, r.Expired, r.TimedOut, r.Exit != nil && !r.Late:
		return d.ended(i)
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
	if ready != pending {
		state = state.failed()
	}
	return ready, Job{State: state}
}

// ended is what a job is that has ended, or has been told to: a command's.
func (d *derivation) ended(i int) (outcome, Job) {
	s, r := d.steps[i], d.reports[i]
	job, how := Job{State: Finished}, bad
	switch {
	case r.Expired:
		job.State, how = Expired, stopped
	case r.Canceled:
		job.State, how = Canceled, stopped
	case r.TimedOut:
		job.State = TimedOut
	}
	if r.Exit == nil && r.Started && !r.Expired { // its agent is still to stop it
		job.State = Canceling
		if !r.Canceled {
			job.State = TimingOut
		}
		d.active = true
		return pending, job
	}
	// One that was stopped may have no status, or 0 from an older agent: any will do for it.
	job.SoftFailed = r.Exit != nil && s.Soft(*r.Exit) || job.State != Finished && s.SoftFail.Any
	switch {
	case r.Late: // which decides nothing: what waited for it was cancelled with the build
		return pending, job
	case r.Retrying:
		d.active = true
		return pending, job
	case job.SoftFailed, job.State == Finished && *r.Exit == 0:
		return good, job
	}
	d.hard = true
	return how, job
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

func (d *derivation) build(closed bool) Build {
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
			b.Jobs[i] = Job{State: j.State.failed(), SoftFailed: j.SoftFailed, Turn: j.Turn}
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
		if closed { // "marking a blocked build as passed or failed does not approve its block"
			b.State, b.BlockedState = BuildState(b.BlockedState), ""
			for i := range b.Jobs {
				b.Jobs[i].Unblockable = false
			}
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
				b.Jobs[i] = Job{State: Canceled, Turn: j.Turn}
				continue
			}
			b.Jobs[i], b.State = Job{State: Canceling, Turn: j.Turn}, BuildCanceling
		case Canceling, TimingOut:
			b.State = BuildCanceling
		case Waiting, Blocked, Scheduled, Accepted:
			b.Jobs[i] = Job{State: Canceled, Turn: j.Turn}
		case WaitingFailed, BlockedFailed, Unblocked, UnblockedFailed, Broken, Finished, Canceled, TimedOut, Expired:
		}
	}
	return b
}
