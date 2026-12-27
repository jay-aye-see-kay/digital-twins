package prdomain_test

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// A second telling of concurrency (docs/actions.md#concurrency), written from the doc and not
// from actions_concurrency.go, to play random schedules of several runs beside the domain. A
// group is a line of people at a counter: who is first is served. What an if: and a plan come
// to is the other model's (actions_model_test.go): here a job runs if what it needs passed, or
// always.

type gJob struct {
	run    *gRun
	name   string
	key    string
	needs  []string
	always bool
	slow   bool // fail_fast: false
	atOnce int
	group  *prdomain.Concurrency

	phase            string // "" until it is made
	end              string
	inLine, sentAway bool
	told, mine       bool
	stood            bool // another stands for it, as their matrix was over before it was expanded
}

type gRun struct {
	name  string
	group *prdomain.Concurrency
	jobs  []*gJob

	stop            string
	waits, sentAway bool
}

type groupsModel struct {
	order []*gRun // that go on, as they were requested
	all   map[string]*gRun
	lines map[string][]any // *gRun and *gJob
}

func newGRun(name string, p runPlan) *gRun {
	r := &gRun{name: name, group: p.group}
	for _, j := range p.jobs {
		r.jobs = append(r.jobs, &gJob{run: r, name: j.Name, key: j.Key, needs: j.Needs, always: j.When == prdomain.WhenAlways, slow: j.FailFast != nil && !*j.FailFast, atOnce: j.MaxParallel, group: j.Concurrency})
	}
	return r
}

func (r *gRun) over() bool {
	return !slices.ContainsFunc(r.jobs, func(j *gJob) bool { return j.phase != "completed" })
}

func (r *gRun) of(key string) (out []*gJob) {
	for _, j := range r.jobs {
		if j.key == key {
			out = append(out, j)
		}
	}
	return out
}

// join puts somebody in a group's line.
func (m *groupsModel) join(who any, c *prdomain.Concurrency) {
	away := func(x any) {
		if r, ok := x.(*gRun); ok {
			r.sentAway = true
		} else if j, ok := x.(*gJob); ok {
			j.sentAway = true
		}
	}
	name := strings.ToLower(c.Group)
	line := m.lines[name]
	run, isRun := who.(*gRun)
	job, isJob := who.(*gJob)
	switch {
	case len(line) == 0:
		m.lines[name] = []any{who}
		return
	case isJob && line[0] == any(job.run):
		away(who)
		if c.CancelInProgress {
			away(job.run)
		}
		return
	case c.Queue == "max":
		m.lines[name] = append(line, who)
	default:
		for _, x := range line[1:] {
			away(x)
		}
		if c.CancelInProgress {
			away(line[0])
		}
		m.lines[name] = []any{line[0], who}
	}
	if isRun {
		run.waits = true
	}
}

func (m *groupsModel) leave(who any, c *prdomain.Concurrency) {
	if c == nil {
		return
	}
	name := strings.ToLower(c.Group)
	m.lines[name] = slices.DeleteFunc(slices.Clone(m.lines[name]), func(x any) bool { return x == who })
	if len(m.lines[name]) > 0 {
		if r, ok := m.lines[name][0].(*gRun); ok {
			r.waits = false
		}
	}
}

func (m *groupsModel) finish(j *gJob, end string) {
	j.phase, j.end, j.told = "completed", end, false
	m.leave(j, j.group)
	if j.run.over() {
		m.order = slices.DeleteFunc(m.order, func(r *gRun) bool { return r == j.run })
		m.leave(j.run, j.run.group)
	}
}

func (m *groupsModel) request(r *gRun) {
	m.order = append(m.order, r)
	if r.group != nil {
		m.join(r, r.group)
	}
}

func (m *groupsModel) cancel(r *gRun, how string) {
	if r.stop != "force" {
		r.stop = how
	}
	if r.waits { // it never had its turn, and won't
		m.leave(r, r.group)
	}
}

func (m *groupsModel) settle() {
	for slices.ContainsFunc(slices.Clone(m.order), m.move) { //nolint:revive // each does one thing, and it begins with the first again
	}
}

// move does the next thing there is to do of a run.
func (m *groupsModel) move(r *gRun) bool {
	if r.sentAway && r.stop == "" {
		m.cancel(r, "cancel")
		return true
	}
	stopped := r.stop == "force" || r.stop != "" && r.waits
	for _, j := range r.jobs {
		if j.phase == "" || j.phase == "completed" {
			continue
		}
		broke := slices.ContainsFunc(r.of(j.key), func(o *gJob) bool { return !j.slow && o != j && o.mine && o.end == "failure" })
		if stopped || r.stop != "" && !j.always || j.sentAway || broke {
			if j.phase != "in_progress" || stopped {
				m.finish(j, "cancelled")
				return true
			}
			j.told = true
		}
	}
	for _, j := range r.jobs {
		if j.phase == "pending" && !j.sentAway && m.let(j) {
			return true
		}
	}
	for _, j := range r.jobs {
		if j.phase == "" && m.make(j, stopped) {
			return true
		}
	}
	return false
}

// let has a pending job go on, if it can.
func (m *groupsModel) let(j *gJob) bool {
	if j.inLine {
		if m.lines[strings.ToLower(j.group.Group)][0] == any(j) {
			j.phase = "queued"
			return true
		}
		return false
	}
	busy := 0
	for _, o := range j.run.of(j.key) {
		if o.mine && (o.phase == "queued" || o.phase == "in_progress" || o.phase == "pending" && o.inLine) {
			busy++
		}
	}
	switch {
	case j.run.waits || j.atOnce > 0 && busy >= j.atOnce:
		return false
	case j.group == nil:
		j.phase = "queued"
		return true
	}
	j.inLine = true
	if m.join(j, j.group); len(m.lines[strings.ToLower(j.group.Group)]) == 1 && !j.sentAway {
		j.phase = "queued"
	}
	return true
}

func (m *groupsModel) make(j *gJob, stopped bool) bool {
	passed := true
	for _, need := range j.needs {
		for _, n := range j.run.of(need) {
			if n.phase != "completed" {
				return false
			}
			passed = passed && (n.end == "success" || n.end == "cancelled" && j.run.stop != "")
		}
	}
	runs := j.always || passed && j.run.stop == ""
	switch {
	case runs && !stopped:
		j.mine, j.phase = true, "pending"
		m.let(j)
	case j.run.waits && j.run.stop == "":
		return false
	case j.run.stop != "" && (passed || j.always):
		others := j.run.of(j.key)
		whole := !slices.ContainsFunc(others, func(o *gJob) bool { return o.phase != "" })
		for _, o := range others {
			if whole && o != j {
				o.phase, o.end, o.stood = "completed", "cancelled", true
			}
		}
		j.mine = true
		m.finish(j, "cancelled")
	default:
		j.mine = true
		m.finish(j, "skipped")
	}
	return true
}

func (m *groupsModel) states(names []string) string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		r := m.all[name]
		some := func(is func(*gJob) bool) bool { return slices.ContainsFunc(r.jobs, is) }
		in := func(phase string) bool { return some(func(j *gJob) bool { return j.phase == phase }) }
		ended := func(end string) bool { return some(func(j *gJob) bool { return j.end == end }) }
		state := "queued"
		switch {
		case r.over() && (r.stop != "" || ended("cancelled") && !ended("failure")):
			state = "cancelled"
		case r.over():
			state = "success"
			if ended("failure") {
				state = "failure"
			}
		case in("queued"):
		case in("in_progress"):
			state = "in_progress"
		case in("pending") || r.waits:
			state = "pending"
		case some(func(j *gJob) bool { return j.mine && j.end != "" && j.end != "skipped" }):
			state = "in_progress"
		}
		var jobs []string
		for _, j := range r.jobs {
			if j.phase != "" && !j.stood {
				jobs = append(jobs, j.name+" "+cmp.Or(j.end, j.phase))
			}
		}
		out = append(out, name+" "+state+": "+strings.Join(jobs, ", "))
	}
	return strings.ReplaceAll(strings.Join(out, "\n")+"\n", ": \n", "\n")
}

// randomGroup is one of a few groups, spelled either way.
func randomGroup(r *rng.Source) *prdomain.Concurrency {
	return group([]string{"g", "G", "h", "H", "i"}[r.IntN(5)] + []string{"", " cancel", " max"}[r.IntN(3)])
}

func randomRuns(r *rng.Source) map[string]runPlan {
	out := map[string]runPlan{}
	for i := range 3 + r.IntN(7) {
		var p prdomain.Plan
		first := "a"
		if r.IntN(3) == 0 {
			first = "m"
			slow := r.IntN(2) == 0
			atOnce := r.IntN(3)
			for n := range 2 + r.IntN(3) {
				j := job(fmt.Sprintf("m/%d", n))
				j.MaxParallel = atOnce
				if slow {
					j.FailFast = new(false)
				}
				p = append(p, j)
			}
		} else {
			p = append(p, job("a:"))
		}
		p = append(p, job("b: "+first+[]string{"", " ?always"}[r.IntN(2)]))
		if r.IntN(2) == 0 {
			p = append(p, job("z:"+[]string{"", " ?always"}[r.IntN(2)]))
		}
		for k := range p {
			if r.IntN(3) == 0 {
				p[k].Concurrency = randomGroup(r)
			}
		}
		run := runPlan{jobs: p}
		if r.IntN(3) > 0 {
			run.group = randomGroup(r)
		}
		out[string(rune('A'+i))] = run
	}
	return out
}

func plansText(plans map[string]runPlan) string {
	var out strings.Builder
	for _, name := range slices.Sorted(maps.Keys(plans)) {
		fmt.Fprintf(&out, "\n%s in %+v:", name, plans[name].group)
		for _, j := range plans[name].jobs {
			fmt.Fprintf(&out, " %s(%s %s, slow %t, %d at once, in %+v)", j.Name, j.Needs, j.When, j.FailFast != nil, j.MaxParallel, j.Concurrency)
		}
	}
	return out.String()
}

// TestGroupsBesideAModel plays random schedules of runs whose groups meet, at either level,
// with reports, cancels, re-runs and time, beside the model above. The runs' and their jobs'
// states are the same after every step, what is so of any group holds, and the saved log
// loads as it is.
func TestGroupsBesideAModel(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	for seed := range uint64(400) {
		r := rng.New(seed)
		plans := randomRuns(r)
		l, m := playRuns(t, plans), &groupsModel{all: map[string]*gRun{}, lines: map[string][]any{}}
		var names, did []string
		for range 70 {
			step := m.randomStep(r, plans, names)
			if step == "" {
				continue
			}
			what, of, _ := strings.Cut(step, " ")
			if what == "request" {
				names = append(names, of)
			}
			seen[what]++
			did = append(did, step)
			l.step(step)
			m.do(what, of, plans)
			if got, want := l.states()+"\n", m.states(names); got != want {
				t.Fatalf("seed %d: %s\nafter %s\nthe domain has\n%s\nand the model\n%s", seed, plansText(plans), strings.Join(did, "; "), got, want)
			}
			l.checkGroups(step)
			for _, state := range []string{"pending: ", "a pending", "m/2 pending"} {
				if strings.Contains(l.states(), state) {
					seen[state]++
				}
			}
		}
		if seed%20 == 0 {
			l.checkReload()
		}
	}
	for _, what := range []string{"request", "start", "success", "failure", "cancel", "force", "rerun", "failed", "wait", "pending: ", "a pending", "m/2 pending"} {
		if seen[what] < 50 {
			t.Errorf("only %d of %q: %v", seen[what], what, seen)
		}
	}
}

// randomStep is something that can happen now, "" for nothing.
func (m *groupsModel) randomStep(r *rng.Source, plans map[string]runPlan, names []string) string {
	op := r.IntN(20)
	if len(names) < len(plans) && op < 5 {
		return "request " + fmt.Sprintf("%c", 'A'+len(names))
	}
	if len(names) == 0 {
		return ""
	}
	name := names[r.IntN(len(names))]
	run := m.all[name]
	j := run.jobs[r.IntN(len(run.jobs))]
	switch {
	case op == 19:
		return "wait 5m"
	case op == 18 && !run.over():
		return []string{"cancel ", "cancel ", "force "}[r.IntN(3)] + name
	case op >= 16 && run.over():
		if slices.ContainsFunc(run.jobs, func(j *gJob) bool { return j.end == "failure" || j.end == "cancelled" }) && op == 17 {
			return "failed " + name
		}
		return "rerun " + name
	case j.phase == "queued":
		return "start " + name + "." + j.name
	case j.phase == "in_progress":
		return []string{"success ", "success ", "failure ", "cancelled "}[r.IntN(4)] + name + "." + j.name
	}
	return ""
}

func (m *groupsModel) do(what, of string, plans map[string]runPlan) {
	name, jobName, _ := strings.Cut(of, ".")
	run := m.all[name]
	switch what {
	case "request":
		m.all[name] = newGRun(name, plans[name])
		m.request(m.all[name])
	case "cancel", "force":
		m.cancel(run, what)
	case "rerun", "failed":
		again := map[string]bool{}
		for _, j := range run.jobs {
			one := what == "rerun" || j.end == "failure" || j.end == "cancelled"
			for _, need := range j.needs { // which come before it
				one = one || again[need]
			}
			if again[j.key] = again[j.key] || one; one {
				*j = gJob{run: run, name: j.name, key: j.key, needs: j.needs, always: j.always, slow: j.slow, atOnce: j.atOnce, group: j.group}
			}
			j.mine = false
		}
		run.stop, run.waits, run.sentAway = "", false, false
		m.request(run)
	case "wait":
		m.settle()
		var told []*gJob
		for _, r := range m.order {
			for _, j := range r.jobs {
				if j.told {
					told = append(told, j)
				}
			}
		}
		for _, j := range told {
			if j.phase == "in_progress" {
				m.finish(j, "cancelled")
				m.settle()
			}
		}
	default:
		j := run.jobs[slices.IndexFunc(run.jobs, func(j *gJob) bool { return j.name == jobName })]
		if j.phase = "in_progress"; what != "start" {
			m.finish(j, what)
		}
	}
	m.settle()
}
