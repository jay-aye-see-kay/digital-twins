package prdomain_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/domains/domainstest"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/faults"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// A runner played by hand, which knows docs/runners.md and docs/actions.md#rules-that-run-jobs
// and not the code: it reads what was written as a runner's harness would, keeps who has which job,
// and reports. Beside it the rules run the same jobs in another twin, and the writes of the two
// have to be the same, one for one.

const modelWorkflow = `name: CI
on: {push: {branches: [main, dev]}, workflow_dispatch: }
concurrency: {group: "${{ github.ref }}", cancel-in-progress: "${{ github.ref == 'refs/heads/dev' }}"}
jobs:
  build: {runs-on: ubuntu-latest, timeout-minutes: 2, steps: [{run: make}]}
  test:
    needs: build
    runs-on: "${{ matrix.os }}"
    strategy: {max-parallel: 2, matrix: {os: [ubuntu-latest, arm, macos-latest]}}
    steps: [{run: make}]
  slow:
    runs-on: big
    strategy: {fail-fast: false, matrix: {n: [1, 2]}}
    steps: [{run: make}]
  tidy: {needs: [test, slow], if: always(), runs-on: ubuntu-latest, steps: [{run: make}]}
`

// handJob is a job as the runner by hand knows it.
type handJob struct {
	id      int64
	run     *handRun
	plan    prdomain.PlannedJob
	attempt int
	told    int // the place in which it was heard of

	rule    *handRule
	due     time.Time
	started time.Time // zero until it runs
	stop    time.Time // zero until it is told to
}

type handRun struct {
	request prdomain.WorkflowRunRequested
	attempt int
}

type handRule struct {
	runners.Rule[prdomain.JobOutcome]
	seen int
}

type hand struct {
	state *domainstest.State
	read  int64
	runs  map[int64]*handRun // by suite
	jobs  map[int64]*handJob // that aren't over
	rules []*handRule
	heard int
}

func (h *hand) matches(r *handRule, j *handJob) bool {
	names := map[string]bool{"": true, "*": true, j.plan.Name: true, j.plan.Key: true}
	has := append(slices.Clone(j.plan.Labels), "event="+j.run.request.Event, "branch="+j.run.request.Branch, "attempt="+strconv.Itoa(j.attempt), "workflow=ci", "repo=acme/api")
	for k, v := range j.plan.Matrix {
		has = append(has, "matrix."+k+"="+v)
	}
	return names[r.Name] && !slices.ContainsFunc(r.Labels, func(want string) bool {
		return !slices.ContainsFunc(has, func(l string) bool { return strings.EqualFold(l, want) })
	})
}

// meets has a waiting job and a rule see each other.
func (h *hand) meets(r *handRule, j *handJob, at time.Time) {
	if !h.matches(r, j) {
		return
	}
	r.seen++
	if j.rule == nil && r.seen > r.After && (r.Times == nil || r.seen <= r.After+*r.Times) {
		j.rule, j.due = r, at.Add(time.Duration(r.StartAfter)*time.Second)
	}
}

// reads hears of what was recorded since it last did.
func (h *hand) reads() {
	for _, w := range h.state.Writes()[h.read:] {
		h.read = w.Seq
		switch p := w.Payload.(type) {
		case prdomain.WorkflowRunRequested:
			h.runs[ids.Child(w.Seq, 1)] = &handRun{p, 1}
		case prdomain.WorkflowRunRerequested:
			h.runs[p.Run-1].attempt++
		case prdomain.WorkflowRunCancelRequested:
			for _, j := range h.jobs {
				if j.run == h.runs[p.Run-1] && !j.started.IsZero() && j.plan.When != prdomain.WhenAlways {
					j.told2stop(w.At)
				}
			}
		case prdomain.CheckRunCreated:
			if run := h.runs[p.CheckSuite]; p.Status != prdomain.CheckCompleted {
				j := &handJob{id: w.Seq, run: run, plan: run.request.Jobs[p.Job-1], attempt: run.attempt, told: -1}
				h.jobs[w.Seq] = j
				if p.Status == prdomain.CheckQueued {
					h.waits(j, w.At)
				}
			}
		case prdomain.CheckRunUpdated:
			switch j := h.jobs[p.Run]; {
			case p.Status == prdomain.CheckQueued:
				h.waits(j, w.At)
			case p.Conclusion != "":
				h.over(j, p.Conclusion, w.At)
			}
		}
	}
}

func (j *handJob) told2stop(at time.Time) {
	if j.stop.IsZero() {
		j.stop = at
	}
}

func (h *hand) waits(j *handJob, at time.Time) {
	j.told, h.heard = h.heard, h.heard+1
	for _, r := range h.rules {
		h.meets(r, j, at)
	}
}

func (h *hand) over(j *handJob, end prdomain.CheckConclusion, at time.Time) {
	delete(h.jobs, j.id)
	if end != prdomain.ConclusionFailure && end != prdomain.ConclusionTimedOut || j.plan.FailFast != nil {
		return
	}
	for _, other := range h.jobs { // "fail-fast"
		if other.run == j.run && other.plan.Key == j.plan.Key && !other.started.IsZero() {
			other.told2stop(at)
		}
	}
}

// ends is when the job's runner is done with it, and its steps then, second by second.
func (j *handJob) ends() (at time.Time, stopped bool, steps []prdomain.CheckStep) { //nolint:gocognit,funlen // told as it goes, second by second
	o, limit := j.rule.Outcome, 360
	if j.plan.TimeoutMinutes > 0 {
		limit = j.plan.TimeoutMinutes
	}
	runs, lasts := int(*j.rule.RunFor), limit*60
	stop, last := lasts, lasts
	if !j.stop.IsZero() {
		if told := int(j.stop.Sub(j.started).Seconds()); told < stop {
			stop, last = told, min(told+300, lasts)
		}
	}
	rest, failed := runs, false
	for _, s := range o.Steps {
		if s.RunFor != nil && (!failed || s.Always) {
			rest -= int(*s.RunFor)
		}
		failed = failed || s.Conclusion == "failure"
	}
	second := 0
	failed = false
	for i, s := range o.Steps {
		left := rest
		if s.RunFor != nil {
			left = int(*s.RunFor)
		}
		begins := j.started.Add(time.Duration(second) * time.Second)
		step := prdomain.CheckStep{Name: s.Name, Number: i + 1, Status: "completed", Conclusion: "success", Log: s.Log, StartedAt: &begins}
		if s.Conclusion != "" {
			step.Conclusion = s.Conclusion
		}
		skips := failed && !s.Always
		if !skips && stopped {
			skips = !s.Always || second >= last
		}
		if skips {
			step.Conclusion, step.Log, left = "skipped", nil, 0
		}
		for left > 0 {
			if second == stop && stop < runs {
				stopped = true
			}
			if stopped && (!s.Always || second >= last) {
				step.Conclusion = "cancelled"
				if step.Log != nil {
					step.Log = new(blob.Text("##[error]The operation was canceled.\n"))
				}
				break
			}
			second++
			left--
		}
		ended := j.started.Add(time.Duration(second) * time.Second)
		step.CompletedAt = &ended
		steps = append(steps, step)
		failed = failed || s.Conclusion == "failure"
	}
	switch {
	case stop >= runs:
		second = runs
	case !stopped:
		stopped, second = true, stop
	}
	return j.started.Add(time.Duration(second) * time.Second), stopped, steps
}

// next is the job somebody is to say something of first, and when.
func (h *hand) next() (*handJob, time.Time) {
	var (
		first *handJob
		when  time.Time
	)
	for _, j := range h.jobs {
		if j.rule == nil || !j.started.IsZero() && j.rule.Outcome == nil {
			continue
		}
		at := j.due
		if !j.started.IsZero() {
			at, _, _ = j.ends()
		}
		if first == nil || at.Before(when) || at.Equal(when) && j.told < first.told {
			first, when = j, at
		}
	}
	return first, when
}

func (j *handJob) says(at time.Time) prdomain.CheckRunUpdated {
	p := prdomain.CheckRunUpdated{Repo: "acme/api", Run: j.id}
	o := j.rule.Outcome
	if j.started.IsZero() {
		j.started = at
		p.Status = "in_progress"
		p.Runner = &prdomain.JobRunner{ID: j.id, Name: fmt.Sprintf("GitHub Actions %d", j.id), GroupName: "GitHub Actions"}
		if j.plan.Labels[0] == "arm" || j.plan.Labels[0] == "big" {
			p.Runner = &prdomain.JobRunner{ID: j.id, Name: fmt.Sprintf("runner-%d", j.id), GroupID: 1, GroupName: "Default"}
		}
		if o != nil {
			for i, s := range o.Steps {
				p.Steps = append(p.Steps, prdomain.CheckStep{Name: s.Name, Number: i + 1, Status: "queued"})
			}
			if len(p.Steps) > 0 {
				p.Steps[0].Status, p.Steps[0].StartedAt = "in_progress", &at
			}
		}
		return p
	}
	_, stopped, steps := j.ends()
	p.Steps, p.Outputs = steps, map[string]string{}
	if stopped {
		p.Conclusion = "cancelled"
		if o.Log != nil {
			p.Log = new(blob.Text("##[error]The operation was canceled.\n"))
		}
		return p
	}
	p.Conclusion, p.Log = o.Conclusion, o.Log
	maps.Copy(p.Outputs, o.Outputs)
	return p
}

// plays has everything happen that is to before a time.
func (h *hand) plays(t *testing.T, before time.Time) {
	t.Helper()
	for {
		h.reads()
		j, at := h.next()
		var own *time.Time // what the twin does by itself next, which a Status would have it do
		for _, due := range h.state.Strings(`SELECT due FROM running WHERE due IS NOT NULL ORDER BY due LIMIT 1`) {
			is, err := statedb.ParseTime(due)
			if err != nil {
				t.Fatal(err)
			}
			own = &is
		}
		switch {
		case own != nil && own.Before(before) && (j == nil || own.Before(at)):
			if _, err := h.state.SetClock(*own); err != nil {
				t.Fatal(err)
			}
		case j == nil || !at.Before(before):
			return
		default:
			if _, err := h.state.Tell(write.Draft{Actor: orgdomain.ActionsBot, At: at, Payload: j.says(at)}); err != nil {
				t.Fatalf("by hand: %v", err)
			}
		}
	}
}

// someModelRule is one of a harness's, of few words.
func someModelRule(r *rng.Source) string {
	pick := func(of ...string) string { return of[r.IntN(len(of))] }
	labels := pick(``, ``, `"labels":["attempt=1"],`, `"labels":["branch=dev"],`, `"labels":["matrix.os=ARM"],`, `"labels":["ubuntu-latest","event=push"],`)
	window := pick(``, ``, ``, `"times":2,`, `"after":1,"times":1,`)
	seconds := []int{0, 30, 90, 200, 400}[r.IntN(5)]
	steps := fmt.Sprintf(`"steps":[{"name":"Set up","run_for":%d,"log":"a"},{"name":"Test"%%s,"log":"b"},{"name":"Clean up","always":true,"run_for":%d,"log":"c"}]`, seconds/10, seconds/9)
	outcome := pick(
		`"conclusion":"success"`, `"conclusion":"success","log":"fine\n"`, `"conclusion":"failure","log":"bad\n"`, `"conclusion":"timed_out","outputs":{"a":"b"}`,
		`"conclusion":"success",`+fmt.Sprintf(steps, ""), `"conclusion":"failure",`+fmt.Sprintf(steps, `,"conclusion":"failure"`),
	)
	ends := fmt.Sprintf(`"run_for":%d,"outcome":{%s},`, seconds, outcome)
	if r.IntN(12) == 0 {
		ends = "" // it is lost
	}
	return fmt.Sprintf(`{"name":%q,%s%s%s"start_after":%d}`, pick("", "", "test", "slow", "build", "slow (1)", "tidy"), labels, window, ends, r.IntN(4)*20)
}

// TestRulesBesideAHand plays random schedules of pushes, dispatches, rules, cancels and re-runs twice: with
// rules, and with a runner by hand where each rule's event is another of the harness's.
func TestRulesBesideAHand(t *testing.T) { //nolint:gocognit,funlen // one schedule, step by step
	t.Parallel()
	w := story.New(t0())
	w.User("alice")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.Wait(orgdomain.SetupTime)
	w.Repo("acme/api").By("alice").Branch("main").Push(story.Commit("CI").File(".github/workflows/ci.yml", modelWorkflow))
	img := imageOf(t, w).Reusing()
	before := writesOf(t, w)
	reports, stopped := 0, 0
	for n := range 150 {
		r := rng.New(uint64(n))
		now := w.Now()
		ruled, byHand := domainstest.From(t, img, before...), domainstest.From(t, img, before...)
		h := &hand{state: byHand, runs: map[int64]*handRun{}, jobs: map[int64]*handJob{}}
		const steps = 14
		said := make([]string, 0, steps)
		for step := range steps {
			now = now.Add(time.Duration([]int{0, 7, 45, 60, 300, 3600, 90000}[r.IntN(7)]) * time.Second)
			h.plays(t, now)
			var actor string
			var p, instead write.Payload
			runID := func() int64 {
				all := slices.Sorted(maps.Keys(h.runs))
				if len(all) == 0 {
					t.Fatal("no push started a run")
				}
				return all[r.IntN(len(all))] + 1
			}
			switch k := r.IntN(14); {
			case step == 0 || k < 4:
				actor, p, instead = write.HarnessActor, ruleOf(t, someModelRule(r)), faults.FaultsCleared{}
			case k == 4:
				actor, p, instead = write.HarnessActor, runners.Cleared{}, faults.FaultsCleared{}
			case k < 7:
				actor, p = "alice", prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: runID(), Force: r.IntN(4) == 0}
			case k == 7:
				actor, p = "alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: runID(), Failed: r.IntN(2) == 0}
			case k < 10:
				actor, p = "alice", prdomain.WorkflowDispatched{Repo: "acme/api", Path: ".github/workflows/ci.yml", Ref: "refs/heads/main"}
			default:
				actor, p = "alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: []string{"main", "dev"}[r.IntN(2)], Commits: []prdomain.PushedCommit{story.Commit("Push").File("a.txt", strconv.Itoa(step)).Pushed()}}
			}
			said = append(said, fmt.Sprintf("%s %+v", now.Format(time.TimeOnly), p))
			// First what is due before it, which a write that is refused would take back with it.
			for _, state := range []*domainstest.State{ruled, byHand} {
				if before := now.Add(-time.Second); before.After(state.ReadClock().Now) {
					if _, err := state.SetClock(before); err != nil {
						t.Fatal(err)
					}
				}
			}
			_, err := ruled.Tell(write.Draft{Actor: actor, At: now, Payload: p})
			if instead != nil {
				p, instead = instead, p
			}
			_, other := byHand.Tell(write.Draft{Actor: actor, At: now, Payload: p})
			if fmt.Sprint(err) != fmt.Sprint(other) {
				t.Fatalf("seed %d: %v with rules, and by hand %v\n%s", n, err, other, strings.Join(said, "\n"))
			}
			h.reads()
			switch p := instead.(type) {
			case runners.Scripted[prdomain.JobOutcome]:
				rule := &handRule{Rule: p.Rule}
				h.rules = append(h.rules, rule)
				waiting := slices.SortedFunc(maps.Values(h.jobs), func(a, b *handJob) int { return a.told - b.told })
				for _, j := range waiting {
					if j.told >= 0 && j.started.IsZero() {
						h.meets(rule, j, now)
					}
				}
			case runners.Cleared:
				h.rules = nil
				for _, j := range h.jobs {
					if j.started.IsZero() {
						j.rule = nil
					}
				}
			}
			compareLogs(t, n, ruled, byHand, said)
		}
		for _, wr := range ruled.Writes() {
			if p, ok := wr.Payload.(prdomain.CheckRunUpdated); ok && p.Outputs != nil {
				reports++
				if p.Conclusion == cancelled {
					stopped++
				}
			}
		}
		ruled.Done()
		byHand.Done()
	}
	t.Logf("%d jobs ended by a rule, %d of them stopped", reports, stopped)
	if reports < 500 || stopped < 50 {
		t.Error("the runs came upon too little")
	}
}

func compareLogs(t *testing.T, seed int, ruled, byHand *domainstest.State, said []string) {
	t.Helper()
	lines := func(l *domainstest.State) []string {
		out := make([]string, 0, l.Len())
		for _, w := range l.Writes() {
			payload := w.Payload
			switch payload.(type) {
			case runners.Scripted[prdomain.JobOutcome], runners.Cleared:
				payload = faults.FaultsCleared{}
			}
			line, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%d %s %s %s %s", w.Seq, w.At.Format(time.DateTime), w.Actor, payload.WriteType(), line))
		}
		return out
	}
	a, b := lines(ruled), lines(byHand)
	for i := range max(len(a), len(b)) {
		var is, want string
		if i < len(a) {
			is = a[i]
		}
		if i < len(b) {
			want = b[i]
		}
		if is != want {
			t.Fatalf("seed %d: the rules have\n%s\nand the hand\n%s\nafter\n%s", seed, is, want, strings.Join(said, "\n"))
		}
	}
}
