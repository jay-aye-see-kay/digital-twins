package prdomain_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// A job's if: (card 320, docs/actions.md#conditions-a-plan-has-no-word-for). Documented, where a rule isn't said
// to be believed:
// https://docs.github.com/en/actions/reference/workflows-and-actions/expressions#status-check-functions
// https://docs.github.com/en/actions/reference/workflows-and-actions/contexts#needs-context
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idoutputs
// TestRunsBesideAModel plays random ones.

// ends has a runner end the job, saying its outputs unless they are nil.
func (a *actionsLog) ends(name string, how prdomain.CheckConclusion, outputs map[string]string) error {
	a.t.Helper()
	id, ok := a.domain.WorkflowJob("acme/api", a.suite, name)
	if !ok {
		a.t.Fatalf("no job %s", name)
	}
	_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: how, Outputs: outputs}})
	return err //nolint:wrapcheck // the error is what is tested
}

func (a *actionsLog) must(err error) {
	a.t.Helper()
	if err != nil {
		a.t.Fatal(err)
	}
}

// stateOf is what became of a job of the latest attempt, "" if it isn't made.
func (a *actionsLog) stateOf(name string) string {
	s := a.domain.CheckSuites("acme/api")[a.suite]
	run := s.Jobs[1+slices.IndexFunc(s.Plan, func(j prdomain.PlannedJob) bool { return j.Name == name })]
	if run.Conclusion != "" {
		return string(run.Conclusion)
	}
	return string(run.Status)
}

// filePlan is the plan of a file whose job next has the if:, after a build, a lint and a docs
// that doesn't run on a push.
func filePlan(t *testing.T, cond string) prdomain.Plan {
	t.Helper()
	p, ok := plannedFrom(t, []byte(`
on: push
jobs:
  build: {runs-on: ubuntu-latest, outputs: {src: x}, steps: [{run: make}]}
  lint: {runs-on: ubuntu-latest, steps: [{run: make lint}]}
  docs: {runs-on: ubuntu-latest, if: github.event_name == 'release', steps: [{run: make docs}]}
  next:
    runs-on: ubuntu-latest
    needs: [build, lint, docs]
    if: `+cond+`
    steps: [{run: make next}]
`))
	if !ok {
		t.Fatalf("%s isn't planned", cond)
	}
	return p
}

// TestCommonConditions plans the conditions that real files have (card 314's list) and plays
// each through what can become of the two jobs before it.
func TestCommonConditions(t *testing.T) { //nolint:funlen // two tables
	t.Parallel()
	const (
		q, s, c = "queued", "skipped", "cancelled"
	)
	for _, tt := range []struct {
		cond string
		// What becomes of the job once build passes with src: true, passes without it, fails,
		// passes beside a lint that fails, and is cancelled by its runner; when the run is cancelled
		// before build passes with src: true, and before it is out of time; and when it is cancelled
		// while the job, brought on by the first, runs, or by the second if the first doesn't.
		true, none, fails, lint, cancelled, stopped, stoppedEnds, runs string
	}{
		{"${{ !failure() && !cancelled() }}", q, q, s, s, q, c, c, c},
		{"${{ !cancelled() }}", q, q, q, q, q, c, c, c},
		{"${{ !failure() }}", q, q, s, s, q, q, q, "goes on"},
		{"${{ failure() || success() }}", s, s, q, q, s, s, s, ""}, // docs was skipped
		{"always() && needs.build.result == 'success'", q, q, s, q, s, q, c, "goes on"},
		{"${{ !cancelled() && needs.build.result == 'success' }}", q, q, s, q, s, c, c, c},
		{"always() && (needs.build.result == 'success' || needs.build.result == 'skipped') && needs.lint.result != 'failure'", q, q, s, s, s, q, c, "goes on"},
		{"always() && !contains(needs.*.result, 'failure') && !contains(needs.*.result, 'cancelled')", q, q, s, s, s, q, c, "goes on"},
		{"always() && contains(needs.*.result, 'failure')", s, s, q, q, s, s, s, ""},
		{"always() && needs.build.outputs.src == 'true'", q, s, s, q, s, q, c, "goes on"},
		{"${{ !cancelled() && needs.build.outputs.src == 'true' }}", q, s, s, q, s, c, c, c},
		{"${{ !failure() && !cancelled() && needs.build.outputs.src == 'true' }}", q, s, s, s, s, c, c, c},
		{"needs.build.outputs.src == 'true'", s, s, s, s, s, s, s, ""}, // docs was skipped, so success() is false
		{"${{ !cancelled() && (needs.build.outputs.src == 'true' || github.ref == 'refs/heads/main') }}", q, q, q, q, q, c, c, c},
		{"always() && needs.docs.result == 'skipped' && needs.build.outputs.src != 'true'", s, q, q, s, q, s, q, "goes on"},
		{"cancelled()", s, s, s, s, s, q, q, ""},
	} {
		type run struct {
			name, want string
			play       func(a *actionsLog)
		}
		src, unset, none := map[string]string{"src": "true"}, map[string]string{"src": ""}, map[string]string{}
		starts := func(a *actionsLog) { a.report("build", "in_progress"); a.report("lint", "in_progress") }
		passed := func(a *actionsLog, outputs map[string]string) {
			starts(a)
			a.must(a.ends("lint", prdomain.ConclusionSuccess, none))
			a.must(a.ends("build", prdomain.ConclusionSuccess, outputs))
		}
		for _, r := range []run{
			{"build passes, with src", tt.true, func(a *actionsLog) { passed(a, src) }},
			{"build passes, without", tt.none, func(a *actionsLog) { passed(a, unset) }},
			{"build fails", tt.fails, func(a *actionsLog) {
				starts(a)
				a.must(a.ends("lint", prdomain.ConclusionSuccess, none))
				a.must(a.ends("build", prdomain.ConclusionFailure, none))
			}},
			{"lint fails", tt.lint, func(a *actionsLog) {
				starts(a)
				a.must(a.ends("build", prdomain.ConclusionSuccess, src))
				a.must(a.ends("lint", prdomain.ConclusionFailure, none))
			}},
			{"build's runner cancels it", tt.cancelled, func(a *actionsLog) {
				starts(a)
				a.must(a.ends("lint", prdomain.ConclusionSuccess, none))
				a.must(a.ends("build", prdomain.ConclusionCancelled, none))
			}},
			{"cancelled, and build passes", tt.stopped, func(a *actionsLog) {
				starts(a)
				a.must(a.ends("lint", prdomain.ConclusionSuccess, none))
				a.cancel(false)
				a.must(a.ends("build", prdomain.ConclusionSuccess, src))
			}},
			{"cancelled, and nobody ends build", tt.stoppedEnds, func(a *actionsLog) {
				starts(a)
				a.must(a.ends("lint", prdomain.ConclusionSuccess, none))
				a.cancel(false)
				a.wait(prdomain.CancelTimeout)
			}},
			{"cancelled as it runs", tt.runs, func(a *actionsLog) {
				outputs := src
				if tt.true != q {
					outputs = unset
				}
				if passed(a, outputs); tt.runs == "" {
					return
				}
				a.report("next", "in_progress")
				a.cancel(false)
				a.wait(prdomain.CancelTimeout)
			}},
		} {
			a := playRun(t, filePlan(t, tt.cond))
			r.play(a)
			want := r.want
			if want == "goes on" {
				want = "in_progress"
			}
			if got := a.stateOf("next"); got != want && want != "" {
				t.Errorf("%s: %s: %s, want %s", tt.cond, r.name, got, want)
			}
		}
	}
}

// Each result that needs.x.result can be: that of a job under continue-on-error and of a
// matrix are believed (A41).
func TestNeededResults(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		plan []string
		ends string // of x, or each x/1 and x/2
		want string
	}{
		{"passed", []string{"x"}, "success", "success"},
		{"failed", []string{"x"}, "failure", "failure"},
		{"timed out", []string{"x"}, "timed_out", "failure"},
		{"cancelled", []string{"x"}, "cancelled", "cancelled"},
		{"skipped", []string{"x: ?never"}, "", "skipped"},
		{"allowed to fail", []string{"x: !"}, "failure", "success"},
		{"a matrix, all passed", []string{"x/1", "x/2"}, "success success", "success"}, //nolint:dupword // one of each job
		{"a matrix, one failed", []string{"x/1", "x/2"}, "success failure", "failure"},
		{"a matrix that failed fast", []string{"x/1", "x/2"}, "failure", "failure"},
		{"a matrix, one cancelled", []string{"x/1", "x/2"}, "cancelled success", "cancelled"},
		{"a matrix whose failure is allowed", []string{"x/1: !", "x/2"}, "failure success", "success"},
		{"a matrix skipped", []string{"x/1: ?never", "x/2: ?never"}, "", "skipped"},
	} {
		p := plan(append(c.plan, "z: x")...)
		p[len(p)-1].If = "always() && needs.x.result == '" + c.want + "'"
		for i := range p[:len(p)-1] {
			if c.name == "a matrix that failed fast" {
				break
			}
			p[i].FailFast = new(false)
		}
		a := playRun(t, p)
		for i, end := range strings.Fields(c.ends) {
			a.report(p[i].Name, "in_progress")
			a.must(a.ends(p[i].Name, prdomain.CheckConclusion(end), nil))
		}
		if got := a.stateOf("z"); got != "queued" {
			t.Errorf("%s: its result isn't %s: z is %q", c.name, c.want, got)
		}
	}
}

// Outputs nobody told are refused at the report that ends their job, where an if: may read
// them, and nothing is recorded; {} says that there are none. A report that settles an if:
// that fails is refused too.
func TestOutputsUntold(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	const reads = "reads what no report said"
	for _, c := range []struct {
		name, cond string
		play       func(a *actionsLog) error // the last report
		want       string                    // in its error
	}{
		{"not said", "needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("a", "success", nil) }, reads},
		{"none", "needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("a", "success", map[string]string{}) }, ""},
		{"another's", "needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("b", "success", nil) }, ""},
		{"not said of a failure, which settles it", "needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("a", "failure", nil) }, ""},
		{"not said of a failure, which doesn't", "always() && needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("a", "failure", nil) }, reads},
		{"said by a runner that cancels", "always() && needs.a.outputs.x == 'y'", func(a *actionsLog) error { return a.ends("a", "cancelled", nil) }, reads},
		{"not said past another failure", "needs.a.outputs.x == 'y'", func(a *actionsLog) error {
			a.must(a.ends("b", "failure", nil))
			return a.ends("a", "success", nil)
		}, ""},
		{"not said in a run asked to stop", "always() && needs.a.outputs.x == 'y'", func(a *actionsLog) error {
			a.cancel(false)
			return a.ends("a", "success", nil)
		}, reads},
		{"all of them", "always() && contains(toJSON(needs), 'y')", func(a *actionsLog) error { return a.ends("b", "success", nil) }, reads},
		{"what isn't JSON, before it is asked", "always() && fromJSON(needs.a.outputs.x)", func(a *actionsLog) error {
			return a.ends("a", "success", map[string]string{"x": "yes"})
		}, ""},
		{"what isn't JSON, as it is asked", "always() && fromJSON(needs.a.outputs.x)", func(a *actionsLog) error {
			a.must(a.ends("b", "success", nil))
			return a.ends("a", "success", map[string]string{"x": "yes"})
		}, "json-invalid"},
		{"the same in a run asked to stop", "always() && fromJSON(needs.a.outputs.x)", func(a *actionsLog) error {
			a.cancel(false)
			a.must(a.ends("b", "success", nil))
			return a.ends("a", "success", map[string]string{"x": "yes"})
		}, "json-invalid"},
		{"what is JSON", "always() && fromJSON(needs.a.outputs.x)", func(a *actionsLog) error {
			a.must(a.ends("b", "success", nil))
			return a.ends("a", "success", map[string]string{"x": "true"})
		}, ""},
		{"before the job's end", "always()", func(a *actionsLog) error {
			id, _ := a.domain.WorkflowJob("acme/api", a.suite, "a")
			_, err := a.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Outputs: map[string]string{}}})
			return err //nolint:wrapcheck // the error is what is tested
		}, "doesn't end it"},
		{"of a job no runner took", "always()", func(a *actionsLog) error { return a.ends("late", "cancelled", map[string]string{"x": "y"}) }, "no runner took it"},
		{"twice but for the case", "always()", func(a *actionsLog) error { return a.ends("a", "success", map[string]string{"x": "y", "X": "z"}) }, "differ only in their case"},
		{"without a name", "always()", func(a *actionsLog) error { return a.ends("a", "success", map[string]string{"": "y"}) }, "without a name"},
		{"1 MB, in UTF-16", "always()", func(a *actionsLog) error {
			return a.ends("a", "success", map[string]string{"xy": strings.Repeat("é", prdomain.MaxJobOutputs/2-2)})
		}, ""},
		{"over it", "always()", func(a *actionsLog) error {
			return a.ends("a", "success", map[string]string{"xy": strings.Repeat("e", prdomain.MaxJobOutputs/2-1)})
		}, "more than 1 MB"},
	} {
		p := plan("a", "b", "late", "z: a b")
		p[3].If = c.cond
		a := playRun(t, p)
		a.report("a", "in_progress")
		a.report("b", "in_progress")
		err := c.play(a)
		if c.want == "" && err != nil || c.want != "" && !strings.Contains(fmt.Sprint(err), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if err != nil && a.stateOf("late") == "queued" && a.stateOf("z") != "" {
			t.Errorf("%s: refused, and z is %s", c.name, a.stateOf("z"))
		}
	}
}

// Nobody is there to refuse when the clock ends a job: it has no outputs, and an if: that
// fails on that doesn't hold (twin).
func TestConditionsOnTheClock(t *testing.T) {
	t.Parallel()
	for cond, want := range map[string]string{
		"always() && needs.a.outputs.x == ''": "queued", "always() && fromJSON(needs.a.outputs.x)": "skipped", "!cancelled() && needs.a.result == 'cancelled'": "queued",
	} {
		p := plan("a", "z: a")
		p[1].If = cond
		a := playRun(t, p)
		a.report("a", "in_progress")
		a.wait(6 * time.Hour)
		if got := a.stateOf("z"); got != want {
			t.Errorf("%s: %s, want %s", cond, got, want)
		}
		a.checkReload()
	}
}

// The outputs of a matrix are those of all its jobs together, and the last to end that sets
// one has it, unless it is empty: also when a re-run ends one again, and copies the rest.
func TestMatrixOutputs(t *testing.T) {
	t.Parallel()
	p := plan("m/1", "m/2", "m/3", "same: m", "both: m", "kept: m")
	p[3].If, p[4].If, p[5].If = "needs.m.outputs.which == 'two'", "needs.m.outputs.one && needs.m.outputs.two", "needs.m.outputs.last == '1'"
	a := playRun(t, p)
	for _, name := range []string{"m/1", "m/2", "m/3"} {
		a.report(name, "in_progress")
	}
	a.must(a.ends("m/3", "success", map[string]string{"which": "three"}))
	a.must(a.ends("m/2", "success", map[string]string{"which": "two", "two": "2", "one": "", "last": "2"}))
	if err := a.ends("m/1", "success", nil); err == nil {
		t.Error("a matrix's job that says no outputs is taken")
	}
	a.must(a.ends("m/1", "success", map[string]string{"Which": "", "one": "1", "two": "", "last": "1"}))
	a.wantLatest("the last to set it is the second", "1 queued: m/1=success m/2=success m/3=success same=queued both=queued kept=queued")
	for _, name := range []string{"same", "both", "kept"} {
		a.runs(name, "success")
	}
	a.must(a.rerun(prdomain.WorkflowRunRerequested{Job: a.jobAt(3)}))
	a.report("m/3", "in_progress")
	a.must(a.ends("m/3", "success", map[string]string{"WHICH": "three"}))
	a.wantLatest("and then the third", "2 queued: [m/1=success] [m/2=success] m/3=success same=skipped both=queued kept=queued")
	a.checkReload()
}

// A job that a re-run copies brings its result and its outputs. If nobody told them, and an if:
// now reads them, the re-run is refused.
func TestRerunConditions(t *testing.T) {
	t.Parallel()
	request := func() *actionsLog {
		p := plan("changes", "test", "ship: changes test", "tell: changes ship")
		p[2].If, p[3].If = "needs.changes.outputs.src == 'true'", "always() && needs.ship.result != 'success' && needs.changes.result == 'success'"
		a := playRun(t, p)
		a.report("changes", "in_progress")
		a.runs("test", "failure")
		return a
	}
	a := request()
	a.must(a.ends("changes", "success", map[string]string{"src": "true"}))
	a.runs("tell", "success")
	a.wantLatest("test failed", "1 completed failure: changes=success test=failure ship=skipped tell=success")
	a.must(a.rerun(prdomain.WorkflowRunRerequested{Failed: true}))
	a.runs("test", "success")
	a.wantLatest("test passes", "2 queued: [changes=success] test=success ship=queued")
	a.runs("ship", "success")
	a.wantLatest("and ship", "2 completed success: [changes=success] test=success ship=success tell=skipped")
	a.checkReload()

	a = request()
	a.must(a.ends("changes", "success", nil)) // as test failed, ship doesn't read them
	a.runs("tell", "success")
	if err := a.rerun(prdomain.WorkflowRunRerequested{Failed: true}); !strings.Contains(fmt.Sprint(err), "`changes`") {
		t.Errorf("a re-run of what reads outputs nobody told: %v", err)
	}
	a.must(a.rerun(prdomain.WorkflowRunRerequested{}))
}

// A job of a matrix run again alone, whose if: no longer holds, is skipped under its own name:
// the rest of the matrix is there (twin).
func TestRerunOneOfAMatrixSkipped(t *testing.T) {
	t.Parallel()
	p := plan("a", "m/1", "m/2", "z: m ?always")
	p[1].If, p[2].If = "cancelled() || failure()", "cancelled() || failure()"
	a := playRun(t, p)
	a.wantLatest("skipped as one", "1 queued: a=queued m/${{ matrix.x }}=skipped z=queued")

	p = plan("a", "m/1: a", "m/2: a", "z: m ?always")
	p[1].If, p[2].If = "cancelled()", "cancelled()"
	a = playRun(t, p)
	a.report("a", "in_progress")
	a.cancel(false)
	a.report("a", "cancelled")
	a.runs("m/1", "success")
	a.runs("m/2", "failure")
	a.runs("z", "success")
	a.must(a.rerun(prdomain.WorkflowRunRerequested{Job: a.jobAt(2)}))
	a.wantLatest("one again, in an attempt nobody stopped", "2 queued: [a=cancelled] [m/2=failure] m/1=skipped z=queued")
	a.checkReload()
}

// What a plan's if: can't be is refused at the request.
func TestConditionsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		edit func(p prdomain.Plan)
		want string
	}{
		{"one", nil, ""},
		{"the words of when", func(p prdomain.Plan) { p[1].When = prdomain.WhenAlways }, "a when and an if"},
		{"jobs whose names differ in their case", func(p prdomain.Plan) { p[0].Key, p[1].Needs, p[2].Needs = "B", []string{"b", "B"}, []string{"b", "B"} }, "differ only in their case"},
		{"a job it doesn't need", func(p prdomain.Plan) { p[1].If = "always() && needs.a.result == 'success'" }, "doesn't need `a`"},
		{"another context", func(p prdomain.Plan) { p[1].If = "github.ref == 'x'" }, "context-unavailable"},
		{"no expression", func(p prdomain.Plan) { p[1].If = "always() &&" }, "expression-malformed"},
		{"no labels", func(p prdomain.Plan) { p[1].Labels = nil }, "needs the labels"},
		{"a matrix of two", func(p prdomain.Plan) { p[2].If = "" }, "they are one matrix"},
	} {
		p := plan("a", "m/1: b", "m/2: b", "b: a")
		p[1].If, p[2].If = "!failure()", "!failure()"
		if c.edit != nil {
			c.edit(p)
		}
		x := newSuiteWorld()
		run := actionsRun(x.sha, 0)
		run.Jobs = p
		x.w.Do("alice", run)
		if err := x.w.Err(); c.want == "" && err != nil || !strings.Contains(fmt.Sprint(err), c.want) {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
}

// The two fields in a saved log: left out if they aren't told, so that a plan without them is
// saved as it was, and {} kept, as it says something. A story tells both.
func TestConditionsSaved(t *testing.T) {
	t.Parallel()
	x := newSuiteWorld()
	run := x.w.Repo("acme/api").Workflow(ciPath, "CI").By("alice").PlansJobs(
		prdomain.PlannedJob{Key: "changes"}, prdomain.PlannedJob{Key: "none"}, prdomain.PlannedJob{Key: "plain"},
		prdomain.PlannedJob{Key: "ship", Needs: []string{"changes", "none"}, If: "needs.changes.outputs.src == 'true' && !needs.none.outputs.x"},
	).RunTitled(x.sha, "push", "Initial commit")
	run.Job("changes").Steps("diff").Outputs(map[string]string{"src": "true", "docs": ""}).Starts().Succeeds()
	run.Job("none").Outputs(nil).Succeeds()
	run.Job("plain").Succeeds()
	run.Job("ship").Succeeds()
	x.w.Check(t)
	saved, err := x.w.JSONL()
	if err != nil {
		t.Fatal(err)
	}
	var told []string
	for line := range strings.Lines(string(saved)) {
		var ev struct {
			Type    string `json:"type"`
			Payload struct {
				Outputs *json.RawMessage `json:"outputs"`
			} `json:"payload"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		if ev.Type == string(prdomain.TypeCheckRunUpdated) {
			told = append(told, "-")
			if ev.Payload.Outputs != nil {
				told[len(told)-1] = string(*ev.Payload.Outputs)
			}
		}
	}
	if want := []string{"-", `{"docs":"","src":"true"}`, "{}", "-", "-"}; !slices.Equal(told, want) {
		t.Errorf("outputs %q, want %q", told, want)
	}
	if n := bytes.Count(saved, []byte(`"if":`)); n != 1 {
		t.Errorf("%d jobs with an if", n)
	}
}
