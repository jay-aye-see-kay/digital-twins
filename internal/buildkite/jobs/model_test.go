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
// has anything to add. It is slow, and shares nothing but the types.
type model struct {
	list     []jobs.Step
	reports  []jobs.Report
	hopeless bool // of the steps that aren't there
	// fate is what has been settled of a step: ran, broke, never, open, skipped.
	fate []string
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

// says is what one step says to another that waits for it: go, stop, or nothing yet.
func (m model) says(j, i int) string {
	s, fate := m.list[i], m.fate[j]
	if fate == "" {
		return ""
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

func (m model) settle(i int) string {
	s, r := m.list[i], m.reports[i]
	switch {
	case s.Skip:
		return "skipped"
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
	if lacks && m.hopeless {
		return "never"
	}
	all := !lacks
	for _, j := range on {
		switch m.says(j, i) {
		case "stop":
			return "never"
		case "":
			all = false
		}
	}
	if all && s.Kind == steps.KindWait {
		return "ran"
	}
	if all {
		return "ready"
	}
	return ""
}

func (m model) run() []string {
	m.fate = make([]string, len(m.list))
	ready := make([]bool, len(m.list))
	for changed := true; changed; {
		changed = false
		for i := range m.list {
			if m.fate[i] != "" || ready[i] {
				continue
			}
			switch fate := m.settle(i); fate {
			case "":
			case "ready":
				ready[i], changed = true, true
			default:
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
func (m model) build(canceled bool) string {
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
	agents, started, broke, gate := false, false, m.hopeless, -1
	for i, s := range m.list {
		r := m.reports[i]
		started = started || r.Started
		broke = broke || fates[i] == "broke"
		atWork := (r.Accepted || r.Started) && (r.Exit == nil || r.Late)
		agents = agents || atWork || s.Kind == steps.KindCommand && fates[i] == "ready"
		if s.Kind != steps.KindCommand && fates[i] == "ready" && gate < 0 {
			gate = i
		}
	}
	over := broke && !agents && !canceled // "when the build failed"
	words := make([]string, len(m.list))
	stopping := false
	for i := range m.list {
		words[i] = m.job(i, fates[i], over, canceled)
		stopping = stopping || words[i] == "canceling"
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

func (m model) job(i int, fate string, over, canceled bool) string {
	s, r := m.list[i], m.reports[i]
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
		return "blocked?"
	case fate == "ready":
		word = "blocked"
	}
	if over || fate == "never" {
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

// move reports one more thing that can happen now, or says that nothing can.
func move(r *rng.Source, now jobs.Build, reports []jobs.Report, canceled *bool) bool {
	var can []func()
	for i, j := range now.Jobs {
		report := &reports[i]
		switch {
		case j.State == jobs.Scheduled:
			can = append(can, func() { report.Accepted = true })
		case j.State == jobs.Accepted:
			can = append(can, func() { report.Started = true })
		case j.State == jobs.Running, j.State == jobs.Canceling:
			can = append(can, func() { report.Exit, report.Late = new([]int{0, 0, 0, 1, 2, -1}[r.IntN(6)]), *canceled })
		case j.Unblockable:
			can = append(can, func() { report.Unblocked = true })
		}
	}
	if len(can) == 0 {
		return false
	}
	if !*canceled && r.IntN(40) == 0 {
		*canceled = true
		return true
	}
	can[r.IntN(len(can))]()
	return true
}

// TestAgainstTheModel takes random builds from beginning to end, one report at a time,
// and holds each moment against the model.
func TestAgainstTheModel(t *testing.T) {
	t.Parallel()
	r, seen, cycles, moments := rng.New(307), map[string]int{}, 0, 0
	for n := range 20_000 {
		m := model{list: randomSteps(r)}
		p, err := jobs.New(m.list)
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
		m.reports = make([]jobs.Report, len(m.list))
		for canceled := false; ; moments++ {
			now := p.Derive(m.reports, canceled)
			m.hopeless = false
			got, want := told(now), m.build(canceled)
			if got != want {
				t.Fatalf("build %d, cancelled %t:\n%s\n%s\nderived %s\nmodel   %s", n, canceled, describe(m.list), describe(m.reports), got, want)
			}
			state, _, _ := strings.Cut(got, ":")
			seen[state]++
			for _, j := range now.Jobs {
				seen["job "+string(j.State)]++
			}
			if !move(r, now, m.reports, &canceled) {
				if !now.State.Over() {
					t.Fatalf("build %d ends as %s", n, got)
				}
				break
			}
		}
	}
	for _, state := range []string{
		"scheduled", "running", "failing", "blocked(passed)", "blocked(failed)", "blocked(running)", "passed", "failed", "not_run", "canceling", "canceled",
		"job waiting", "job waiting_failed", "job blocked", "job blocked_failed", "job unblocked", "job unblocked_failed", "job broken", "job scheduled",
		"job accepted", "job running", "job finished", "job canceling", "job canceled",
	} {
		if seen[state] < 100 {
			t.Errorf("%s was met %d times", state, seen[state])
		}
	}
	t.Logf("%d moments, %d builds that can't be, %v", moments, cycles, seen)
}

func describe[T any](list []T) string {
	var b strings.Builder
	for i, v := range list {
		fmt.Fprintf(&b, "%d %+v\n", i, v)
	}
	return b.String()
}
