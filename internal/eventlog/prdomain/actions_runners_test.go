package prdomain_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/runners"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Runner rules that run GitHub Actions' jobs (card 343, docs/actions.md#rules-that-run-jobs).
// They are the twin's own. What GitHub does with what they report is actions_*_test.go's.

func ruleOf(t *testing.T, body string) runners.Scripted[prdomain.JobOutcome] {
	t.Helper()
	var p runners.Scripted[prdomain.JobOutcome]
	d := json.NewDecoder(strings.NewReader(body))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	return p
}

func (a *actionsLog) rule(body string) {
	a.t.Helper()
	a.do(eventlog.HarnessActor, ruleOf(a.t, body))
}

// ran is what runners reported since the run was requested: a line for each report, with the
// seconds since then, the job, and its steps and logs.
func (a *actionsLog) ran() []string {
	a.t.Helper()
	a.wait(0)
	var out []string
	names := map[int64]string{}
	var began time.Time
	for _, ev := range a.Events()[a.from:] {
		at := func(when time.Time) int { return int(when.Sub(began).Seconds()) }
		switch p := ev.Payload.(type) {
		case prdomain.WorkflowRunRequested:
			if began.IsZero() {
				began = ev.At
			}
		case prdomain.CheckRunCreated:
			names[ev.Seq] = p.Name
		case prdomain.CheckRunUpdated:
			if p.Status == prdomain.CheckQueued || p.Status == prdomain.CheckPending {
				continue // GitHub's own
			}
			line := fmt.Sprintf("%d %s %s%s", at(ev.At), names[p.Run], p.Status, p.Conclusion)
			if p.Runner != nil {
				line += " on " + strings.ReplaceAll(p.Runner.Name, strconv.FormatInt(p.Run, 10), "N")
			}
			for _, s := range p.Steps {
				line += fmt.Sprintf(" | %s %s", s.Name, s.Status)
				if s.Conclusion != "" {
					line = strings.TrimSuffix(line, string(s.Status)) + fmt.Sprintf("%s %d-%d", s.Conclusion, at(*s.StartedAt), at(*s.CompletedAt))
				}
				if s.Log != nil {
					line += fmt.Sprintf(" %q", s.Log.Data)
				}
			}
			if p.Log != nil {
				line += fmt.Sprintf(" log %q", p.Log.Data)
			}
			for _, left := range p.Artifacts {
				line = fmt.Sprintf("%s leaves %s", line, left.Name)
			}
			out = append(out, line)
		}
	}
	return out
}

func (a *actionsLog) tells(what string, want ...string) {
	a.t.Helper()
	if got := a.ran(); !slices.Equal(got, want) {
		a.t.Errorf("%s: the log tells\n\t%s\nwant\n\t%s", what, strings.Join(got, "\n\t"), strings.Join(want, "\n\t"))
	}
}

// held is why the jobs that a rule has can't go on, by their names.
func (a *actionsLog) held() map[string]string {
	out := map[string]string{}
	a.asks(func(db projection.DB) {
		for _, j := range runners.Jobs[prdomain.JobOutcome](db) {
			if j.Next == nil {
				continue
			}
			if why := prproj.RuleHeld(blob.InlineOnly{})(db, *j.Next); why != "" {
				out[j.Names[0]] = why
			}
		}
	})
	return out
}

// left are the jobs that aren't over.
func (a *actionsLog) left() (jobs []runners.Waiting[prdomain.JobOutcome]) {
	a.asks(func(db projection.DB) { jobs = runners.Jobs[prdomain.JobOutcome](db) })
	return jobs
}

func (a *actionsLog) asks(what func(projection.DB)) {
	a.t.Helper()
	if err := a.Proj.Ask(a.t.Context(), func(db projection.DB) error { what(db); return nil }); err != nil {
		a.t.Fatal(err)
	}
}

// TestRulesRunAPlan: a matrix, a job that fails, one that needs them all, one that an if asks,
// and one of a self-hosted runner, each told by who runs it; nobody reports anything.
func TestRulesRunAPlan(t *testing.T) {
	t.Parallel()
	jobs := plan("test", "lint", "deploy: test lint", "tell: test lint", "pack")
	own := jobs[4]
	own.Labels = []string{"self-hosted", "arm"}
	jobs[4] = own
	jobs[3].If = "always() && needs.test.outputs.y == ''"
	other := jobs[0]
	jobs[0].Name, jobs[0].MatrixName, jobs[0].Matrix = "test (18)", "test", map[string]string{"node": "18"}
	other.Name, other.MatrixName, other.Matrix = "test (20)", "test", map[string]string{"node": "20"}
	a := playRun(t, append(jobs, other))
	a.rule(`{"name":"test","labels":["Matrix.node=1*","workflow=CI","workflow=ci.yml","workflow=.github/workflows/ci.yml","repo=acme/api","event=push","branch=main","attempt=1","ubuntu-latest"],"start_after":3,"run_for":10,"outcome":{"conclusion":"success"}}`)
	a.rule(`{"name":"test (20)","start_after":1,"run_for":30,"outcome":{"conclusion":"success","artifacts":[{"name":"junit-*","files":{"junit.xml":"<x/>"}}]}}`)
	a.rule(`{"name":"lint","run_for":5,"outcome":{"conclusion":"failure","log":"2 issues\n"}}`)
	a.rule(`{"labels":["arm"],"runner":"arm-7","run_for":8,"outcome":{"conclusion":"success"}}`)
	a.rule(`{"run_for":1,"outcome":{"conclusion":"success"}}`)
	a.wait(time.Hour)
	a.tells("the rules",
		"0 lint in_progress on GitHub Actions N", "0 pack in_progress on arm-7",
		"1 test (20) in_progress on GitHub Actions N", "3 test (18) in_progress on GitHub Actions N",
		`5 lint failure log "2 issues\n"`, "8 pack success", "13 test (18) success", "31 test (20) success leaves junit-test (20)",
		"31 tell in_progress on GitHub Actions N", "32 tell success",
	)
	a.want("at the end", "completed failure: test (18)=success lint=failure pack=success test (20)=success deploy=skipped tell=success")
	if left := a.left(); len(left) != 0 {
		t.Errorf("left: %+v", left)
	}
}

const stepped = `{"run_for":100,"outcome":{"conclusion":%q,"steps":[
	{"name":"Set up","run_for":10,"log":"ready\n"},
	{"name":"Test"%s,"log":"ok\n"},
	{"name":"Lint","run_for":20,"log":"fine\n"},
	{"name":"Upload","run_for":5,"always":true,"log":"sent\n"}]}}`

// TestRuleSteps: a job's time is shared out among its steps. Those after one that failed, or
// that was stopped, are skipped, but for those that always run.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-cancellation
func TestRuleSteps(t *testing.T) {
	t.Parallel()
	const canceled = `"##[error]The operation was canceled.\n"`
	passes, fails := fmt.Sprintf(stepped, "success", ""), fmt.Sprintf(stepped, "failure", `,"conclusion":"failure"`)
	const begins = "0 a in_progress on GitHub Actions N | Set up in_progress | Test queued | Lint queued | Upload queued"
	for name, c := range map[string]struct {
		rule    string
		minutes int
		cancel  int // when, or 0
		want    string
	}{
		"it passes":              {passes, 0, 0, `100 a success | Set up success 0-10 "ready\n" | Test success 10-75 "ok\n" | Lint success 75-95 "fine\n" | Upload success 95-100 "sent\n"`},
		"it fails":               {fails, 0, 0, `100 a failure | Set up success 0-10 "ready\n" | Test failure 10-95 "ok\n" | Lint skipped 95-95 | Upload success 95-100 "sent\n"`},
		"cancelled in a step":    {passes, 0, 30, `35 a cancelled | Set up success 0-10 "ready\n" | Test cancelled 10-30 ` + canceled + ` | Lint skipped 30-30 | Upload success 30-35 "sent\n"`},
		"cancelled between two":  {passes, 0, 75, `80 a cancelled | Set up success 0-10 "ready\n" | Test success 10-75 "ok\n" | Lint cancelled 75-75 ` + canceled + ` | Upload success 75-80 "sent\n"`},
		"cancelled in the last":  {passes, 0, 97, `100 a cancelled | Set up success 0-10 "ready\n" | Test success 10-75 "ok\n" | Lint success 75-95 "fine\n" | Upload success 95-100 "sent\n"`},
		"out of time":            {passes, 1, 0, `60 a cancelled | Set up success 0-10 "ready\n" | Test cancelled 10-60 ` + canceled + ` | Lint skipped 60-60 | Upload skipped 60-60`},
		"cancelled, out of time": {passes, 1, 58, `60 a cancelled | Set up success 0-10 "ready\n" | Test cancelled 10-58 ` + canceled + ` | Lint skipped 58-58 | Upload cancelled 58-60 ` + canceled},
		"as long as it may":      {strings.Replace(passes, `"run_for":100`, `"run_for":60`, 1), 1, 0, `60 a success | Set up success 0-10 "ready\n" | Test success 10-35 "ok\n" | Lint success 35-55 "fine\n" | Upload success 55-60 "sent\n"`},
		"the five minutes": {strings.Replace(strings.Replace(passes, `"run_for":100`, `"run_for":1000`, 1), `"run_for":5`, `"run_for":400`, 1), 0, 20,
			`320 a cancelled | Set up success 0-10 "ready\n" | Test cancelled 10-20 ` + canceled + ` | Lint skipped 20-20 | Upload cancelled 20-320 ` + canceled},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			jobs := plan("a")
			jobs[0].TimeoutMinutes = c.minutes
			a := playRun(t, jobs)
			a.rule(c.rule)
			if c.cancel > 0 {
				a.wait(time.Duration(c.cancel) * time.Second)
				a.cancel(false)
			}
			a.wait(time.Hour)
			a.tells("it", begins, c.want)
		})
	}
}

// TestRulesAndStops: what of a run a rule has as it is stopped. A job that no rule would end
// has the time GitHub gives it, one that a stop doesn't reach goes on, and what is forced ends
// without a word of its runner.
func TestRulesAndStops(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("lost", "last: ?always", "queued", "whole", "waits: whole"))
	a.rule(`{"name":"lost"}`)
	a.rule(`{"name":"queued","start_after":600,"run_for":1,"outcome":{"conclusion":"success"}}`)
	a.rule(`{"name":"last","run_for":50,"outcome":{"conclusion":"success"}}`)
	a.rule(`{"run_for":50,"outcome":{"conclusion":"success","log":"all of it\n","outputs":{"y":"1"},"artifacts":[{"name":"a","files":{"a":"b"}}]}}`)
	a.wait(10 * time.Second)
	a.cancel(false)
	a.wait(time.Hour)
	a.tells("asked to stop",
		"0 lost in_progress on GitHub Actions N", "0 last in_progress on GitHub Actions N", "0 whole in_progress on GitHub Actions N",
		"10 queued cancelled", `10 whole cancelled log "##[error]The operation was canceled.\n"`,
		"50 last success", "310 lost cancelled",
	)
	a.want("at the end", "completed cancelled: lost=cancelled last=success queued=cancelled whole=cancelled waits=cancelled")

	a = playRun(t, plan("a: ?always", "b: a ?always"))
	a.rule(`{"run_for":50,"outcome":{"conclusion":"success","log":"all of it\n"}}`)
	a.wait(10 * time.Second)
	a.cancel(true)
	a.wait(time.Hour)
	a.tells("forced", "0 a in_progress on GitHub Actions N", "10 a cancelled")

	jobs := plan("m", "after: m ?always")
	other := jobs[0]
	jobs[0].Name, jobs[0].MatrixName = "m (1)", "m"
	other.Name, other.MatrixName = "m (2)", "m"
	a = playRun(t, append(jobs, other))
	a.rule(`{"name":"m (1)","run_for":5,"outcome":{"conclusion":"failure"}}`)
	a.rule(`{"run_for":50,"outcome":{"conclusion":"success"}}`)
	a.wait(time.Hour)
	a.tells("a matrix that fails fast",
		"0 m (1) in_progress on GitHub Actions N", "0 m (2) in_progress on GitHub Actions N", "5 m (1) failure", "5 m (2) cancelled",
		"5 after in_progress on GitHub Actions N", "55 after success")
}

// TestRulesThatWait: a job isn't a rule's before its turn: max_parallel lets one of a matrix at
// a time, and a group one run. The seconds count from then.
func TestRulesThatWait(t *testing.T) {
	t.Parallel()
	jobs := plan("m", "m", "m")
	for i, name := range []string{"m (1)", "m (2)", "m (3)"} {
		jobs[i].Name, jobs[i].MatrixName, jobs[i].MaxParallel = name, "m", 1
	}
	a := playRun(t, jobs)
	a.rule(`{"start_after":1,"run_for":10,"outcome":{"conclusion":"success"}}`)
	a.wait(time.Hour)
	a.tells("one at a time",
		"1 m (1) in_progress on GitHub Actions N", "11 m (1) success", "12 m (2) in_progress on GitHub Actions N", "22 m (2) success",
		"23 m (3) in_progress on GitHub Actions N", "33 m (3) success")
}

// TestRulesAndReruns: a job run again is another job, and its attempt a label. One that isn't
// run again is no runner's.
func TestRulesAndReruns(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("test", "lint", "ship: test"))
	a.rule(`{"name":"test","labels":["attempt=1"],"run_for":5,"outcome":{"conclusion":"failure"}}`)
	a.rule(`{"name":"test","labels":["attempt=2"],"run_for":5,"outcome":{"conclusion":"timed_out"}}`)
	a.rule(`{"run_for":5,"outcome":{"conclusion":"success"}}`)
	for range 2 {
		a.wait(time.Minute)
		a.do("alice", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: a.suite + 1, Failed: true})
	}
	a.wait(time.Minute)
	on := " in_progress on GitHub Actions N"
	a.tells("twice again",
		"0 test"+on, "0 lint"+on, "5 test failure", "5 lint success",
		"60 test"+on, "65 test timed_out", "120 test"+on, "125 test success", "125 ship"+on, "130 ship success")
	fired := make([]int64, 0, 3)
	a.asks(func(db projection.DB) {
		for _, r := range runners.Rules[prdomain.JobOutcome](db) {
			fired = append(fired, r.Fired)
		}
	})
	if !slices.Equal(fired, []int64{1, 1, 3}) {
		t.Errorf("the rules took %v", fired)
	}
}

// TestRulesHeldUp: a rule's end that GitHub wouldn't have fails its job with the reason in its
// log. If it can't fail either it is said why, and the clock ends it as it would one that
// nobody reports on. A repository's rules wait while it is archived, and go with it.
func TestRulesHeldUp(t *testing.T) {
	t.Parallel()
	const on = " in_progress on GitHub Actions N"
	jobs := plan("a", "b")
	a := playRun(t, jobs)
	a.rule(`{"run_for":5,"outcome":{"conclusion":"success","log":"ok\n","artifacts":[{"name":"report","files":{"a":"b"}}]}}`)
	a.wait(time.Hour)
	got := a.ran()
	if len(got) != 4 || got[2] != `5 a success log "ok\n" leaves report` ||
		!strings.HasPrefix(got[3], `5 b failure log "ok\n##[error]The runner rule's job couldn't end as the rule says: `) || !strings.Contains(got[3], `has one called \"report\"`) {
		t.Errorf("a name that is taken: %q", got)
	}
	a = playRun(t, plan("a", "b"))
	a.rule(`{"run_for":5,"outcome":{"conclusion":"success","steps":[{"name":"One","log":""},{"name":"Two","log":"x\n"}],"artifacts":[{"name":"report","files":{"a":"b"}}]}}`)
	a.wait(time.Hour)
	if got := a.ran(); len(got) < 4 || !strings.Contains(got[3], `| One success 0-2 "" | Two failure 2-5 "x\n##[error]The runner`) {
		t.Errorf("a name that is taken, by steps: %q", got)
	}

	jobs = plan("a", "m: a", "m: a", "last: a ?always")
	jobs[1].Name, jobs[2].Name = "m (1)", "m (2)" // and no matrix_name
	a = playRun(t, jobs)
	a.rule(`{"name":"a","run_for":5,"outcome":{"conclusion":"failure"}}`)
	a.wait(time.Hour)
	if held := a.held(); !strings.Contains(held["a"], `skipping the matrix "m"`) || len(held) != 1 {
		t.Errorf("held: %q", held)
	}
	a.wait(5 * time.Hour)
	a.tells("a matrix that can't be skipped", "0 a"+on, "21600 a cancelled")

	a = playRun(t, plan("a", "b: a"))
	a.rule(`{"start_after":5,"run_for":5,"outcome":{"conclusion":"success"}}`)
	a.wait(7 * time.Second)
	a.do("alice", orgdomain.RepoArchived{Repo: "acme/api"})
	a.wait(time.Minute)
	if held := a.held(); !strings.Contains(held["a"], "acme/api is archived") {
		t.Errorf("held: %q", held)
	}
	a.do("alice", orgdomain.RepoUnarchived{Repo: "acme/api"})
	a.wait(7 * time.Second)
	a.tells("archived meanwhile", "5 a"+on, "67 a success", "72 b"+on)
	a.do("alice", orgdomain.RepoDeleted{Repo: "acme/api"})
	if left := a.left(); len(left) != 0 {
		t.Errorf("of a deleted repository: %+v", left)
	}
	a.wait(time.Hour)
}

// TestRulesAreRefused: what no job can come to is refused with the rule.
func TestRulesAreRefused(t *testing.T) {
	t.Parallel()
	a := playRun(t, plan("a"))
	for outcome, want := range map[string]string{
		`{}`:                       "say its conclusion",
		`{"conclusion":"skipped"}`: `no runner ends a job as "skipped"`,
		`{"conclusion":"neutral"}`: `no runner ends a job as "neutral"`,
		`{"conclusion":"success","steps":[{"name":""}]}`:                                                                                     "step 1 needs a name",
		`{"conclusion":"success","steps":[{"name":"a","conclusion":"neutral"}]}`:                                                             `ends as "neutral"`,
		`{"conclusion":"success","steps":[{"name":"a","run_for":-1}]}`:                                                                       "runs for -1 seconds",
		`{"conclusion":"success","steps":[{"name":"a","run_for":6},{"name":"b","run_for":5}]}`:                                               "its steps take 1 seconds more",
		`{"conclusion":"failure","steps":[{"name":"a"}]}`:                                                                                    "none of its steps does",
		`{"conclusion":"success","log":"a","steps":[{"name":"a","log":"b"}]}`:                                                                "told whole and by its steps",
		`{"conclusion":"success","steps":[{"name":"a","log":"b"},{"name":"b"}]}`:                                                             `step 2, \"b\", has none`,
		`{"conclusion":"success","log":{"digest":"sha256:` + strings.Repeat("a", 64) + `","size":70000}}`:                                    "/_twin/blobs/",
		`{"conclusion":"success","outputs":{"a":"1","A":"2"}}`:                                                                               "differ only in their case",
		`{"conclusion":"success","output":{"title":"a"}}`:                                                                                    "needs a summary",
		`{"conclusion":"success","output":{"summary":"","annotations":[{"path":"a","start_line":1,"end_line":1,"annotation_level":"bad"}]}}`: "annotation",
		`{"conclusion":"success","artifacts":[{"name":"a/b","files":{"a":"b"}}]}`:                                                            "a character that no name has",
		`{"conclusion":"success","artifacts":[{"name":"a","files":{"a":"b"}},{"name":"a","files":{"a":"b"}}]}`:                               `one called \"a\"`,
	} {
		p := ruleOf(t, `{"run_for":10,"outcome":`+outcome+`}`)
		_, err := a.Append(eventlog.Draft{Actor: eventlog.HarnessActor, Payload: p})
		if said := fmt.Sprintf("%q", fmt.Sprint(err)); err == nil || !strings.Contains(said, strings.ReplaceAll(want, `"`, `\"`)) && !strings.Contains(said, want) {
			t.Errorf("%s: %v, want %q", outcome, err, want)
		}
	}
	if _, err := a.Append(eventlog.Draft{Actor: "alice", Payload: ruleOf(t, `{}`)}); !errors.Is(err, eventlog.ErrNotAllowed) {
		t.Errorf("a person's rule: %v", err)
	}
}
