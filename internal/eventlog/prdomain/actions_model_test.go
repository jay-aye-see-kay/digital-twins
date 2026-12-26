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
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	cond  *cond  // its if:
	last  int    // when it ended, among the others
	// outputs is what y is of its outputs, and said whether anybody told.
	output string
	said   bool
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
	jobs  []*modelJob
	stop  string
	ended int
	err   string // a decision that hung on what nobody told
}

// end ends a job, with what y is of its outputs.
func (m *modelRun) end(j *modelJob, end, output string, said bool) {
	m.ended++
	j.phase, j.end, j.told, j.last, j.output, j.said = "completed", end, false, m.ended, output, said
}

func newModelRun(p prdomain.Plan, conds map[string]*cond) *modelRun {
	m := &modelRun{}
	for _, j := range p {
		m.jobs = append(m.jobs, &modelJob{
			key: j.Key, when: string(j.When), cond: conds[j.If], needs: j.Needs, mayFail: j.ContinueOnError, slowFails: j.FailFast != nil && !*j.FailFast,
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
				ends := m.stop == "force" || m.stop == "cancel" && !m.asked(j)
				for _, other := range m.of(j.key) {
					ends = ends || !j.slowFails && other.mine && other.outcome() == "failure"
				}
				if j.told = ends; ends && (j.phase == "queued" || m.stop == "force") {
					m.end(j, "cancelled", "", true)
					changed = true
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
	j.mine = true
	runs := m.asked(j)
	alone := !slices.ContainsFunc(m.jobs, func(o *modelJob) bool { return o != j && o.key == j.key && o.phase != "" })
	switch {
	case runs && m.stop != "force":
		j.phase = "queued"
	case runs || m.stop != "" && m.unasked(j):
		m.end(j, "cancelled", "", true)
		j.whole = alone
	default:
		m.end(j, "skipped", "", true)
		j.whole = alone
	}
	return true
}

func (m *modelRun) state() string {
	some := func(is func(*modelJob) bool) bool {
		return slices.ContainsFunc(m.jobs, func(j *modelJob) bool { return !m.stoodFor(j) && is(j) })
	}
	switch {
	case !some(func(j *modelJob) bool { return j.phase != "completed" }):
	case some(func(j *modelJob) bool { return j.phase == "queued" }):
		return "queued "
	case some(func(j *modelJob) bool { return j.mine && j.phase != "" && j.end != "skipped" }):
		return "in_progress "
	default:
		return "queued "
	}
	for _, end := range []string{"failure", "cancelled", "success"} {
		if m.stop != "" {
			return "completed cancelled"
		}
		if some(func(j *modelJob) bool { return j.outcome() == end }) {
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
			j.phase, j.end, j.whole, j.said = "", "", false, false
		}
	}
	return true
}

// randomPlan is a plan of up to six keys, some of them matrices, in any order.
func randomPlan(r *rng.Source) prdomain.Plan {
	pick := func(from ...string) string { return from[r.IntN(len(from))] }
	size := 1 + r.IntN(6)
	groups, keys := make([]prdomain.Plan, 0, size), make([]string, 0, size)
	for i := range size {
		key, rest := string(rune('a'+i)), ""
		var restSb197 strings.Builder
		for _, need := range keys {
			if r.IntN(3) == 0 {
				restSb197.WriteString(" " + need)
			}
		}
		rest += restSb197.String()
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
	var gotSb230 strings.Builder
	var wantSb230 strings.Builder
	for i, j := range m.jobs {
		if run, ok := s.Jobs[i+1]; ok {
			gotSb230.WriteString(line(i+1, string(run.Status), string(run.Conclusion), !run.Copied, run.Unexpanded))
		}
		if j.phase != "" {
			wantSb230.WriteString(line(i+1, j.phase, j.end, j.mine, j.whole))
		}
	}
	got += gotSb230.String()
	want += wantSb230.String()
	if got != want {
		a.t.Fatalf("%+v\nafter %s\n the domain has %s\nthe model has  %s", s.Plan, strings.Join(did, ", "), got, want)
	}
}

// TestRunsBesideAModel plays random plans, with random reports, cancels and re-runs, beside
// the model above, and compares them after every step. A job of an attempt that is past stays as
// it was, and the saved log loads as it is.
func TestRunsBesideAModel(t *testing.T) {
	t.Parallel()
	seen := map[string]int{}
	for seed := range uint64(800) {
		r := rng.New(seed)
		p := randomPlan(r)
		conds := map[string]*cond{}
		for i := range p {
			switch first := slices.IndexFunc(p, func(j prdomain.PlannedJob) bool { return j.Key == p[i].Key }); {
			case first < i:
				p[i].When, p[i].If = p[first].When, p[first].If
			case r.IntN(2) == 0:
				c := randomCond(r, p[i].Needs, 3)
				if p[i].When, p[i].If = "", c.text; !c.status {
					c = &cond{text: c.text, ask: andAlso((*view).success, c.ask)}
				}
				conds[p[i].If] = c
			}
		}
		a, m := playRun(t, p), newModelRun(p, conds)
		m.settle()
		attempt, did := 1, []string{"requested"}
		past := map[int64]prdomain.CheckRunInfo{}
		a.checkModel(m, attempt, did)
		for range 60 {
			var what string
			if over := strings.HasPrefix(m.state(), "completed"); over && attempt > 5 {
				break
			} else if over {
				if what = a.rerunBeside(m, r, past); !strings.HasPrefix(what, "refused") {
					attempt++
				}
			} else {
				what = a.stepBeside(m, r, p)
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
		if m.err != "" {
			t.Fatalf("%+v\nafter %s\n%s", p, strings.Join(did, ", "), m.err)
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
	for _, kind := range []string{"starts", "success", "failure", "timed_out", "cancelled", "cancel", "force", "wait", "rerun-all", "rerun-failed", "rerun-job", "refused", "untold"} {
		if seen[kind] < 20 {
			t.Errorf("only %d of %q in all the runs: %v", seen[kind], kind, seen)
		}
	}
	if seen["untold-rerun"] < 5 {
		t.Errorf("only %d re-runs were refused for want of a copied job's outputs", seen["untold-rerun"])
	}
}

// stepBeside has something happen to a run that isn't over, in the domain and the model: a
// job starts or ends, the run is cancelled, or five minutes pass. "" is for nothing.
func (a *actionsLog) stepBeside(m *modelRun, r *rng.Source, p prdomain.Plan) string {
	a.t.Helper()
	from := r.IntN(len(p))
	at := func(phase string) int { // some job in the phase, or -1
		for i := range p {
			if k := (from + i) % len(p); m.jobs[k].phase == phase && m.jobs[k].mine {
				return k
			}
		}
		return -1
	}
	queued, running := at("queued"), at("in_progress")
	switch op := r.IntN(20); {
	case op < 9 && running >= 0:
		end := []string{"success", "success", "success", "failure", "failure", "cancelled", "timed_out"}[r.IntN(7)]
		output, said := []string{"", "true", "no"}[r.IntN(3)], r.IntN(3) > 0
		id, _ := a.domain.WorkflowJob("acme/api", a.suite, p[running].Name)
		up := prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: prdomain.CheckConclusion(end)}
		if said {
			up.Outputs = map[string]string{"y": output, "other": "x"}
		}
		before := len(a.Events())
		if _, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: up}); err != nil {
			wantErr(a.t, "a report that says no outputs", err, prdomain.ErrCheckUnmodelled)
			if said || len(a.Events()) != before || !m.readsY(p[running].Key) {
				a.t.Fatalf("%+v\n%+v is refused: %v", p, up, err)
			}
			return "untold"
		}
		m.end(m.jobs[running], end, output, said)
		return p[running].Name + " " + end
	case op < 17 && queued >= 0:
		a.report(p[queued].Name, "in_progress")
		m.jobs[queued].phase = "in_progress"
		return p[queued].Name + " starts"
	case op == 17:
		a.cancel(false)
		if m.stop == "" {
			m.stop = "cancel"
		}
		return "cancel"
	case op == 18 && r.IntN(3) == 0:
		a.cancel(true)
		m.stop = "force"
		return "force"
	case op == 19:
		a.wait(prdomain.CancelTimeout)
		for _, j := range m.jobs {
			if j.told {
				m.end(j, "cancelled", "", true)
			}
		}
		return "wait"
	}
	return ""
}

// rerunBeside runs a finished run again, in the domain and the model, and keeps the jobs it
// had in past.
func (a *actionsLog) rerunBeside(m *modelRun, r *rng.Source, past map[int64]prdomain.CheckRunInfo) string {
	a.t.Helper()
	s := a.domain.CheckSuites("acme/api")[a.suite]
	for _, id := range s.Runs {
		past[id], _ = a.domain.CheckRun("acme/api", id)
	}
	ask := prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: a.suite + 1}
	place := r.IntN(len(m.jobs))
	what, asked := "rerun-all", func(int, *modelJob) bool { return true }
	switch r.IntN(3) {
	case 0:
		what, ask.Failed = "rerun-failed", true
		asked = func(_ int, j *modelJob) bool {
			return slices.Contains([]string{"failure", "timed_out", "cancelled"}, j.end)
		}
	case 1:
		for m.jobs[place].phase == "" {
			place = (place + 1) % len(m.jobs)
		}
		what, ask.Job = "rerun-job", a.jobAt(place+1)
		asked = func(i int, _ *modelJob) bool { return i == place }
	}
	_, err := a.Append(eventlog.Draft{Actor: "alice", Payload: ask})
	if err != nil && strings.Contains(err.Error(), "no report said") {
		if !slices.ContainsFunc(m.jobs, func(j *modelJob) bool { return !j.said && m.readsY(j.key) }) {
			a.t.Fatalf("%s is refused: %v", what, err)
		}
		return "refused untold-rerun"
	}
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
