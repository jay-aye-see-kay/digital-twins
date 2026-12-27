package prdomain_test

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/domains"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// job writes a planned job: "ship: build test ?always !" needs build and test, runs
// always and may fail.
func job(text string) prdomain.PlannedJob {
	key, rest, _ := strings.Cut(text, ":")
	j := prdomain.PlannedJob{Key: key, Name: key, Labels: []string{"ubuntu-latest"}}
	if base, _, matrix := strings.Cut(key, "/"); matrix {
		j.Key, j.MatrixName = base, base+"/${{ matrix.x }}"
	}
	for f := range strings.FieldsSeq(rest) {
		if when, ok := strings.CutPrefix(f, "?"); ok {
			j.When = prdomain.JobWhen(when)
		} else if f == "!" {
			j.ContinueOnError = true
		} else {
			j.Needs = append(j.Needs, f)
		}
	}
	return j
}

func plan(jobs ...string) prdomain.Plan {
	out := make(prdomain.Plan, len(jobs))
	for i, j := range jobs {
		out[i] = job(j)
	}
	return out
}

// TestPlan plays runs to their end: every job queued ends at once, with the
// conclusion told or success. The rules and how sure each is:
// docs/actions.md#derived-state. Documented:
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idneeds
// https://docs.github.com/en/actions/reference/workflows-and-actions/expressions#status-check-functions
func TestPlan(t *testing.T) {
	t.Parallel()
	const (
		failure, cancelled, skipped = prdomain.ConclusionFailure, prdomain.ConclusionCancelled, prdomain.ConclusionSkipped
		success, timedOut           = prdomain.ConclusionSuccess, prdomain.ConclusionTimedOut
	)
	type ends = map[string]prdomain.CheckConclusion
	for _, c := range []struct {
		name string
		plan prdomain.Plan
		ends ends
		made string // the jobs in the order GitHub makes them, a skipped one in brackets
		want prdomain.CheckConclusion
	}{
		{"one job", plan("a"), nil, "a", success},
		{"the file's order, needs first", plan("c: b", "b: a", "a", "d"), nil, "a d b c", success},
		{"a failure", plan("a", "b"), ends{"a": failure}, "a b", failure},
		{"a skipped chain", plan("a", "b: a", "c: b", "d"), ends{"a": failure}, "a d [b] [c]", failure},
		{"a skip skips on", plan("a: ?never", "b: a", "c"), nil, "[a] [b] c", success},
		{"always", plan("a", "b: a ?always"), ends{"a": failure}, "a b", failure},
		{"not cancelled", plan("a", "b: a ?not_cancelled"), ends{"a": failure}, "a b", failure},
		{"success past an always", plan("a", "b: a ?always", "c: b"), ends{"a": failure}, "a b [c]", failure},
		{"success past an always, after a skip", plan("a: ?never", "b: a ?always", "c: b"), nil, "[a] b [c]", success},
		{"failure, with one", plan("a", "b: a", "c: b ?failure"), ends{"a": failure}, "a [b] c", failure},
		{"failure, without", plan("a", "b: a ?failure"), nil, "a [b]", success},
		{"failure, after a cancelled job", plan("a", "b: a ?failure"), ends{"a": cancelled}, "a [b]", cancelled},
		{"continue on error", plan("a: !", "b: a"), ends{"a": failure}, "a b", success},
		{"continue on error, timed out", plan("a: !"), ends{"a": timedOut}, "a", success},
		{"failure, after one allowed", plan("a: !", "b: a ?failure"), ends{"a": failure}, "a [b]", success},
		{"an allowed failure beside another", plan("a: !", "b"), ends{"a": failure, "b": failure}, "a b", failure},
		{"cancelled under continue on error", plan("a: !", "b: a"), ends{"a": cancelled}, "a [b]", cancelled},
		{"a mixed failure", plan("a", "b", "c", "d: a"), ends{"b": cancelled, "c": failure}, "a b c d", failure},
		{"timed out", plan("a", "b: a"), ends{"a": timedOut}, "a [b]", failure},
		{"a cancelled job", plan("a", "b"), ends{"a": cancelled}, "a b", cancelled},
		{"every job skipped", plan("a: ?never", "b: a", "c: ?failure"), nil, "[a] [b] [c]", skipped},
		{"a matrix that needs a build", plan("a", "m/1: a", "m/2: a", "z: m"), nil, "a m/1 m/2 z", success},
		{"a matrix skipped", plan("a", "m/1: a", "m/2: a", "z: m", "r: m ?always"), ends{"a": failure}, "a [m/${{ matrix.x }}] [z] r", failure},
		{"a matrix of one skipped", plan("a", "m/1: a ?failure"), nil, "a [m/${{ matrix.x }}]", success},
		{"only a matrix, skipped", plan("m/1: ?never", "m/2: ?never"), nil, "[m/${{ matrix.x }}]", skipped},
		{"a matrix, one failing", plan("m/1", "m/2", "z: m"), ends{"m/2": failure}, "m/1 m/2 [z]", failure},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, end := playPlan(t, c.plan, c.ends)
			if got != c.made || end != c.want {
				t.Errorf("made %s, ending %q\nwant %s, ending %q", got, end, c.made, c.want)
			}
		})
	}
}

// playPlan makes the jobs of a plan and ends each, oldest first, once no more can
// be made, checking at each step that the run isn't over before its jobs are.
func playPlan(t *testing.T, p prdomain.Plan, ends map[string]prdomain.CheckConclusion) (made string, end prdomain.CheckConclusion) {
	t.Helper()
	jobs, waiting := prdomain.RunJobs{}, []int{}
	var names []string
	for {
		status, conclusion := p.State(jobs, prdomain.StopNone, false)
		next, born, ok := p.Next(jobs, prdomain.StopNone, false)
		switch {
		case ok || len(waiting) > 0:
			if status == prdomain.CheckCompleted || conclusion != "" {
				t.Errorf("after %v: %s %q, with jobs to come", names, status, conclusion)
			}
		default:
			if status != prdomain.CheckCompleted {
				t.Errorf("at the end: %s with %d jobs of %d", status, len(jobs), len(p))
			}
			return strings.Join(names, " "), conclusion
		}
		switch {
		case ok && born != "":
			jobs[next] = prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSkipped, Unexpanded: true}
			names = append(names, "["+cmp.Or(p[next-1].MatrixName, p[next-1].Name)+"]")
		case ok:
			jobs[next] = prdomain.SuiteRun{Status: prdomain.CheckQueued}
			names, waiting = append(names, p[next-1].Name), append(waiting, next)
		default:
			conclusion := prdomain.ConclusionSuccess
			if told, ok := ends[p[waiting[0]-1].Name]; ok {
				conclusion = told
			}
			jobs[waiting[0]] = prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: conclusion}
			waiting = waiting[1:]
		}
	}
}

// Only a job that is skipped may have no labels: what would queue one without them
// is refused, at the request or at the report that brings it on.
func TestJobWithoutLabels(t *testing.T) {
	t.Parallel()
	bare := func(jobs ...string) prdomain.Plan {
		p := plan(jobs...)
		p[len(p)-1].Labels = nil
		return p
	}
	for _, c := range []struct {
		name string
		plan prdomain.Plan
		ends prdomain.CheckConclusion
		err  error
	}{
		{"queued at once", bare("a"), "", eventlog.ErrInvalid},
		{"skipped at once", bare("a", "b: ?never"), "", nil},
		{"skipped after a failure", bare("a", "b: a"), prdomain.ConclusionFailure, nil},
		{"queued after a success", bare("a", "b: a"), prdomain.ConclusionSuccess, eventlog.ErrInvalid},
	} {
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = c.plan
		x.w.Do("alice", run)
		if c.ends != "" {
			x.w.Do(orgdomain.ActionsBot, prdomain.CheckRunUpdated{
				Repo: "acme/api", Run: lastSeq(t, x.w, prdomain.TypeCheckRunCreated), Conclusion: c.ends,
				Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"},
			})
		}
		wantErr(t, c.name, x.w.Err(), c.err)
	}
}

// A long chain, skipped from its start: each job is made, in order, and the run is
// skipped.
func TestLongChainSkipped(t *testing.T) {
	t.Parallel()
	const n = 256
	jobs := make([]string, n)
	jobs[0] = "j0: ?never"
	for i := 1; i < n; i++ {
		jobs[i] = fmt.Sprintf("j%d: j%d", i, i-1)
	}
	x := newSuiteWorld()
	run := actionsRun(x.sha, 0)
	run.Jobs = plan(jobs...)
	x.w.Do("alice", run)
	x.w.Check(t)
	for _, s := range domainOf(t, x.w).CheckSuites("acme/api") {
		if status, conclusion := s.Plan.State(s.Jobs, s.Stop, s.Waits); len(s.Runs) != n || status != prdomain.CheckCompleted || conclusion != prdomain.ConclusionSkipped {
			t.Errorf("%d jobs, %s %s", len(s.Runs), status, conclusion)
		}
	}
}

// A matrix cancelled before it is expanded is one job too, at its first place: the
// run isn't left waiting for the others, and what needs it is asked.
func TestPlanMatrixCancelledUnexpanded(t *testing.T) {
	t.Parallel()
	p := plan("a", "m/1: a", "m/2: a", "z: m")
	made := prdomain.RunJobs{
		1: {Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess},
		2: {Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionCancelled, Unexpanded: true},
	}
	if place, born, ok := p.Next(made, prdomain.StopNone, false); place != 4 || born != prdomain.ConclusionSkipped || !ok {
		t.Errorf("next: %d, %q, %v, want z skipped", place, born, ok)
	}
	made[4] = prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSkipped}
	if _, _, ok := p.Next(made, prdomain.StopNone, false); ok {
		t.Error("another job after the last")
	}
	if s, c := p.State(made, prdomain.StopNone, false); s != prdomain.CheckCompleted || c != prdomain.ConclusionCancelled {
		t.Errorf("the run: %s %q", s, c)
	}
}

// A run of a build and a matrix that needs it, whose raw name isn't told: queued as
// planned when the build passes; and what would skip it, a report or the run's own
// request, directly or through another skip, is refused by name with nothing
// recorded, after which another report is taken.
func TestMatrixWithoutItsName(t *testing.T) {
	t.Parallel()
	unnamed := func(jobs ...string) prdomain.Plan {
		p := plan(jobs...)
		for i := range p {
			p[i].MatrixName = ""
		}
		return p
	}
	request := func(p prdomain.Plan) *suiteWorld {
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = p
		x.w.Do("alice", run)
		return x
	}
	for _, p := range []prdomain.Plan{unnamed("a", "m/1: a", "m/2: a"), unnamed("a", "b: a", "m/1: b", "m/2: b")} {
		x := request(p)
		log, err := x.w.Log()
		if err != nil {
			t.Fatal(err)
		}
		before := log.Events()
		report := func(c prdomain.CheckConclusion) error {
			_, err := log.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, At: x.w.Now(), Payload: prdomain.CheckRunUpdated{
				Repo: "acme/api", Run: before[len(before)-1].Seq, Conclusion: c, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"},
			}})
			return err //nolint:wrapcheck // the error is what is tested
		}
		for _, c := range []prdomain.CheckConclusion{prdomain.ConclusionFailure, prdomain.ConclusionCancelled} {
			if err := report(c); !errors.Is(err, prdomain.ErrCheckUnmodelled) || !strings.Contains(err.Error(), "matrix_name") {
				t.Errorf("a build that ends %s: %v", c, err)
			}
			if n := len(log.Events()); n != len(before) {
				t.Errorf("%d events recorded by a refused report", n-len(before))
			}
		}
		if err := report(prdomain.ConclusionSuccess); err != nil {
			t.Errorf("a build that passes: %v", err)
		}
	}
	for _, p := range []prdomain.Plan{unnamed("m/1: ?never", "m/2: ?never"), unnamed("a: ?never", "m/1: a", "m/2: a")} {
		x := request(p)
		wantErr(t, "a matrix skipped at once", x.w.Err(), prdomain.ErrCheckUnmodelled)
	}
}

// TestPlanStatus is a run's status before it is over. All of it is believed (A22):
// what was observed is a started run that read queued, about a minute after it had
// 26 jobs running and none queued.
func TestPlanStatus(t *testing.T) {
	t.Parallel()
	const queued, running = prdomain.CheckQueued, prdomain.CheckInProgress
	is := func(s prdomain.CheckStatus) prdomain.SuiteRun { return prdomain.SuiteRun{Status: s} }
	ended := prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess}
	copied := prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSuccess, Copied: true}
	skip := prdomain.SuiteRun{Status: prdomain.CheckCompleted, Conclusion: prdomain.ConclusionSkipped}
	for _, c := range []struct {
		name string
		made prdomain.RunJobs
		want prdomain.CheckStatus
	}{
		{"requested", prdomain.RunJobs{}, queued},
		{"a job queued", prdomain.RunJobs{1: is(queued)}, queued},
		{"a job running", prdomain.RunJobs{1: is(running)}, running},
		{"one running, one queued", prdomain.RunJobs{1: is(running), 2: is(queued)}, queued},
		{"one ended, one running", prdomain.RunJobs{1: ended, 2: is(running)}, running},
		{"one ended, one queued", prdomain.RunJobs{1: ended, 2: is(queued)}, queued},
		{"one ended, the next not made", prdomain.RunJobs{1: ended, 2: ended}, running},
		{"one skipped, the next not made", prdomain.RunJobs{1: skip}, queued},
		{"run again, one copied", prdomain.RunJobs{1: copied}, queued},
		{"run again, one copied and one ended", prdomain.RunJobs{1: copied, 2: ended}, running},
	} {
		if s, k := plan("a", "b", "c: a b").State(c.made, prdomain.StopNone, false); s != c.want || k != "" {
			t.Errorf("%s: %s %q, want %s", c.name, s, k, c.want)
		}
	}
}

// ciChain has a run of build, then ship, a matrix, and report (always) on main,
// whose build fails.
func ciChain(t *testing.T) (x *suiteWorld, suite int64) {
	t.Helper()
	x = newSuiteWorld()
	run := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").
		PlansJobs(job("build"), job("ship/1: build"), job("ship/2: build"), job("report: ship ?always")).RunTitled(x.sha, "push", "Initial commit")
	run.Job("build").Starts().Fails()
	run.Job("report").Starts().Succeeds()
	x.w.Check(t)
	return x, run.SuiteID()
}

// The twin's own events are in the saved log, which loads to the same bytes; and a
// log told without them has them made, at the same places and times.
func TestRunToldOrLeftToTheTwin(t *testing.T) { //nolint:funlen // one log, told three ways
	t.Parallel()
	x, suite := ciChain(t)
	saved, err := x.w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	var told, left []string
	for line := range strings.Lines(string(saved)) {
		if !strings.Contains(line, `"type":"check_run_created"`) {
			_, line, _ = strings.Cut(line, ",") // a seq counts the file's lines
			left = append(left, "{"+line)
			continue
		}
		told = append(told, line)
	}
	if len(told) != 3 || !strings.Contains(told[1], `"conclusion":"skipped"`) {
		t.Fatalf("the jobs made:\n%s", strings.Join(told, ""))
	}
	for name, seed := range map[string]string{"saved": string(saved), "left to the twin": strings.Join(left, "")} {
		log, err := eventlog.Load(strings.NewReader(seed), nil, domains.All)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var again bytes.Buffer
		if err := log.Save(&again); err != nil {
			t.Fatal(err)
		}
		if again.String() != string(saved) {
			t.Errorf("%s: loads to\n%s\nwant\n%s", name, again.String(), saved)
		}
	}

	// Told event by event, each with its time, it is the same log too.
	byHand, err := eventlog.New(nil, domains.All)
	if err != nil {
		t.Fatal(err)
	}
	events, err := x.w.Events()
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		got, err := byHand.Append(eventlog.Draft{Actor: ev.Actor, Installation: ev.Installation, Job: ev.Job, At: ev.At, Payload: ev.Payload})
		if err != nil || got.Seq != ev.Seq {
			t.Fatalf("event %d told by hand: %d, %v", ev.Seq, got.Seq, err)
		}
	}

	d := domainOf(t, x.w)
	runs := d.CheckSuites("acme/api")[suite].Runs
	got := make([]string, 0, len(runs))
	for _, id := range runs {
		r, _ := d.CheckRun("acme/api", id)
		got = append(got, fmt.Sprint(r.Name, " ", r.Conclusion))
	}
	if want := []string{"build failure", "ship/${{ matrix.x }} skipped", "report success"}; !slices.Equal(got, want) {
		t.Errorf("jobs %v, want %v", got, want)
	}
}

// Jobs of two runs keep apart, a deleted repository's are forgotten, and a job
// is made in the second its needs end.
func TestRunsFollowed(t *testing.T) {
	t.Parallel()
	x := newSuiteWorld()
	ci := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").PlansJobs(job("build"), job("ship: build"))
	first, second := ci.RunTitled(x.sha, "push", "One"), ci.RunTitled(x.sha, "push", "Two")
	build := second.Job("build").Starts()
	x.w.Wait(time.Minute)
	build.Succeeds()
	x.w.Check(t)
	events, err := x.w.Events()
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	p, ok := last.Payload.(prdomain.CheckRunCreated)
	if !ok || p.Name != "ship" || p.CheckSuite != second.SuiteID() || !last.At.Equal(events[len(events)-2].At) {
		t.Fatalf("after build: %+v", last)
	}
	if id := first.Job("build").ID(); id == second.Job("build").ID() || id == ids.Database(0) {
		t.Errorf("the first run's build is %d", id)
	}
	x.w.Do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	x.w.Check(t)
}

// TestLabelsOf: a matrix that is over before it was expanded has the labels as the file has
// them, or if nobody told those what its jobs have in common. A job of its own has its own.
func TestLabelsOf(t *testing.T) {
	t.Parallel()
	p := plan("a", "m/1: a", "m/2: a")
	p[1].Labels, p[2].Labels = []string{"x64", "linux"}, []string{"mac", "x64"}
	whole := p[1].MatrixName
	if got := p.LabelsOf(2, whole); !slices.Equal(got, []string{"x64"}) {
		t.Errorf("in common: %q", got)
	}
	p[1].MatrixLabels = []string{"${{ matrix.os }}", "x64"}
	p[2].MatrixLabels = p[1].MatrixLabels
	for name, want := range map[string][]string{whole: p[1].MatrixLabels, p[1].Name: {"x64", "linux"}} {
		if got := p.LabelsOf(2, name); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
}
