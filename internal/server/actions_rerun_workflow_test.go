package server

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRetriesFlakyJobs is an App that gives a failed run one more chance: told that
// a run's first attempt failed, it re-runs the failed jobs from inside its handler. The
// lint that passed isn't run again. A backend then adds up what the runners were busy with
// over every attempt, and counts no copied job twice. Each attempt sends in_progress and
// completed once, the second by the App, and nothing is requested again. Offline: which jobs
// run again is documented, how the others are copied observed on public repositories, and
// that they are sent to nobody believed (A35).
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs
// https://docs.github.com/en/rest/actions/workflow-runs#re-run-failed-jobs-from-a-workflow-run
func TestConsumerRetriesFlakyJobs(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	h := newCancelHook(t)
	const branch = "skip-voided"
	sha := h.tip(branch)
	h.app.on(func(_ http.ResponseWriter, _ *http.Request, name string, p hookPayload) {
		run := p.WorkflowRun
		if name == "workflow_run completed" && run.RunAttempt == 1 && run.Conclusion != nil && *run.Conclusion == "failure" {
			h.app.call(http.MethodPost, fmt.Sprintf("%s%s/actions/runs/%d/rerun-failed-jobs", h.f.srv.URL, ledgerAPI, run.ID), h.token, "", http.StatusCreated, nil)
		}
	})
	ran := func(name, conclusion string, minutes int) {
		h.report(sha, name, `"status":"in_progress",`+jobRunner)
		h.advance(time.Duration(minutes) * time.Minute)
		h.report(sha, name, fmt.Sprintf(`"conclusion":%q`, conclusion))
	}
	start := h.f.twin.Status().Seq
	h.plan(world.RepoLedger, "push", sha, branch, job("lint", "")+","+job("test", "")+","+job("ship", `,"needs":["test"]`))
	ran("lint", "success", 2)
	ran("test", "failure", 5)
	deliver(t, h.f, "") // the App hears of it, and asks for another attempt
	ran("test", "success", 6)
	ran("ship", "success", 1)
	deliver(t, h.f, "")

	var runs struct {
		Runs []struct {
			ID       int64
			Attempt  int `json:"run_attempt"`
			Actor    struct{ Login string }
			Asked    struct{ Login string } `json:"triggering_actor"`
			Previous string                 `json:"previous_attempt_url"`
			ciTimes
		} `json:"workflow_runs"`
	}
	readerDecode(t, h.f.do(http.MethodGet, ledgerAPI+"/actions/runs?head_sha="+sha, h.token, ""), http.StatusOK, &runs)
	run := runs.Runs[0]
	if len(runs.Runs) != 1 || run.Attempt != 2 || run.ended() != "CI success" || run.Actor.Login != world.Alice || run.Asked.Login != world.Reviewer+orgdomain.BotSuffix {
		t.Fatalf("the runs after: %+v", runs)
	}
	var before struct {
		Attempt int `json:"run_attempt"`
		ciTimes
	}
	readerDecode(t, h.f.do(http.MethodGet, strings.TrimPrefix(run.Previous, h.f.srv.URL), h.token, ""), http.StatusOK, &before)
	if before.Attempt != 1 || before.ended() != "CI failure" {
		t.Errorf("the attempt before: %+v", before)
	}
	var all struct {
		Jobs []struct {
			Attempt   int       `json:"run_attempt"`
			CreatedAt time.Time `json:"created_at"`
			ciTimes
		}
	}
	readerDecode(t, h.f.do(http.MethodGet, strings.TrimPrefix(run.JobsURL, h.f.srv.URL)+"?filter=all", h.token, ""), http.StatusOK, &all)
	busy, made := time.Duration(0), make([]string, 0, len(all.Jobs))
	for _, j := range all.Jobs {
		made = append(made, fmt.Sprintf("%d %s", j.Attempt, j.ended()))
		if j.RunnerName != nil && !j.StartedAt.Before(j.CreatedAt) { // a copy began before it was made
			busy += j.CompletedAt.Sub(j.StartedAt).Round(time.Minute)
		}
	}
	if want := []string{"1 lint success", "1 test failure", "1 ship skipped", "2 lint success", "2 test success", "2 ship success"}; !slices.Equal(made, want) || busy != 14*time.Minute {
		t.Errorf("the jobs of both attempts %q, busy for %s\nwant %q and 14m", made, busy, want)
	}

	var sent []string
	for _, d := range ofEvents(owedAfter(t, h.f, start), eventSet("workflow_run", "workflow_job", "check_run")) {
		if h.recipient(d) != world.Reviewer {
			continue
		}
		if d.State == "withheld" {
			if !strings.Contains(d.Reason, "(docs/actions.md, open question A35)") && !strings.Contains(d.Reason, "W6") {
				t.Errorf("%s %s is withheld as %s", d.Event, d.Action, d.Reason)
			}
			if d.Event == "workflow_job" || !strings.Contains(d.Reason, "W6") {
				sent = append(sent, d.Event+" "+d.Action+" withheld")
			}
			continue
		}
		if d.Event == "check_run" {
			continue
		}
		body := decodeBody(t, d)
		o := asObject(body[d.Event])
		sent = append(sent, fmt.Sprintf("%v %s %v by %v", o["name"], d.Action, o["run_attempt"], asObject(body["sender"])["login"]))
	}
	if want := []string{
		"CI requested 1 by alice", "lint queued 1 by alice", "test queued 1 by alice", "lint in_progress 1 by alice", "CI in_progress 1 by alice", "lint completed 1 by alice",
		"test in_progress 1 by alice", "test completed 1 by alice", "ship completed 1 by alice", "CI completed 1 by alice",
		"workflow_job completed withheld", "check_run created withheld", "test queued 2 by reviewer[bot]",
		"test in_progress 2 by reviewer[bot]", "CI in_progress 2 by reviewer[bot]", "test completed 2 by reviewer[bot]", "ship queued 2 by reviewer[bot]",
		"ship in_progress 2 by reviewer[bot]", "ship completed 2 by reviewer[bot]", "CI completed 2 by reviewer[bot]",
	}; !slices.Equal(sent, want) {
		t.Errorf("sent\n%s\nwant\n%s", strings.Join(sent, "\n"), strings.Join(want, "\n"))
	}
	checkWebhookReplayStates(t, h.f)
}

// TestRerunGatesAutoMerge: main requires a deploy that needs a build. The build fails and
// the deploy fails after it, so auto-merge waits; the failed jobs run again, the required
// check is expected again and then in progress, and the pull request merges as it passes.
// The first attempt still reads as it was, by REST, and GraphQL has the latest. The saved
// log loads as the same world. Offline and believed, not a recording:
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs
func TestRerunGatesAutoMerge(t *testing.T) { //nolint:funlen // one pull request, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	tellEvent(owen, world.Owner, "branch_protection_rule_edited", map[string]any{
		"repo": world.RepoAPI, "pattern": "main", "rule": map[string]any{"checks": map[string]any{"required": []any{map[string]any{"context": "lint"}, map[string]any{"context": "deploy"}}}},
	})
	id, number, head := openApproved(alice, bob, "flaky")
	g := checksMergeGate{client: alice, id: id, number: number, head: head}
	alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { ...auto } } }`, id))
	planned := func(name, when string, needs ...string) map[string]any {
		return map[string]any{"key": name, "name": name, "labels": []string{"self-hosted"}, "needs": needs, "when": when}
	}
	tellEvent(alice, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": "pull_request", "sha": head, "branch": "flaky", "title": "Add gh.txt",
		"jobs": []any{planned("lint", "success"), planned("build", "success"), planned("deploy", "always", "build")},
	})
	report := func(job, conclusion string) {
		playActions(alice, map[string]any{
			"repo": world.RepoAPI, "run": actionsJobID(alice, head, job), "conclusion": conclusion,
			"runner": map[string]any{"id": 1, "name": "runner-1", "group_id": 1, "group_name": "Default"},
		})
	}
	report("lint", "success")
	report("build", "failure")
	report("deploy", "failure")
	g.refusesMerge(`Required status check "deploy" has failed.`)

	run := fmt.Sprintf("/repos/%s/actions/runs/%d", world.RepoAPI, actionsWorkflowRunID(alice, head))
	was := alice.do(http.MethodGet, run+"/jobs", "").body
	if r := bob.do(http.MethodPost, run+"/rerun-failed-jobs", ""); r.status != http.StatusCreated {
		t.Fatalf("re-running: %d %s", r.status, r.body)
	}
	// lint holds what it held: only the deploy is missing.
	g.refusesMerge(`Required status check "deploy" is expected.`)
	report("build", "success")
	g.refusesMerge(`Required status check "deploy" is in progress.`)
	var checks struct {
		Data struct {
			Repository struct {
				Object struct {
					CheckSuites struct {
						Nodes []struct {
							WorkflowRun  *struct{ RunAttempt int }
							Latest, Each struct{ TotalCount int }
						}
					}
				}
			}
		}
	}
	readerDecode(t, alice.do(http.MethodPost, "/graphql", `{"query":"{ repository(owner: \"acme\", name: \"api\") { object(oid: \"`+head+`\") { ... on Commit { checkSuites(first: 5) { nodes { `+
		`workflowRun { runAttempt } latest: checkRuns(first: 1) { totalCount } each: checkRuns(first: 1, filterBy: {checkType: ALL}) { totalCount } } } } } } }"}`), http.StatusOK, &checks)
	if i := slices.IndexFunc(checks.Data.Repository.Object.CheckSuites.Nodes, func(s struct {
		WorkflowRun  *struct{ RunAttempt int }
		Latest, Each struct{ TotalCount int }
	}) bool {
		return s.WorkflowRun != nil && s.WorkflowRun.RunAttempt == 2 && s.Latest.TotalCount == 3 && s.Each.TotalCount == 6
	}); i < 0 {
		t.Errorf("GraphQL has %+v", checks.Data.Repository.Object.CheckSuites)
	}
	merged := func() any {
		return alice.object(alice.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)["merged"]
	}
	if merged() != false {
		t.Error("merged before its deploy passed")
	}
	report("deploy", "success")
	if merged() != true {
		t.Error("not merged with its deploy passed")
	}
	if now := alice.do(http.MethodGet, run+"/attempts/1/jobs", "").body; now != was {
		t.Errorf("the first attempt's jobs were\n%s\nand are\n%s", was, now)
	}

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	if again.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
	for _, path := range []string{run, run + "/attempts/1", run + "/jobs?filter=all"} {
		if got, want := strings.ReplaceAll(again.do(http.MethodGet, path, alice.token, "").body, again.srv.URL, alice.srv.URL), alice.do(http.MethodGet, path, "").body; got != want {
			t.Errorf("%s of the saved log\n%s\nwant\n%s", path, got, want)
		}
	}
}

// TestRerunDoesNotMergeOnAnOlderRun: a commit has two runs of one workflow, for its push,
// whose deploy passed, and for its pull request, whose build and deploy failed. Main
// requires the deploy, and auto-merge waits. Asking for the failed jobs again takes the
// failed deploy away until the build is over: the older run's success doesn't merge the pull
// request meanwhile, and the newer's does once it comes. In another pull request the older
// run failed and the newer passes, which merges it. Documented: "required status checks only
// evaluate the latest check suite for each workflow". Offline, not a recording.
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/collaborating-on-repositories-with-code-quality-features/troubleshooting-required-status-checks
func TestRerunDoesNotMergeOnAnOlderRun(t *testing.T) { //nolint:funlen // two pull requests, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	tellEvent(owen, world.Owner, "branch_protection_rule_edited", map[string]any{
		"repo": world.RepoAPI, "pattern": "main", "rule": map[string]any{"checks": map[string]any{"required": []any{map[string]any{"context": "deploy"}}}},
	})
	open := func(branch string) checksMergeGate {
		id, number, head := openApproved(alice, bob, branch)
		alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { ...auto } } }`, id))
		return checksMergeGate{client: alice, id: id, number: number, head: head}
	}
	run := func(head, branch, event string) string {
		tellEvent(alice, world.Alice, "workflow_run_requested", map[string]any{
			"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": event, "sha": head, "branch": branch, "title": "CI",
			"jobs": []any{map[string]any{"key": "build", "name": "build", "labels": []string{"self-hosted"}},
				map[string]any{"key": "deploy", "name": "deploy", "labels": []string{"self-hosted"}, "needs": []string{"build"}, "when": "always"}},
		})
		var runs struct {
			Runs []struct{ ID int64 } `json:"workflow_runs"`
		}
		readerDecode(t, alice.do(http.MethodGet, "/repos/"+world.RepoAPI+"/actions/runs?head_sha="+head, ""), http.StatusOK, &runs)
		return fmt.Sprintf("/repos/%s/actions/runs/%d", world.RepoAPI, runs.Runs[0].ID)
	}
	report := func(run, job, conclusion string) {
		t.Helper()
		var list struct{ Jobs []ciTimes }
		readerDecode(t, alice.do(http.MethodGet, run+"/jobs", ""), http.StatusOK, &list)
		i := slices.IndexFunc(list.Jobs, func(j ciTimes) bool { return j.Name == job })
		if i < 0 {
			t.Fatalf("no job %s in %+v", job, list)
		}
		playActions(alice, map[string]any{
			"repo": world.RepoAPI, "run": list.Jobs[i].ID, "conclusion": conclusion,
			"runner": map[string]any{"id": 1, "name": "runner-1", "group_id": 1, "group_name": "Default"},
		})
	}
	merged := func(g checksMergeGate, when string, want bool) {
		t.Helper()
		if got := alice.object(alice.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)["merged"]; got != want {
			t.Fatalf("%s: merged is %v, want %v", when, got, want)
		}
	}

	g, second := open("older-passed"), open("older-failed")
	older, newer := run(g.head, "older-passed", "push"), run(g.head, "older-passed", "pull_request")
	report(newer, "build", "failure")
	report(newer, "deploy", "failure")
	report(older, "build", "success")
	report(older, "deploy", "success")
	merged(g, "the older run passed", false)
	if r := bob.do(http.MethodPost, newer+"/rerun-failed-jobs", ""); r.status != http.StatusCreated {
		t.Fatalf("re-running: %d %s", r.status, r.body)
	}
	merged(g, "the newer run was asked to run again", false)
	g.refusesMerge(`Required status check "deploy" is expected.`)
	report(newer, "build", "success")
	merged(g, "its deploy is queued", false)
	g.refusesMerge(`Required status check "deploy" is in progress.`)
	report(newer, "deploy", "success")
	merged(g, "its deploy passed", true)

	g = second
	older, newer = run(g.head, "older-failed", "push"), run(g.head, "older-failed", "pull_request")
	report(older, "build", "failure")
	report(older, "deploy", "failure")
	report(newer, "build", "success")
	merged(g, "the older run failed", false)
	report(newer, "deploy", "success")
	merged(g, "the newer run passed", true)
}
