package jobs_test

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// model is the rules a second time, written from the pages' sentences and not from
// Derive: each looks at every step it speaks of, and they are asked again until none
// says anything else. It is slow, and shares nothing but the types.
type model struct {
	list     []jobs.Step
	reports  []jobs.Report
	hopeless bool // of the steps that aren't there
	// fate is what has been settled of a step: ran, broke, never, stopped, open, skipped.
	// One is stopped that was cancelled or expired, or can't run for that.
	fate []string
	// let are the steps that were let go at some moment before.
	let []bool
}

// before is every step above one, but the inputs, which nobody waits for unless they
// say so.
func (m model) before(i int) []int {
	var out []int
	for j := range i {
		if m.list[j].Kind != steps.KindInput {
			out = append(out, j)
		}
	}
	return out
}

func (m model) isBarrier(j int) bool {
	return m.list[j].Kind == steps.KindWait || m.list[j].Kind == steps.KindBlock
}

func (m model) find(key string) int {
	return slices.IndexFunc(m.list, func(s jobs.Step) bool { return s.Key == key })
}

// camefrom says whether a step was uploaded by another, or by what that uploaded.
func (m model) camefrom(i, j int) bool {
	for by := m.list[i].Uploader; by != nil; by = m.list[*by].Uploader {
		if *by == j {
			return true
		}
	}
	return false
}

// brings are the steps that count as another to one that names it: itself and "all steps
// uploaded by that step", but for one of those.
func (m model) brings(j, i int) []int {
	out := []int{j}
	for k := range m.list {
		if m.camefrom(k, j) && !m.camefrom(i, j) {
			out = append(out, k)
		}
	}
	return out
}

// waitsFor is every step that has a say in when another runs, and whether it also
// names one that isn't there.
func (m model) waitsFor(i int) (on []int, lacks bool) {
	on, lacks = m.waitsForOthers(i)
	if s := m.list[i]; s.Uploader != nil && s.DependsOn == nil {
		on = append(on, *s.Uploader) // "will not run until the uploading step is finished"
	}
	return on, lacks
}

func (m model) waitsForOthers(i int) (on []int, lacks bool) {
	s := m.list[i]
	if s.DependsOn != nil {
		for _, d := range s.DependsOn {
			if j := m.find(d.Step); j >= 0 {
				on = append(on, m.brings(j, i)...)
			} else {
				lacks = true
			}
		}
		return on, lacks
	}
	switch s.Kind {
	case steps.KindInput:
	case steps.KindCommand:
		on = slices.DeleteFunc(m.before(i), func(j int) bool { return !m.isBarrier(j) })
	case steps.KindWait, steps.KindBlock:
		on = m.before(i)
	}
	return on, false
}

// says is what one step says to another that waits for it: go, stop, never ("if you cancel
// a job, any subsequent steps with allow_dependency_failure: true do not execute"), or
// nothing yet.
func (m model) says(j, i int) string {
	s, fate := m.list[i], m.fate[j]
	if fate == "" {
		return ""
	}
	if fate == "stopped" {
		return "never"
	}
	ill := fate == "broke" || fate == "never"
	if s.DependsOn != nil {
		for _, d := range s.DependsOn {
			named := m.find(d.Step)
			if named < 0 || !slices.Contains(m.brings(named, i), j) {
				continue
			}
			leave := s.AllowDependencyFailure || s.Kind == steps.KindWait && s.ContinueOnFailure
			if d.AllowFailure != nil {
				leave = *d.AllowFailure
			}
			if ill && !leave {
				return "stop"
			}
		}
		return "go"
	}
	if others, _ := m.waitsForOthers(i); !slices.Contains(others, j) {
		return "go" // its uploader, which has only to end
	}
	// "If there's a failure followed by a regular wait step, nothing after the wait
	// step will run, including any subsequent wait steps with continue_on_failure."
	if m.isBarrier(j) && ill || ill && !s.ContinueOnFailure {
		return "stop"
	}
	return "go"
}

func (m model) settle(i int) string { //nolint:funlen // each fate in turn
	s, r := m.list[i], m.reports[i]
	switch {
	case s.Skip:
		return "skipped"
	case r.Retrying:
		return ""
	case (r.Canceled || r.TimedOut) && r.Started && r.Exit == nil:
		return "" // its agent stops it
	case r.Late && (r.Canceled || r.TimedOut):
		return "" // it decides nothing any more
	case s.SoftFail.Any && (r.Canceled || r.Expired || r.TimedOut):
		return "ran"
	case r.Canceled || r.Expired || r.TimedOut:
		switch {
		case r.Exit != nil && slices.Contains(s.SoftFail.ExitStatuses, *r.Exit):
			return "ran"
		case r.TimedOut && !r.Canceled:
			return "broke"
		}
		return "stopped"
	case r.Exit != nil && !r.Late:
		if *r.Exit == 0 || s.SoftFail.Any || slices.Contains(s.SoftFail.ExitStatuses, *r.Exit) {
			return "ran"
		}
		return "broke"
	case r.Started || r.Accepted:
		return ""
	case r.Unblocked:
		return "open"
	}
	on, lacks := m.waitsFor(i)
	if m.let[i] {
		on, lacks = nil, false
	}
	if lacks && m.hopeless {
		return "never"
	}
	all, verdict := !lacks, ""
	for _, j := range on {
		switch m.says(j, i) {
		case "never":
			return "stopped"
		case "stop":
			verdict = "never"
		case "":
			all = false
		}
	}
	if verdict != "" {
		return verdict
	}
	if all && s.Kind == steps.KindWait {
		return "ran"
	}
	if all {
		return "ready"
	}
	return ""
}

// run asks each step again until none says anything else than before.
func (m model) run() []string {
	m.fate = make([]string, len(m.list))
	ready := make([]bool, len(m.list))
	for changed := true; changed; {
		changed = false
		for i := range m.list {
			fate := m.settle(i)
			if ready[i] = fate == "ready"; ready[i] {
				fate = "" // to the others
			}
			if fate != m.fate[i] {
				m.fate[i], changed = fate, true
			}
		}
	}
	out := slices.Clone(m.fate)
	for i := range out {
		if ready[i] {
			out[i] = "ready"
		}
	}
	return out
}

// needsMissing is whether a step waits, however far, for one that isn't there. ok is
// false if steps wait for each other.
func (m model) needsMissing(i int, path []int) (missing, ok bool) {
	if slices.Contains(path, i) {
		return false, false
	}
	on, lacks := m.waitsFor(i)
	missing = lacks
	for _, j := range on {
		far, ok := m.needsMissing(j, append(slices.Clone(path), i))
		if !ok {
			return false, false
		}
		missing = missing || far
	}
	return missing, true
}

// build is a build in told's words.
func (m model) build(told jobs.Told) string { //nolint:gocognit // each sentence in turn
	fates := m.run()
	hopeless, wants := true, false
	for i := range m.list {
		_, lacks := m.waitsFor(i)
		wants = wants || lacks
		if far, _ := m.needsMissing(i, nil); !far && (fates[i] == "" || fates[i] == "ready") {
			hopeless = false
		}
	}
	if m.hopeless = hopeless && wants; m.hopeless {
		fates = m.run()
	}
	agents, started, broke, gate := false, told.Started, m.hopeless, -1
	for i, s := range m.list {
		r := m.reports[i]
		started = started || r.Started
		over := r.Expired || r.Canceled && !r.Started || (r.Canceled || r.TimedOut) && r.Exit != nil || r.Exit != nil && !r.Late
		broke = broke || fates[i] == "broke" || fates[i] == "stopped" && (r.Canceled || r.Expired)
		atWork := (r.Accepted || r.Started) && !over || r.Retrying
		agents = agents || atWork || s.Kind == steps.KindCommand && fates[i] == "ready"
		if s.Kind != steps.KindCommand && fates[i] == "ready" && gate < 0 {
			gate = i
		}
	}
	for i := range m.list { // what was let go once isn't held again
		m.let[i] = m.let[i] || fates[i] == "ready" || m.list[i].Kind == steps.KindWait && fates[i] == "ran" || m.reports[i].Accepted
	}
	canceled := told.Canceled
	over := broke && !agents && !canceled // "when the build failed"
	words := make([]string, len(m.list))
	stopping := false
	for i := range m.list {
		words[i] = m.job(i, fates[i], over, canceled)
		stopping = stopping || words[i] == "canceling" || words[i] == "timing_out"
		if told.Closed {
			words[i] = strings.TrimSuffix(words[i], "?")
		}
	}
	if told.Closed { // "Passed", "Passed", or "Failed"; and "Blocked jobs remain blocked"
		how := "passed"
		if m.list[gate].BlockedState != "" {
			how = m.list[gate].BlockedState
		}
		return how + ": " + strings.Join(words, " ")
	}
	return m.state(canceled, stopping, broke, agents, started, gate) + ": " + strings.Join(words, " ")
}

func (m model) state(canceled, stopping, broke, agents, started bool, gate int) string {
	switch {
	case canceled && stopping:
		return "canceling"
	case canceled:
		return "canceled"
	case broke && agents:
		return "failing"
	case broke:
		return "failed"
	case agents && started:
		return "running"
	case agents:
		return "scheduled"
	case gate >= 0 && m.list[gate].BlockedState != "":
		return "blocked(" + m.list[gate].BlockedState + ")"
	case gate >= 0:
		return "blocked(passed)"
	}
	did := slices.DeleteFunc(slices.Clone(m.list), func(s jobs.Step) bool { return s.Kind == steps.KindWait })
	if len(did) > 0 && !slices.ContainsFunc(did, func(s jobs.Step) bool { return !s.Skip }) {
		return "not_run"
	}
	return "passed"
}

// stoppedJob is a job that somebody or time stopped, or that ends to be retried.
func stoppedJob(s jobs.Step, r jobs.Report) string {
	var word string
	soft := s.SoftFail.Any || r.Exit != nil && slices.Contains(s.SoftFail.ExitStatuses, *r.Exit)
	switch {
	case r.Expired:
		word = "expired"
	case r.Canceled && r.Started && r.Exit == nil:
		return "canceling"
	case r.Canceled:
		word = "canceled"
	case r.TimedOut && r.Exit == nil:
		return "timing_out"
	case r.TimedOut:
		word = "timed_out"
	case r.Retrying:
		word, soft = "finished", soft && *r.Exit != 0
	default:
		return ""
	}
	if soft {
		word += "~"
	}
	return word
}

func (m model) job(i int, fate string, over, canceled bool) string {
	s, r := m.list[i], m.reports[i]
	if word := stoppedJob(s, r); word != "" {
		return word
	}
	if canceled && (fate == "" || fate == "ready") {
		if r.Started && r.Exit == nil {
			return "canceling"
		}
		return "canceled"
	}
	switch {
	case fate == "skipped":
		return "broken"
	case r.Exit != nil:
		if fate == "ran" && *r.Exit != 0 {
			return "finished~"
		}
		return "finished"
	case r.Started:
		return "running"
	case r.Accepted:
		return "accepted"
	case fate == "ran":
		return "finished"
	case fate == "ready" && s.Kind == steps.KindCommand:
		return "scheduled"
	}
	word := "waiting"
	on, _ := m.waitsFor(i)
	for _, j := range on {
		if k := m.list[j].Kind; (k == steps.KindBlock || k == steps.KindInput) && !m.reports[j].Unblocked {
			word = "blocked"
		}
	}
	switch {
	case fate == "open":
		word = "unblocked"
	case fate == "ready" && !over:
		return "blocked?" // or none of them any more, if the build is closed
	case fate == "ready":
		word = "blocked"
	}
	if over || fate == "never" || fate == "stopped" {
		word += "_failed"
	}
	return word
}

func randomSteps(r *rng.Source) []jobs.Step { //nolint:gocognit // each attribute in turn
	list := make([]jobs.Step, 1+r.IntN(9))
	one := func(n int) bool { return r.IntN(n) == 0 }
	for i := range list {
		s := jobs.Step{Kind: steps.KindCommand, Key: "s" + strconv.Itoa(i), Number: i}
		if i > 0 && one(3) {
			if by := r.IntN(i); list[by].Kind == steps.KindCommand && !list[by].Skip {
				s.Uploader = &by
			}
		}
		switch r.IntN(10) {
		case 0, 1, 2:
			s.Kind, s.ContinueOnFailure = steps.KindWait, one(2)
		case 3:
			s.Kind, s.BlockedState = steps.KindBlock, []string{"", "passed", "failed", "running"}[r.IntN(4)]
		case 4:
			s.Kind = steps.KindInput
		default:
			s.Skip = one(8)
			switch r.IntN(6) {
			case 0:
				s.SoftFail.Any = true
			case 1:
				s.SoftFail.ExitStatuses = []int{2}
			}
		}
		if one(3) {
			s.DependsOn = []steps.Dependency{}
			for range r.IntN(3) {
				d := steps.Dependency{Step: "s" + strconv.Itoa(r.IntN(len(list)+1))} // the last isn't there
				if !one(4) && i > 0 {
					d.Step = "s" + strconv.Itoa(r.IntN(i))
				}
				if one(3) {
					d.AllowFailure = new(one(2))
				}
				if !slices.ContainsFunc(s.DependsOn, func(o steps.Dependency) bool { return o.Step == d.Step }) {
					s.DependsOn = append(s.DependsOn, d)
				}
			}
			s.AllowDependencyFailure = one(3)
		}
		list[i] = s
	}
	return list
}

// play is a random build as it goes.
type play struct {
	r       *rng.Source
	list    []jobs.Step
	reports []jobs.Report
	told    jobs.Told
	retries int
	before  map[int]jobs.Job // those that have ended
}

// retry makes another job of a step, of which nothing is reported yet.
func (p *play) retry(i int) {
	p.reports[i] = jobs.Report{Turn: p.reports[i].Turn}
	p.retries++
	delete(p.before, i)
}

// ended is a job that runs ending, which may call for its retry.
func (p *play) ended(i int) {
	r := &p.reports[i]
	r.Exit, r.Late = new([]int{0, 0, 0, 1, 2, -1}[p.r.IntN(6)]), p.told.Canceled
	r.Retrying = !p.told.Canceled && !r.Canceled && p.retries < 6 && p.r.IntN(5) == 0
}

// moves are the things that can happen to a job now.
func (p *play) moves(i int, j jobs.Job) []func() {
	r := &p.reports[i]
	var can []func()
	seldom := func(f func()) {
		if p.r.IntN(6) == 0 {
			can = append(can, f)
		}
	}
	switch j.State { //nolint:exhaustive // nothing happens to the others
	case jobs.Scheduled:
		can = append(can, func() { r.Accepted = true })
		seldom(func() { r.Expired = true })
		seldom(func() { r.Canceled = true })
	case jobs.Accepted:
		can = append(can, func() { r.Started, p.told.Started = true, true })
		seldom(func() { r.Canceled = true })
		seldom(func() { p.ended(i) }) // its agent is lost
	case jobs.Running:
		can = append(can, func() { p.ended(i) })
		seldom(func() { r.Canceled = true })
		seldom(func() { r.TimedOut = true })
	case jobs.Canceling, jobs.TimingOut:
		can = append(can, func() { p.ended(i) })
	case jobs.Finished, jobs.Canceled, jobs.TimedOut, jobs.Expired:
		if p.list[i].Kind == steps.KindCommand && !p.told.Canceled && !p.told.Closed && p.retries < 6 {
			seldom(func() { p.retry(i) })
		}
	}
	if j.Unblockable {
		can = append(can, func() { r.Unblocked = true })
	}
	return can
}

// move reports one more thing that can happen now, or says that nothing can.
func (p *play) move(now jobs.Build) bool {
	for i := range p.reports {
		p.reports[i].Turn = now.Jobs[i].Turn
		if p.reports[i].Retrying { // at once
			p.retry(i)
			return true
		}
	}
	var can []func()
	for i, j := range now.Jobs {
		can = append(can, p.moves(i, j)...)
	}
	if len(can) == 0 {
		return false
	}
	if live := now.State != jobs.BuildCanceling && (!now.State.Over() || now.State == jobs.BuildBlocked); live && p.r.IntN(40) == 0 {
		// Somebody cancels it, or it is too old.
		p.told.Closed = now.State == jobs.BuildBlocked && now.BlockedState != "running"
		p.told.Canceled = !p.told.Closed
		return true
	}
	can[p.r.IntN(len(can))]()
	return true
}

// TestAgainstTheModel takes random builds from beginning to end, one report at a time, with
// what somebody and time do to them, and holds each moment against the model.
func TestAgainstTheModel(t *testing.T) { //nolint:gocognit,funlen // each property at each moment
	t.Parallel()
	r, seen, cycles, moments, retries := rng.New(307), map[string]int{}, 0, 0, 0
	for n := range 20_000 {
		m := model{list: randomSteps(r)}
		plan, err := jobs.New(m.list)
		cyclic := false
		for i := range m.list {
			_, ok := m.needsMissing(i, nil)
			cyclic = cyclic || !ok
		}
		if (err != nil) != cyclic {
			t.Fatalf("build %d: %v, and the model's steps wait for each other %t: %+v", n, err, cyclic, m.list)
		}
		if cyclic {
			cycles++
			continue
		}
		p := &play{r: r, list: m.list, reports: make([]jobs.Report, len(m.list))}
		m.reports, m.let = p.reports, make([]bool, len(m.list))
		var history []string
		before := map[int]jobs.Job{}
		p.before = before
		for ; ; moments++ {
			now := plan.Derive(p.reports, p.told)
			m.hopeless = false
			got, want := told(now), m.build(p.told)
			history = append(history, got)
			if got != want {
				t.Fatalf("build %d, %+v:\n%s\n%s\nderived %s\nmodel   %s\nafter\n%s", n, p.told, describe(m.list), describe(m.reports), got, want, strings.Join(history, "\n"))
			}
			stopped := slices.ContainsFunc(p.reports, func(r jobs.Report) bool { return r.Canceled || r.Expired })
			for i, j := range now.Jobs { // "the history of retried jobs is preserved", and of all else
				if was, ended := before[i]; ended && was != j {
					t.Fatalf("build %d: job %d ended as %+v, and is %+v\n%s", n, i, was, j, strings.Join(history, "\n"))
				}
				if delete(before, i); j.State.Ended() {
					before[i] = j
				}
			}
			if p.retries == 0 && !stopped { // then what is reported is all there is to know
				bare := slices.Clone(p.reports)
				for i := range bare {
					bare[i].Turn = false
				}
				if without := told(plan.Derive(bare, p.told)); without != got {
					t.Fatalf("build %d: %s, and with no memory of whose turn has come %s", n, got, without)
				}
			}
			state, _, _ := strings.Cut(got, ":")
			seen[state]++
			for _, j := range now.Jobs {
				seen["job "+string(j.State)]++
			}
			if !p.move(now) {
				if !now.State.Over() {
					t.Fatalf("build %d ends as %s", n, got)
				}
				break
			}
		}
		retries += p.retries
	}
	for _, state := range []string{
		"scheduled", "running", "failing", "blocked(passed)", "blocked(failed)", "blocked(running)", "passed", "failed", "not_run", "canceling", "canceled",
		"job waiting", "job waiting_failed", "job blocked", "job blocked_failed", "job unblocked", "job unblocked_failed", "job broken", "job scheduled",
		"job accepted", "job running", "job finished", "job canceling", "job canceled", "job timing_out", "job timed_out", "job expired",
	} {
		if seen[state] < 100 {
			t.Errorf("%s was met %d times", state, seen[state])
		}
	}
	t.Logf("%d moments, %d retries, %d builds that can't be, %v", moments, retries, cycles, seen)
}

func describe[T any](list []T) string {
	var b strings.Builder
	for i, v := range list {
		fmt.Fprintf(&b, "%d %+v\n", i, v)
	}
	return b.String()
}
