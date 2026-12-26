package prdomain_test

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
)

// A second model of a workflow run and its attempts, written from docs/actions.md's rules
// and not from actions_plan.go, to play random plans beside the domain. It keeps every
// job's state and asks a job's whole ancestry each time, where the domain works from
// the plan and its jobs at each moment.

type modelJob struct {
	key, when          string
	needs              []string
	mayFail, slowFails bool // continue_on_error, and fail_fast: false

	phase string // "" until it is made, then queued, in_progress or completed
	end   string // its conclusion
	mine  bool   // this attempt made it
	told  bool   // to stop, and running
	whole bool   // stands for its matrix
}

func (j *modelJob) outcome() string {
	switch j.end {
	case "failure", "timed_out":
		if j.mayFail {
			return "success"
		}
		return "failure"
	}
	return j.end
}

type modelRun struct {
	jobs []*modelJob
	stop string
}

func newModelRun(p prdomain.Plan) *modelRun {
	m := &modelRun{}
	for _, j := range p {
		m.jobs = append(m.jobs, &modelJob{
			key: j.Key, when: string(j.When), needs: j.Needs, mayFail: j.ContinueOnError, slowFails: j.FailFast != nil && !*j.FailFast,
		})
	}
	return m
}

// of are the jobs of a key: one alone if it stands for them all.
func (m *modelRun) of(key string) []*modelJob {
	var out []*modelJob
	for _, j := range m.jobs {
		if j.key == key && j.whole {
			return []*modelJob{j}
		}
		if j.key == key {
			out = append(out, j)
		}
	}
	return out
}

// ancestors are the keys a job needs, directly or not.
func (m *modelRun) ancestors(j *modelJob) map[string]bool {
	out := map[string]bool{}
	for _, need := range j.needs {
		out[need] = true
		maps.Copy(out, m.ancestors(m.of(need)[0]))
	}
	return out
}

func (m *modelRun) settle() {
	for changed := true; changed; {
		changed = false
		for _, j := range m.jobs {
			if j.phase == "queued" || j.phase == "in_progress" {
				ends := m.stop == "force" || m.stop == "cancel" && j.when != "always" && j.when != "failure"
				for _, other := range m.of(j.key) {
					ends = ends || !j.slowFails && other.mine && other.outcome() == "failure"
				}
				if j.told = ends; ends && (j.phase == "queued" || m.stop == "force") {
					j.phase, j.end, j.told, changed = "completed", "cancelled", false, true
				}
			}
			if j.phase == "" && !slices.ContainsFunc(m.of(j.key), func(o *modelJob) bool { return o.whole }) && m.make(j) {
				changed = true
			}
		}
	}
}

// make makes a job if what it needs is over.
func (m *modelRun) make(j *modelJob) bool {
	for _, need := range j.needs {
		for _, n := range m.of(need) {
			if n.phase != "completed" {
				return false
			}
		}
	}
	failed, passed := false, true
	for key := range m.ancestors(j) {
		for _, a := range m.of(key) {
			failed = failed || a.outcome() == "failure"
			passed = passed && (a.outcome() == "success" || a.outcome() == "cancelled" && m.stop != "")
		}
	}
	runs := map[string]bool{"": passed, "failure": failed, "always": true, "not_cancelled": true, "never": false}[j.when]
	j.mine = true
	switch {
	case !runs:
		j.phase, j.end, j.whole = "completed", "skipped", true
	case m.stop == "force" || m.stop == "cancel" && j.when != "always" && j.when != "failure":
		j.phase, j.end, j.whole = "completed", "cancelled", true
	default:
		j.phase = "queued"
	}
	return true
}

func (m *modelRun) state() string {
	any := func(is func(*modelJob) bool) bool {
		return slices.ContainsFunc(m.jobs, func(j *modelJob) bool { return !m.stoodFor(j) && is(j) })
	}
	switch {
	case !any(func(j *modelJob) bool { return j.phase != "completed" }):
	case any(func(j *modelJob) bool { return j.phase == "queued" }):
		return "queued "
	case any(func(j *modelJob) bool { return j.mine && j.phase != "" && j.end != "skipped" }):
		return "in_progress "
	default:
		return "queued "
	}
	for _, end := range []string{"failure", "cancelled", "success"} {
		if m.stop != "" {
			return "completed cancelled"
		}
		if any(func(j *modelJob) bool { return j.outcome() == end }) {
			return "completed " + end
		}
	}
	return "completed skipped"
}

// stoodFor says another job stands for this one.
func (m *modelRun) stoodFor(j *modelJob) bool {
	return !j.whole && m.of(j.key)[0].whole
}

// rerun starts another attempt with what asked picks and all that comes after it, and says
// whether there is any.
func (m *modelRun) rerun(asked func(int, *modelJob) bool) bool {
	keys := map[string]bool{} // with a job asked for
	again := make([]bool, len(m.jobs))
	for i, j := range m.jobs {
		if again[i] = asked(i, j) || m.stoodFor(j) && asked(slices.Index(m.jobs, m.of(j.key)[0]), m.of(j.key)[0]); again[i] {
			keys[j.key] = true
		}
	}
	for i, j := range m.jobs {
		for key := range m.ancestors(j) {
			again[i] = again[i] || keys[key]
		}
	}
	if len(keys) == 0 {
		return false
	}
	m.stop = ""
	for i, j := range m.jobs {
		j.mine = false
		if again[i] {
			j.phase, j.end, j.whole = "", "", false
		}
	}
	return true
}

// randomPlan is a plan of up to six keys, some of them matrices, in any order.
func randomPlan(r *rng.Source) prdomain.Plan {
	pick := func(from ...string) string { return from[r.IntN(len(from))] }
	var groups []prdomain.Plan
	var keys []string
	for i := range 1 + r.IntN(6) {
		key, rest := string(rune('a'+i)), ""
		for _, need := range keys {
			if r.IntN(3) == 0 {
				rest += " " + need
			}
		}
		rest += pick("", "", "", " ?always", " ?failure", " ?not_cancelled", " ?never")
		var group prdomain.Plan
		if r.IntN(3) == 0 {
			slow := r.IntN(3) == 0
			for n := range 2 + r.IntN(2) {
				group = append(group, job(fmt.Sprintf("%s/%d:%s%s", key, n, rest, pick("", "", "", " !"))))
				if slow {
					group[n].FailFast = new(false)
				}
			}
		} else {
			group = append(group, job(key+":"+rest+pick("", "", "", "", " !")))
		}
		groups, keys = append(groups, group), append(keys, key)
	}
	r.Shuffle(len(groups), func(i, j int) { groups[i], groups[j] = groups[j], groups[i] })
	return slices.Concat(groups...)
}

// checkModel compares the run as the domain has it with the model.
func (a *actionsLog) checkModel(m *modelRun, attempt int, did []string) {
	a.t.Helper()
	s := a.domain.CheckSuites("acme/api")[a.suite]
	status, conclusion := s.Plan.State(s.Jobs, s.Stop)
	line := func(place int, phase, end string, mine, whole bool) string {
		return fmt.Sprintf(" %d:%s/%s/%t/%t", place, phase, end, mine, whole)
	}
	got, want := fmt.Sprintf("%d %s %s", s.Attempt, status, conclusion), fmt.Sprintf("%d %s", attempt, m.state())
	for i, j := range m.jobs {
		if run, ok := s.Jobs[i+1]; ok {
			got += line(i+1, string(run.Status), string(run.Conclusion), !run.Copied, run.Unexpanded)
		}
		if j.phase != "" {
			want += line(i+1, j.phase, j.end, j.mine, j.whole)
		}
	}
	if got != want {
		a.t.Fatalf("%+v\nafter %s\n the domain has %s\nthe model has  %s", s.Plan, strings.Join(did, ", "), got, want)
	}
}

// TestRunsBesideAModel plays random plans, with random reports, cancels and re-runs, beside
// the model above, and compares them after every step. A job of an attempt that is past stays as
// it was, and the saved log loads as it is.
func TestRunsBesideAModel(t *testing.T) { //nolint:gocognit,cyclop,funlen // one loop over what can happen
	t.Parallel()
	seen := map[string]int{}
	for seed := range uint64(400) {
		r := rng.New(seed)
		p := randomPlan(r)
		a, m := playRun(t, p), newModelRun(p)
		m.settle()
		attempt, did := 1, []string{"requested"}
		past := map[int64]prdomain.CheckRunInfo{}
		a.checkModel(m, attempt, did)
		for range 60 {
			places := r.IntN(len(p))
			at := func(phase string) int { // some job in the phase, or -1
				for i := range p {
					if k := (places + i) % len(p); m.jobs[k].phase == phase && m.jobs[k].mine {
						return k
					}
				}
				return -1
			}
			what := ""
			if strings.HasPrefix(m.state(), "completed") {
				if attempt > 5 {
					break
				}
				what = a.rerunBeside(m, r, places, past)
				if !strings.HasPrefix(what, "refused") {
					attempt++
				}
			} else if op := r.IntN(20); op < 9 && at("in_progress") >= 0 {
				k, end := at("in_progress"), []string{"success", "success", "success", "failure", "failure", "cancelled", "timed_out"}[r.IntN(7)]
				a.report(p[k].Name, end)
				m.jobs[k].phase, m.jobs[k].end, m.jobs[k].told = "completed", end, false
				what = p[k].Name + " " + end
			} else if op < 17 && at("queued") >= 0 {
				k := at("queued")
				a.report(p[k].Name, "in_progress")
				m.jobs[k].phase = "in_progress"
				what = p[k].Name + " starts"
			} else if op == 17 || op == 18 && r.IntN(3) == 0 {
				force := op == 18
				a.cancel(force)
				if what = "cancel"; force {
					what = "force"
				}
				if m.stop != "force" {
					m.stop = what
				}
			} else if op == 19 {
				a.wait(prdomain.CancelTimeout)
				for _, j := range m.jobs {
					if j.told {
						j.phase, j.end, j.told = "completed", "cancelled", false
					}
				}
				what = "wait"
			}
			if what == "" {
				continue
			}
			kind := what
			if word := strings.Fields(what); len(word) == 2 {
				kind = word[1]
			}
			seen[kind]++
			did = append(did, what)
			m.settle()
			a.checkModel(m, attempt, did)
		}
		for id, was := range past {
			if now, _ := a.domain.CheckRun("acme/api", id); now != was {
				t.Fatalf("check run %d of a past attempt was %+v, and is %+v", id, was, now)
			}
		}
		if seed%20 == 0 {
			a.checkReload()
		}
	}
	for _, kind := range []string{"starts", "success", "failure", "timed_out", "cancelled", "cancel", "force", "wait", "rerun-all", "rerun-failed", "rerun-job", "refused"} {
		if seen[kind] < 20 {
			t.Errorf("only %d of %q in all the runs: %v", seen[kind], kind, seen)
		}
	}
}

// rerunBeside runs a finished run again, in the domain and the model, and keeps the jobs it
// had in past.
func (a *actionsLog) rerunBeside(m *modelRun, r *rng.Source, place int, past map[int64]prdomain.CheckRunInfo) string {
	a.t.Helper()
	s := a.domain.CheckSuites("acme/api")[a.suite]
	for _, id := range s.Runs {
		past[id], _ = a.domain.CheckRun("acme/api", id)
	}
	ask := prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: a.suite + 1}
	what, asked := "rerun-all", func(int, *modelJob) bool { return true }
	switch r.IntN(3) {
	case 0:
		what, ask.Failed = "rerun-failed", true
		asked = func(_ int, j *modelJob) bool { return slices.Contains([]string{"failure", "timed_out", "cancelled"}, j.end) }
	case 1:
		for m.jobs[place].phase == "" {
			place = (place + 1) % len(m.jobs)
		}
		what, ask.Job = "rerun-job", a.jobAt(place+1)
		asked = func(i int, _ *modelJob) bool { return i == place }
	}
	_, err := a.Append(eventlog.Draft{Actor: "alice", Payload: ask})
	if !m.rerun(asked) {
		wantErr(a.t, "a run whose jobs all passed", err, prdomain.ErrWorkflowRunPassed)
		return "refused"
	}
	if err != nil {
		a.t.Fatalf("%s: %v", what, err)
	}
	return what
}

// jobAt is the check run of the latest attempt's job at a place: the last made there.
func (a *actionsLog) jobAt(place int) int64 {
	a.t.Helper()
	for _, ev := range slices.Backward(a.Events()) {
		if p, ok := ev.Payload.(prdomain.CheckRunCreated); ok && p.CheckSuite == a.suite && p.Job == place {
			return ev.Seq
		}
	}
	a.t.Fatalf("no job at %d", place)
	return 0
}

// checkReload saves the log and loads it, to the same bytes.
func (a *actionsLog) checkReload() {
	a.t.Helper()
	var saved, again bytes.Buffer
	if err := a.Save(&saved); err != nil {
		a.t.Fatal(err)
	}
	log, err := eventlog.Load(bytes.NewReader(saved.Bytes()), a.clock, domains.All)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := log.Save(&again); err != nil || !bytes.Equal(again.Bytes(), saved.Bytes()) {
		a.t.Errorf("the saved log loads as another (%v)", err)
	}
}
