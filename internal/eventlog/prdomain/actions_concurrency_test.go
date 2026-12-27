package prdomain_test

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Concurrency of workflow runs and jobs (card 332, docs/actions.md#concurrency). Documented,
// where a rule isn't said to be believed:
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#concurrency
// https://docs.github.com/en/pull-requests/reference/status-checks#check-statuses-and-conclusions

// runsLog plays several workflow runs of a repository on a manual clock, each by a letter.
type runsLog struct {
	*actionsLog

	plans map[string]runPlan
	sha   string
	suits map[string]int64 // the check suite of each that was requested
}

type runPlan struct {
	group *prdomain.Concurrency
	jobs  prdomain.Plan
}

func playRuns(t *testing.T, plans map[string]runPlan) *runsLog {
	t.Helper()
	a := playRun(t, plan("gone"))
	a.cancel(true) // the run that every such log has, out of the way
	return &runsLog{actionsLog: a, plans: plans, sha: a.domain.CheckSuites("acme/api")[a.suite].HeadSHA, suits: map[string]int64{}}
}

// group reads "name", "name cancel" and "name max".
func group(text string) *prdomain.Concurrency {
	name, how, _ := strings.Cut(text, " ")
	switch how {
	case "cancel":
		return &prdomain.Concurrency{Group: name, CancelInProgress: true}
	case "max":
		return &prdomain.Concurrency{Group: name, Queue: prdomain.QueueMax}
	}
	return &prdomain.Concurrency{Group: name}
}

func (l *runsLog) run(name string) *actionsLog {
	a := *l.actionsLog
	a.suite = l.suits[name]
	return &a
}

// step does what a line says: "request A", "start A.build", "success A.build", "cancel A",
// "force A", "rerun A", "failed A", "again A.build", "delete A", or "wait 5m".
func (l *runsLog) step(line string) {
	l.t.Helper()
	what, of, _ := strings.Cut(line, " ")
	name, job, _ := strings.Cut(of, ".")
	run := l.run(name)
	switch what {
	case "request":
		p := actionsRun(l.sha, 0)
		p.Title, p.Concurrency, p.Jobs = name, l.plans[name].group, l.plans[name].jobs
		seq := int64(len(l.Events()) + 1)
		l.do("alice", p)
		l.suits[name] = ids.Child(seq, 1)
	case "start":
		run.report(job, "in_progress")
	case "cancel", "force":
		run.cancel(what == "force")
	case "rerun", "failed":
		l.do("bob", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: run.suite + 1, Failed: what == "failed"})
	case "again":
		id, _ := l.domain.WorkflowJob("acme/api", run.suite, job)
		l.do("bob", prdomain.WorkflowRunRerequested{Repo: "acme/api", Run: run.suite + 1, Job: id})
	case "delete":
		l.do("alice", prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: run.suite + 1})
	case "wait":
		d, err := time.ParseDuration(of)
		if err != nil {
			l.t.Fatal(err)
		}
		l.wait(d)
	default:
		if s := l.domain.CheckSuites("acme/api")[run.suite]; s.Jobs[slices.IndexFunc(s.Plan, func(j prdomain.PlannedJob) bool { return j.Name == job })+1].Status == prdomain.CheckQueued {
			run.report(job, "in_progress")
		}
		run.report(job, what)
	}
}

// states are the runs that were requested, each with the jobs of its latest attempt in the
// plan's order: "A in_progress: build in_progress, test pending".
func (l *runsLog) states() string {
	var out []string
	suites := l.domain.CheckSuites("acme/api")
	for _, name := range slices.Sorted(maps.Keys(l.suits)) {
		s, ok := suites[l.suits[name]]
		if !ok {
			continue // deleted
		}
		status, conclusion := s.Plan.State(s.Jobs, s.Stop, s.Waits)
		var jobs []string
		for i, j := range s.Plan {
			if run, ok := s.Jobs[i+1]; ok {
				jobs = append(jobs, j.Name+" "+cmp.Or(string(run.Conclusion), string(run.Status)))
			}
		}
		line := name + " " + cmp.Or(string(conclusion), string(status))
		if len(jobs) > 0 {
			line += ": " + strings.Join(jobs, ", ")
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// checkGroups holds the domain to what is so of any group at any moment: one that something
// waits in is held, no more than one is let of what is in it, and nothing over is in it.
func (l *runsLog) checkGroups(after string) {
	l.t.Helper()
	suites := l.domain.CheckSuites("acme/api")
	let := map[string][]string{} // by group, the runs and jobs of it that go on
	for id, s := range suites {
		status, _ := s.Plan.State(s.Jobs, s.Stop, s.Waits)
		if c := configured(l.plans, l.suits, id); c != nil && status != prdomain.CheckCompleted && !s.Waits {
			let[strings.ToLower(c.Group)] = append(let[strings.ToLower(c.Group)], fmt.Sprint("run ", id))
		}
		for place, run := range s.Jobs {
			if c := s.Plan[place-1].Concurrency; c != nil && (run.Status == prdomain.CheckQueued || run.Status == prdomain.CheckInProgress) {
				let[strings.ToLower(c.Group)] = append(let[strings.ToLower(c.Group)], fmt.Sprint("job ", place, " of ", id))
			}
			if s.Waits && run.Status != prdomain.CheckPending && run.Status != prdomain.CheckCompleted {
				l.t.Fatalf("after %s: job %d of %d is %s, and its run waits", after, place, id, run.Status)
			}
		}
	}
	groups := l.domain.ConcurrencyGroups("acme/api")
	for name, going := range let {
		if len(going) != 1 || len(groups[name]) == 0 {
			l.t.Fatalf("after %s: in the group %q go on %q, and there are %v", after, name, going, groups[name])
		}
	}
	for name, members := range groups {
		if len(let[name]) == 0 || len(members) > prdomain.MaxPendingInGroup+1 {
			l.t.Fatalf("after %s: of the group %q %v is let", after, name, members)
		}
	}
}

func configured(plans map[string]runPlan, suits map[string]int64, suite int64) *prdomain.Concurrency {
	for name, id := range suits {
		if id == suite {
			return plans[name].group
		}
	}
	return nil
}

func inGroup(j prdomain.PlannedJob, text string) prdomain.PlannedJob {
	j.Concurrency = group(text)
	return j
}

func atOnce(n int, jobs ...prdomain.PlannedJob) prdomain.Plan {
	for i := range jobs {
		jobs[i].MaxParallel = n
	}
	return jobs
}

// TestConcurrency plays runs beside each other, and says how each stands after every step.
func TestConcurrency(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	one := func(text string) runPlan { return runPlan{group(text), plan("a")} }
	type steps []string // a step, then the states after it
	for name, tt := range map[string]struct {
		plans map[string]runPlan
		steps steps
	}{
		"one runs and one waits, and a third takes its place": {
			map[string]runPlan{"A": {group("g"), plan("a", "b: a")}, "B": {group("G"), plan("a", "b: a", "c: ?always")}, "C": one("g")},
			steps{
				"request A", "A queued: a queued",
				"start A.a", "A in_progress: a in_progress",
				"request B", "A in_progress: a in_progress\nB pending: a pending, c pending",
				"request C", "A in_progress: a in_progress\nB cancelled: a cancelled, b cancelled, c cancelled\nC pending: a pending",
				"success A.a", "A queued: a success, b queued\nB cancelled: a cancelled, b cancelled, c cancelled\nC pending: a pending",
				"failure A.b", "A failure: a success, b failure\nB cancelled: a cancelled, b cancelled, c cancelled\nC queued: a queued",
				"success C.a", "A failure: a success, b failure\nB cancelled: a cancelled, b cancelled, c cancelled\nC success: a success",
			},
		},
		"the newest ends the one that runs, which has five minutes": {
			map[string]runPlan{"A": one("g cancel"), "B": one("g cancel"), "C": one("g cancel")},
			steps{
				"request A", "A queued: a queued",
				"start A.a", "A in_progress: a in_progress",
				"request B", "A in_progress: a in_progress\nB pending: a pending",
				"wait 4m", "A in_progress: a in_progress\nB pending: a pending",
				"request C", "A in_progress: a in_progress\nB cancelled: a cancelled\nC pending: a pending",
				"wait 59s", "A in_progress: a in_progress\nB cancelled: a cancelled\nC pending: a pending",
				"wait 1s", "A cancelled: a cancelled\nB cancelled: a cancelled\nC queued: a queued",
			},
		},
		"one that no runner has ends at once, and one that runs always() goes on": {
			map[string]runPlan{"A": one("g"), "B": {group("g cancel"), plan("a", "b: ?always")}, "C": one("g cancel")},
			steps{
				"request A", "A queued: a queued",
				"request B", "A cancelled: a cancelled\nB queued: a queued, b queued",
				"request C", "A cancelled: a cancelled\nB queued: a cancelled, b queued\nC pending: a pending",
				"start B.b", "A cancelled: a cancelled\nB in_progress: a cancelled, b in_progress\nC pending: a pending",
				"success B.b", "A cancelled: a cancelled\nB cancelled: a cancelled, b success\nC queued: a queued",
			},
		},
		"a queue without an end": {
			map[string]runPlan{"A": one("g max"), "B": one("g max"), "C": one("g max"), "D": one("g")},
			steps{
				"request A", "A queued: a queued",
				"request B", "A queued: a queued\nB pending: a pending",
				"request C", "A queued: a queued\nB pending: a pending\nC pending: a pending",
				"success A.a", "", // refused: no runner was named
				"start A.a", "A in_progress: a in_progress\nB pending: a pending\nC pending: a pending",
				"success A.a", "A success: a success\nB queued: a queued\nC pending: a pending",
				"request D", "A success: a success\nB queued: a queued\nC cancelled: a cancelled\nD pending: a pending",
			},
		},
		"cancelling one that waits, and forcing one that runs": {
			map[string]runPlan{"A": {group("g"), plan("a", "z: ?always")}, "B": {group("g"), plan("a: ?always")}, "C": one("g")},
			steps{
				"request A", "A queued: a queued, z queued",
				"request B", "A queued: a queued, z queued\nB pending: a pending",
				"cancel B", "A queued: a queued, z queued\nB cancelled: a cancelled",
				"request C", "A queued: a queued, z queued\nB cancelled: a cancelled\nC pending: a pending",
				"force A", "A cancelled: a cancelled, z cancelled\nB cancelled: a cancelled\nC queued: a queued",
			},
		},
		"run again into a group that is taken": {
			map[string]runPlan{"A": {group("g"), plan("a", "b")}, "B": one("g"), "C": one("g")},
			steps{
				"request A", "A queued: a queued, b queued",
				"start A.a", "A queued: a in_progress, b queued",
				"start A.b", "A in_progress: a in_progress, b in_progress",
				"success A.a", "A in_progress: a success, b in_progress",
				"failure A.b", "A failure: a success, b failure",
				"request B", "A failure: a success, b failure\nB queued: a queued",
				"request C", "A failure: a success, b failure\nB queued: a queued\nC pending: a pending",
				"failed A", "A pending: a success, b pending\nB queued: a queued\nC cancelled: a cancelled",
				"cancel B", "A queued: a success, b queued\nB cancelled: a cancelled\nC cancelled: a cancelled",
				"cancel A", "A cancelled: a success, b cancelled\nB cancelled: a cancelled\nC cancelled: a cancelled",
			},
		},
		"jobs of two runs, and a run, in one group": {
			map[string]runPlan{
				"A": {nil, prdomain.Plan{job("a"), inGroup(job("deploy: a"), "prod")}},
				"B": {nil, prdomain.Plan{inGroup(job("deploy"), "Prod"), job("z")}},
				"C": one("prod"), "D": {nil, prdomain.Plan{inGroup(job("deploy"), "prod cancel")}},
			},
			steps{
				"request A", "A queued: a queued",
				"start A.a", "A in_progress: a in_progress",
				"request B", "A in_progress: a in_progress\nB queued: deploy queued, z queued",
				"success A.a", "A pending: a success, deploy pending\nB queued: deploy queued, z queued",
				"request C", "A cancelled: a success, deploy cancelled\nB queued: deploy queued, z queued\nC pending: a pending",
				"start B.deploy", "A cancelled: a success, deploy cancelled\nB queued: deploy in_progress, z queued\nC pending: a pending",
				"success B.deploy", "A cancelled: a success, deploy cancelled\nB queued: deploy success, z queued\nC queued: a queued",
				"start C.a", "A cancelled: a success, deploy cancelled\nB queued: deploy success, z queued\nC in_progress: a in_progress",
				"request D", "A cancelled: a success, deploy cancelled\nB queued: deploy success, z queued\nC in_progress: a in_progress\nD pending: deploy pending",
				"cancelled C.a", "A cancelled: a success, deploy cancelled\nB queued: deploy success, z queued\nC cancelled: a cancelled\nD queued: deploy queued",
			},
		},
		"a job that ends another run's": {
			map[string]runPlan{
				"A": {nil, prdomain.Plan{inGroup(job("deploy: ?always"), "prod"), job("after: deploy")}},
				"B": {nil, prdomain.Plan{inGroup(job("deploy"), "prod cancel")}},
			},
			steps{
				"request A", "A queued: deploy queued",
				"start A.deploy", "A in_progress: deploy in_progress",
				"request B", "A in_progress: deploy in_progress\nB pending: deploy pending",
				"wait 5m", "A cancelled: deploy cancelled, after skipped\nB queued: deploy queued",
			},
		},
		"a matrix in one group": {
			map[string]runPlan{"A": {nil, prdomain.Plan{inGroup(job("m/1"), "g"), inGroup(job("m/2"), "g"), inGroup(job("m/3"), "g"), job("z: m")}}},
			steps{
				"request A", "A queued: m/1 queued, m/2 cancelled, m/3 pending",
				"start A.m/1", "A in_progress: m/1 in_progress, m/2 cancelled, m/3 pending",
				"success A.m/1", "A queued: m/1 success, m/2 cancelled, m/3 queued",
				"start A.m/3", "A in_progress: m/1 success, m/2 cancelled, m/3 in_progress",
				"success A.m/3", "A cancelled: m/1 success, m/2 cancelled, m/3 success, z skipped",
			},
		},
		"a matrix in one group, one at a time": {
			map[string]runPlan{"A": {nil, atOnce(1, inGroup(job("m/1"), "g"), inGroup(job("m/2"), "g"), inGroup(job("m/3"), "g"))}},
			steps{
				"request A", "A queued: m/1 queued, m/2 pending, m/3 pending",
				"start A.m/1", "A in_progress: m/1 in_progress, m/2 pending, m/3 pending",
				"success A.m/1", "A queued: m/1 success, m/2 queued, m/3 pending",
				"start A.m/2", "A in_progress: m/1 success, m/2 in_progress, m/3 pending",
				"failure A.m/2", "A failure: m/1 success, m/2 failure, m/3 cancelled",
				"failed A", "A queued: m/1 success, m/2 queued, m/3 pending",
			},
		},
		"two at a time": {
			map[string]runPlan{"A": {nil, atOnce(2, job("m/1"), job("m/2"), job("m/3"), job("m/4"))}},
			steps{
				"request A", "A queued: m/1 queued, m/2 queued, m/3 pending, m/4 pending",
				"start A.m/2", "A queued: m/1 queued, m/2 in_progress, m/3 pending, m/4 pending",
				"success A.m/2", "A queued: m/1 queued, m/2 success, m/3 queued, m/4 pending",
				"cancel A", "A cancelled: m/1 cancelled, m/2 success, m/3 cancelled, m/4 cancelled",
			},
		},
		"a job in the group its own run holds": { // believed (A62)
			map[string]runPlan{"A": {group("g"), prdomain.Plan{job("a"), inGroup(job("deploy: a"), "G"), job("z")}}},
			steps{
				"request A", "A queued: a queued, z queued",
				"start A.a", "A queued: a in_progress, z queued",
				"success A.a", "A queued: a success, deploy cancelled, z queued",
				"start A.z", "A in_progress: a success, deploy cancelled, z in_progress",
				"success A.z", "A cancelled: a success, deploy cancelled, z success",
			},
		},
		"and one that ends what runs": {
			map[string]runPlan{"A": {group("g"), prdomain.Plan{job("a"), inGroup(job("deploy: a"), "g cancel"), job("z")}}},
			steps{
				"request A", "A queued: a queued, z queued",
				"start A.a", "A queued: a in_progress, z queued",
				"start A.z", "A in_progress: a in_progress, z in_progress",
				"success A.a", "A in_progress: a success, deploy cancelled, z in_progress",
				"wait 5m", "A cancelled: a success, deploy cancelled, z cancelled",
			},
		},
		"a run that waits, with a group of its job's": {
			map[string]runPlan{
				"A": one("g"), "B": {group("g"), prdomain.Plan{inGroup(job("deploy"), "prod")}},
				"C": {nil, prdomain.Plan{inGroup(job("deploy"), "prod")}}, "D": {nil, prdomain.Plan{inGroup(job("deploy"), "prod")}},
			},
			steps{
				"request A", "A queued: a queued",
				"request B", "A queued: a queued\nB pending: deploy pending",
				"request C", "A queued: a queued\nB pending: deploy pending\nC queued: deploy queued", // B's isn't in prod yet
				"request D", "A queued: a queued\nB pending: deploy pending\nC queued: deploy queued\nD pending: deploy pending",
				"cancel A", "A cancelled: a cancelled\nB pending: deploy pending\nC queued: deploy queued\nD cancelled: deploy cancelled",
				"cancel C", "A cancelled: a cancelled\nB queued: deploy queued\nC cancelled: deploy cancelled\nD cancelled: deploy cancelled",
			},
		},
		"what is skipped waits for the run's turn": {
			map[string]runPlan{"A": one("g"), "B": {group("g"), plan("a: ?never", "b: a")}},
			steps{
				"request A", "A queued: a queued",
				"request B", "A queued: a queued\nB pending",
				"cancel A", "A cancelled: a cancelled\nB skipped: a skipped, b skipped",
			},
		},
		"no time is up in a group but the run's": {
			map[string]runPlan{"A": {group("g"), prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"self-hosted"}, TimeoutMinutes: 6000}}}, "B": {group("g"), prdomain.Plan{{Key: "a", Name: "a", Labels: []string{"self-hosted"}}}}},
			steps{
				"request A", "A queued: a queued",
				"start A.a", "A in_progress: a in_progress",
				"request B", "A in_progress: a in_progress\nB pending: a pending",
				"wait 99h", "A in_progress: a in_progress\nB pending: a pending",
				"wait 1h", "A cancelled: a cancelled\nB queued: a queued",
				"wait 23h59m", "A cancelled: a cancelled\nB queued: a queued",
				"wait 1m", "A cancelled: a cancelled\nB cancelled: a cancelled",
			},
		},
		"35 days, waiting": {
			map[string]runPlan{"A": {group("g"), plan("a")}, "B": one("g")},
			steps{
				"request A", "A queued: a queued",
				"wait 1h", "A queued: a queued",
				"request B", "A queued: a queued\nB pending: a pending",
				"delete A", "", // refused: it goes on
				"wait 839h", "A cancelled: a cancelled\nB queued: a queued",
				"wait 1h", "A cancelled: a cancelled\nB cancelled: a cancelled",
			},
		},
		"deleted after two weeks": {
			map[string]runPlan{"A": {group("g"), prdomain.Plan{inGroup(job("a"), "h")}}, "B": one("g"), "C": {nil, prdomain.Plan{inGroup(job("a"), "h")}}},
			steps{
				"request A", "A queued: a queued",
				"request B", "A queued: a queued\nB pending: a pending",
				"request C", "A queued: a queued\nB pending: a pending\nC pending: a pending",
				"wait 337h", "A queued: a queued\nB pending: a pending\nC pending: a pending",
				"delete A", "B queued: a queued\nC queued: a queued",
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l := playRuns(t, tt.plans)
			for i := 0; i < len(tt.steps); i += 2 {
				step, want := tt.steps[i], tt.steps[i+1]
				if want == "" {
					before := len(l.Events())
					if err := l.refused(step); err == nil || len(l.Events()) != before {
						t.Fatalf("%s is taken", step)
					}
					continue
				}
				l.step(step)
				if got := l.states(); got != want {
					t.Fatalf("after %s:\n%s\nwant\n%s", step, got, want)
				}
				l.checkGroups(step)
			}
			l.checkReload()
		})
	}
}

// refused is why the domain refuses a report on a job without a runner, or a deletion.
func (l *runsLog) refused(step string) error {
	what, of, _ := strings.Cut(step, " ")
	name, job, _ := strings.Cut(of, ".")
	if what == "delete" {
		_, err := l.Append(eventlog.Draft{Actor: "alice", Payload: prdomain.WorkflowRunDeleted{Repo: "acme/api", Run: l.suits[name] + 1}})
		return err //nolint:wrapcheck // the refusal, for the test to read
	}
	id, _ := l.domain.WorkflowJob("acme/api", l.suits[name], job)
	_, err := l.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{Repo: "acme/api", Run: id, Conclusion: prdomain.CheckConclusion(what)}})
	return err //nolint:wrapcheck // the refusal, for the test to read
}

// TestQueueIsFull: with `queue: max` a hundred wait, and what comes then is cancelled itself.
func TestQueueIsFull(t *testing.T) {
	t.Parallel()
	plans := map[string]runPlan{}
	for i := range prdomain.MaxPendingInGroup + 3 {
		plans[fmt.Sprintf("%03d", i)] = runPlan{group("g max"), plan("a")}
	}
	l := playRuns(t, plans)
	for _, name := range slices.Sorted(maps.Keys(plans)) {
		l.step("request " + name)
	}
	states := strings.Split(l.states(), "\n")
	if states[0] != "000 queued: a queued" || states[1] != "001 pending: a pending" || states[100] != "100 pending: a pending" || states[101] != "101 cancelled: a cancelled" || states[102] != "102 cancelled: a cancelled" {
		t.Errorf("%q", states)
	}
	l.step("cancel 000")
	l.checkGroups("one ended")
	if got := strings.Split(l.states(), "\n")[1]; got != "001 queued: a queued" {
		t.Error(got)
	}
	l.checkReload()
}

// TestConcurrencyEvents: what the twin makes of it, each an event of GitHub Actions' bot, right
// after its cause and at its time.
func TestConcurrencyEvents(t *testing.T) {
	t.Parallel()
	l := playRuns(t, map[string]runPlan{"A": {group("g"), plan("a")}, "B": {group("g"), plan("a")}, "C": {group("g cancel"), prdomain.Plan{inGroup(job("a"), "h")}}})
	for _, step := range []string{"request A", "start A.a", "request B"} {
		l.step(step)
	}
	from := len(l.Events())
	l.step("request C")
	l.step("success A.a")
	got := make([]string, 0, len(l.Events())-from)
	for _, ev := range l.Events()[from:] {
		line := ev.Actor + " " + string(ev.Type())
		switch p := ev.Payload.(type) {
		case prdomain.WorkflowRunCancelRequested:
			line += fmt.Sprintf(" of A %t, forced %t", p.Run-1 == l.suits["A"], p.Force)
		case prdomain.CheckRunCreated:
			line += " " + string(p.Status) + " " + p.Concurrency
		case prdomain.CheckRunUpdated:
			line += " " + cmp.Or(string(p.Status), string(p.Conclusion)) + " " + p.Concurrency
		}
		got = append(got, line)
	}
	bot := orgdomain.ActionsBot + " "
	want := []string{
		"alice workflow_run_requested",
		bot + "workflow_run_cancel_requested of A true, forced false", // A, whose runner is told
		bot + "workflow_run_cancel_requested of A false, forced false",
		bot + "check_run_updated cancelled ", // B
		bot + "check_run_created pending ",   // C
		bot + "check_run_updated success ",
		bot + "check_run_updated queued h", // C's turn, and its job's in h
	}
	if !slices.Equal(got, want) {
		t.Errorf("%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestConcurrencyRefused: what a plan can't say of a group, and what nobody but the twin
// says of a job that waits.
func TestConcurrencyRefused(t *testing.T) {
	t.Parallel()
	l := playRuns(t, map[string]runPlan{"A": {group("g"), plan("a")}, "B": {group("g"), plan("a")}})
	l.step("request A")
	l.step("request B")
	pending, _ := l.domain.WorkflowJob("acme/api", l.suits["B"], "a")
	queued, _ := l.domain.WorkflowJob("acme/api", l.suits["A"], "a")
	run := func(edit func(*prdomain.WorkflowRunRequested)) prdomain.WorkflowRunRequested {
		p := actionsRun(l.sha, 0)
		p.Jobs = plan("m/1", "m/2")
		edit(&p)
		return p
	}
	for name, tt := range map[string]struct {
		actor string
		p     eventlog.Payload
		want  error
	}{
		"a group without a name": {"alice", run(func(p *prdomain.WorkflowRunRequested) { p.Concurrency = &prdomain.Concurrency{Group: " "} }), eventlog.ErrInvalid},
		"a queue that isn't one": {"alice", run(func(p *prdomain.WorkflowRunRequested) {
			p.Concurrency = &prdomain.Concurrency{Group: "g", Queue: "all"}
		}), eventlog.ErrInvalid},
		"max, and cancels": {"alice", run(func(p *prdomain.WorkflowRunRequested) {
			p.Jobs[0].Concurrency = &prdomain.Concurrency{Group: "g", Queue: "max", CancelInProgress: true}
		}), eventlog.ErrInvalid},
		"a matrix of two parallels":     {"alice", run(func(p *prdomain.WorkflowRunRequested) { p.Jobs[0].MaxParallel = 1 }), eventlog.ErrInvalid},
		"fewer than none":               {"alice", run(func(p *prdomain.WorkflowRunRequested) { p.Jobs = atOnce(-1, p.Jobs...) }), eventlog.ErrInvalid},
		"a runner takes one that waits": {orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: pending, Status: start, Runner: &prdomain.JobRunner{ID: 1, Name: "r", GroupName: "g"}}, eventlog.ErrInvalid},
		"and ends it":                   {orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: pending, Conclusion: cancelled}, eventlog.ErrInvalid},
		"lets it":                       {orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: pending, Status: prdomain.CheckQueued}, eventlog.ErrInvalid},
		"holds a queued one":            {orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: queued, Status: prdomain.CheckPending}, eventlog.ErrInvalid},
		"puts one in a group":           {orgdomain.ActionsBot, prdomain.CheckRunUpdated{Repo: "acme/api", Run: queued, Concurrency: "g"}, eventlog.ErrInvalid},
		"stops a run":                   {orgdomain.ActionsBot, prdomain.WorkflowRunCancelRequested{Repo: "acme/api", Run: l.suits["A"] + 1}, eventlog.ErrInvalid},
		"an App's check that waits":     {"ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: l.sha, Name: "x", Status: prdomain.CheckPending}, prdomain.ErrCheckUnmodelled},
		"an App's check in a group":     {"ci[bot]", prdomain.CheckRunCreated{Repo: "acme/api", HeadSHA: l.sha, Name: "x", Concurrency: "g"}, eventlog.ErrInvalid},
	} {
		if _, err := l.Append(eventlog.Draft{Actor: tt.actor, Payload: tt.p}); !errors.Is(err, tt.want) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
}

// TestGroupsOfFiles: files whose runs share a group, by the page's examples, over pushes to two
// branches. None is missing.
func TestGroupsOfFiles(t *testing.T) {
	t.Parallel()
	grouped := func(group, cancel string) string {
		return "name: G\nconcurrency: {group: \"" + group + "\", cancel-in-progress: " + cancel + "}\n" + strings.TrimPrefix(workflowText("push"), "name: CI\n")
	}
	s := startWorld(t)
	s.api.Branch("main").Push(story.Commit("Add").
		File(".github/workflows/a.yml", grouped("${{ github.workflow }}-${{ github.ref }}", "\"${{ github.ref != 'refs/heads/main' }}\"")).
		File(".github/workflows/b.yml", grouped("${{ github.head_ref || github.run_id }}", "true")).
		File(".github/workflows/c.yml", grouped("g-${{ github.ref_name }}", "true")).
		File(".github/workflows/d.yml", grouped("G-main", "false")))
	s.want("all start", "a.yml push alice main: Add", "b.yml push alice main: Add", "c.yml push alice main: Add", "d.yml push alice main: Add")
	runs := func(want ...string) {
		t.Helper()
		var got []string
		suites := prDomain(t, s.World).CheckSuites("acme/api")
		for _, id := range slices.Sorted(maps.Keys(suites)) {
			if x := suites[id]; x.Workflow != "" {
				status, conclusion := x.Plan.State(x.Jobs, x.Stop, x.Waits)
				got = append(got, strings.TrimPrefix(x.Workflow, ".github/workflows/")[:1]+" "+cmp.Or(string(conclusion), string(status)))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	runs("a queued", "b queued", "c queued", "d pending") // d is in c's group
	s.api.Branch("next").From("main").Push(story.Commit("Next").File("x", "x"))
	runs("a queued", "b queued", "c queued", "d cancelled", "a queued", "b queued", "c queued", "d pending")
	s.api.Branch("next").Push(story.Commit("Next").File("x", "y"))
	runs("a queued", "b queued", "c queued", "d cancelled", "a cancelled", "b queued", "c cancelled", "d cancelled", "a queued", "b queued", "c queued", "d pending")
	s.api.Branch("main").Push(story.Commit("Main").File("z", "z"))
	runs("a queued", "b queued", "c cancelled", "d cancelled", "a cancelled", "b queued", "c cancelled", "d cancelled", "a queued", "b queued", "c queued", "d cancelled",
		"a pending", "b queued", "c cancelled", "d queued") // c's waits for c's to end as d's comes
	s.Check(t)
}

// TestPendingArtifacts: a job that waits for its turn has left nothing yet. One that is told to
// stop for a newer run may still leave its report, and a re-run that waits keeps what the attempt
// before it left, and may leave the same name once it runs.
func TestPendingArtifacts(t *testing.T) {
	t.Parallel()
	l := playRuns(t, map[string]runPlan{"A": {group("g cancel"), plan("a")}, "B": {group("g cancel"), plan("a")}})
	leave := func(run string) error {
		id, _ := l.domain.WorkflowJob("acme/api", l.suits[run], "a")
		_, err := l.Append(eventlog.Draft{Actor: orgdomain.ActionsBot, Payload: prdomain.CheckRunUpdated{
			Repo: "acme/api", Run: id, Artifacts: []prdomain.JobArtifact{{Name: "junit", Files: map[string]string{"junit.xml": "x"}}},
		}})
		return err //nolint:wrapcheck // the refusal, for the test to read
	}
	left := func(run string) int64 {
		id, _ := l.domain.WorkflowArtifact("acme/api", l.suits[run], "junit")
		return id
	}
	l.step("request A")
	l.step("start A.a")
	l.step("request B")
	wantErr(t, "one that waits", leave("B"), eventlog.ErrInvalid)
	wantErr(t, "one told to stop", leave("A"), nil)
	first := left("A")
	l.step("cancelled A.a")
	l.step("start B.a")
	l.step("rerun A") // which tells B to stop, and waits
	if got := l.states(); got != "A pending: a pending\nB in_progress: a in_progress" {
		t.Fatal(got)
	}
	wantErr(t, "a re-run that waits", leave("A"), eventlog.ErrInvalid)
	if first == 0 || left("A") != first {
		t.Errorf("the first attempt left %d, and now there is %d", first, left("A"))
	}
	l.step("cancelled B.a")
	l.step("start A.a")
	wantErr(t, "its turn", leave("A"), nil)
	wantErr(t, "the name again in one attempt", leave("A"), prdomain.ErrArtifact)
	if left("A") <= first {
		t.Error("the second attempt's isn't the newest")
	}
	l.checkReload()
}
