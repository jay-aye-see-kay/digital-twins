package server

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control/controltest"
	"github.com/jay-aye-see-kay/digital-twins/internal/rng"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerPushesAgain: a merge bot watches a pull request whose workflow has the commonest
// concurrency there is, one group for each workflow and ref with cancel-in-progress. It is
// pushed to while its first run goes on, and then five times more in a row. Each time the
// commit reads pending wherever the bot looks, the runs between are cancelled, nothing merges
// though another check of the name passed, and no run is missing. The first run has five minutes
// to end, as its runner doesn't answer; then the newest is run, and the pull request merges.
// Offline: who is cancelled and that the newest waits are documented; that its jobs are there,
// pending, before its turn is believed (A61). No recording.
// https://docs.github.com/en/actions/how-tos/write-workflows/choose-when-workflows-run/control-workflow-concurrency
// https://docs.github.com/en/pull-requests/reference/status-checks#check-statuses-and-conclusions
func TestConsumerPushesAgain(t *testing.T) { //nolint:funlen,gocognit // one story, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	const repo = "/repos/" + world.RepoAPI
	ask := func(method, path, body string, want int, into any) reply {
		t.Helper()
		r := alice.do(method, path, body)
		if r.status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, r.status, r.body, want)
		}
		if into != nil {
			readerDecode(t, r, want, into)
		}
		return r
	}
	var head string
	push := func(file, text string) {
		t.Helper()
		var made struct{ Commit struct{ SHA string } }
		ask(http.MethodPut, repo+"/contents/"+file, fmt.Sprintf(`{"message":"Add","branch":"rework-routes","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated, &made)
		head = made.Commit.SHA
	}
	type state struct {
		ID                 int64
		Name, Status, Path string
		Conclusion         *string
	}
	said := func(s state) string {
		if s.Conclusion != nil {
			return *s.Conclusion
		}
		return s.Status
	}
	runs := func() (out []state, line string) {
		t.Helper()
		var page struct {
			WorkflowRuns []state `json:"workflow_runs"`
		}
		ask(http.MethodGet, repo+"/actions/runs?branch=rework-routes&event=pull_request", "", http.StatusOK, &page)
		for _, r := range slices.Backward(page.WorkflowRuns) {
			if r.Path == ".github/workflows/lint.yml" {
				out = append(out, r)
			}
		}
		all := make([]string, len(out))
		for i, r := range out {
			all[i] = fmt.Sprintf("%d %s", i+1, said(r))
		}
		return out, strings.Join(all, ", ")
	}
	job := func(of state) state {
		t.Helper()
		var list struct{ Jobs []state }
		ask(http.MethodGet, fmt.Sprintf("%s/actions/runs/%d/jobs", repo, of.ID), "", http.StatusOK, &list)
		if len(list.Jobs) != 1 {
			t.Fatalf("%d jobs", len(list.Jobs))
		}
		return list.Jobs[0]
	}
	// commit is how the head reads, over both APIs, and the merge state of the pull request.
	commit := func(when, check, rollup, rest, graphql string) {
		t.Helper()
		var checks struct {
			CheckRuns []state `json:"check_runs"`
		}
		r := ask(http.MethodGet, repo+"/commits/"+head+"/check-runs?check_name=lint", "", http.StatusOK, &checks)
		var pull struct {
			State string `json:"mergeable_state"`
		}
		ask(http.MethodGet, repo+"/pulls/11", "", http.StatusOK, &pull)
		var data struct {
			Repository struct {
				PullRequest struct {
					MergeStateStatus string
					Commits          struct {
						Nodes []struct {
							Commit struct {
								StatusCheckRollup struct {
									State    string
									Contexts struct {
										Nodes []struct{ Name, Status string }
									}
								}
							}
						}
					}
				}
			}
		}
		alice.graphql(`{ repository(owner: "acme", name: "api") { pullRequest(number: 11) { mergeStateStatus commits(last: 1) { nodes { commit { statusCheckRollup {
			state contexts(first: 9) { nodes { ... on CheckRun { name status } } } } } } } } } }`, &data)
		pr := data.Repository.PullRequest
		if len(pr.Commits.Nodes) != 1 || len(checks.CheckRuns) != 1 {
			t.Fatalf("%s: %+v, %+v", when, pr, checks)
		}
		up := pr.Commits.Nodes[0].Commit.StatusCheckRollup
		over := map[bool]string{true: "COMPLETED", false: strings.ToUpper(check)}[checks.CheckRuns[0].Conclusion != nil]
		if !slices.ContainsFunc(up.Contexts.Nodes, func(c struct{ Name, Status string }) bool { return c.Name == "lint" && c.Status == over }) {
			t.Errorf("%s: the rollup has %+v", when, up.Contexts.Nodes)
		}
		if got := []string{said(checks.CheckRuns[0]), up.State, pull.State, pr.MergeStateStatus}; !slices.Equal(got, []string{check, rollup, rest, graphql}) {
			t.Errorf("%s: %q, want %q", when, got, []string{check, rollup, rest, graphql})
		}
		if got := r.header.Get("X-Twin-Missing-Runs"); got != "" {
			t.Errorf("%s: missing %s", when, got)
		}
	}
	tell := func(typ, payload string) {
		t.Helper()
		ask(http.MethodPost, "/_twin/events", fmt.Sprintf(`{"actor":"github-actions[bot]","type":%q,"payload":%s}`, typ, payload), http.StatusOK, nil)
	}
	const starts = `"status":"in_progress","runner":{"id":1,"name":"r-1","group_id":1,"group_name":"Default"}`

	ask(http.MethodPost, "/_twin/events", `{"actor":"owen","type":"branch_protection_rule_edited","payload":{"repo":"acme/api","pattern":"main","rule":{"checks":{"required":[{"context":"lint"}]}}}}`, http.StatusOK, nil)
	push(".github/workflows/lint.yml", "name: Lint\non: pull_request\nconcurrency:\n  group: ${{ github.workflow }}-${{ github.ref }}\n  cancel-in-progress: true\njobs: {lint: {runs-on: self-hosted, steps: [{run: make lint}]}}\n")
	first, _ := runs()
	tell("check_run_updated", fmt.Sprintf(`{"repo":"acme/api","run":%d,%s}`, job(first[0]).ID, starts))
	commit("the first runs", "in_progress", "PENDING", "blocked", "BLOCKED")
	push("again.txt", "x")
	if _, got := runs(); got != "1 in_progress, 2 pending" {
		t.Fatalf("pushed again: %s", got)
	}
	for i := range 5 {
		push(fmt.Sprintf("more-%d.txt", i), "x")
		commit("a push after it", "pending", "PENDING", "blocked", "BLOCKED")
	}
	if _, got := runs(); got != "1 in_progress, 2 cancelled, 3 cancelled, 4 cancelled, 5 cancelled, 6 cancelled, 7 pending" {
		t.Fatalf("five pushes on: %s", got)
	}
	ask(http.MethodPost, repo+"/statuses/"+head, `{"state":"success","context":"lint"}`, http.StatusCreated, nil)
	if r := ask(http.MethodPut, repo+"/pulls/11/merge", "", http.StatusMethodNotAllowed, nil); !strings.Contains(r.body, `\"lint\" is in progress`) {
		t.Errorf("a merge past it: %s", r.body)
	}
	var twins struct {
		NotStarted []json.RawMessage `json:"not_started"`
	}
	if ask(http.MethodGet, "/_twin/actions", "", http.StatusOK, &twins); len(twins.NotStarted) != 0 {
		t.Errorf("missing: %s", twins.NotStarted)
	}
	var group struct {
		Members []struct {
			RunID  int64 `json:"run_id"`
			Status string
		} `json:"group_members"`
	}
	ask(http.MethodGet, repo+"/actions/concurrency_groups/"+url.PathEscape("lint-refs/pull/11/merge"), "", http.StatusOK, &group)
	all, _ := runs()
	newest := all[len(all)-1]
	if len(group.Members) != 2 || group.Members[0].RunID != first[0].ID || group.Members[1].RunID != newest.ID || group.Members[1].Status != "pending" {
		t.Errorf("the group has %+v", group)
	}

	ask(http.MethodPost, "/_twin/clock", `{"advance":"5m"}`, http.StatusOK, nil)
	if _, got := runs(); got != "1 cancelled, 2 cancelled, 3 cancelled, 4 cancelled, 5 cancelled, 6 cancelled, 7 queued" {
		t.Fatalf("five minutes on: %s", got)
	}
	commit("its turn", "queued", "PENDING", "blocked", "BLOCKED")
	id := job(newest).ID
	tell("check_run_updated", fmt.Sprintf(`{"repo":"acme/api","run":%d,%s}`, id, starts))
	tell("check_run_updated", fmt.Sprintf(`{"repo":"acme/api","run":%d,"conclusion":"success"}`, id))
	commit("run", "success", "SUCCESS", "clean", "CLEAN")
	ask(http.MethodPut, repo+"/pulls/11/merge", "", http.StatusOK, nil)

	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	clk, err := clock.NewStep(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	again, err := twintest.Seeded(twin.Config{Clock: clk, Rand: rng.New(1)}, []byte(saved))
	if err != nil {
		t.Fatal(err)
	}
	var same strings.Builder
	if err := errors.Join(again.Save(&same), again.Close()); err != nil || controltest.Events(same.String()) != controltest.Events(saved) {
		t.Errorf("the saved log loads as another (%v)", err)
	}
}

// TestPendingWebhooks: what is sent of a run that waits for its group. It is requested, and
// pending in that payload; its job's check run is made; and workflow_job says queued once its
// turn has come, as no action is for a pending one. A runner that listens for queued jobs then
// takes none too soon. Offline and believed (A61), not a recording.
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#workflow_job
func TestPendingWebhooks(t *testing.T) {
	t.Parallel()
	h := newActionsHook(t)
	const branch = "skip-voided"
	first := h.tip(branch)
	run := func(sha string) {
		h.t.Helper()
		tellAll := fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/ledger","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":%q,"title":"CI","concurrency":{"group":"ci","cancel_in_progress":true},"jobs":[%s]}}`, sha, branch, job("build", ""))
		tell(t, h.f, tellAll)
	}
	run(first)
	h.report(first, "build", `"status":"in_progress",`+jobRunner)
	h.settle()
	h.put(world.Alice, branch, "again.txt")
	h.settle()
	second := h.tip(branch)
	start := h.f.twin.Status().Seq
	for _, step := range []struct {
		name string
		do   func()
		want []string
	}{
		{"the second is requested", func() { run(second) }, []string{"workflow_run requested", "check_run created"}},
		{"a third comes", func() { run(second) }, []string{
			"workflow_run requested", "workflow_job completed", "check_run completed", "check_suite completed", "workflow_run completed", "check_run created",
		}},
		{"the first ends", func() { h.report(first, "build", `"conclusion":"cancelled"`) }, []string{
			"workflow_job completed", "check_run completed", "check_suite completed", "workflow_run completed", "workflow_job queued",
		}},
	} {
		if got := shown(h.told(world.Reviewer, step.do)); !slices.Equal(got, step.want) {
			t.Fatalf("%s: owed %q\nwant %q", step.name, got, step.want)
		}
	}
	var states []string
	for _, d := range ofEvents(owedAfter(t, h.f, start), eventSet("workflow_run", "workflow_job", "check_run")) {
		if h.recipient(d) == world.Reviewer {
			o := asObject(decodeBody(t, d)[d.Event])
			states = append(states, fmt.Sprintf("%s %s: %v", d.Event, d.Action, o["status"]))
		}
	}
	if want := []string{
		"workflow_run requested: pending", "check_run created: pending",
		"workflow_run requested: pending", "workflow_job completed: completed", "check_run completed: completed", "workflow_run completed: completed", "check_run created: pending",
		"workflow_job completed: completed", "check_run completed: completed", "workflow_run completed: completed", "workflow_job queued: queued",
	}; !slices.Equal(states, want) {
		t.Errorf("read %q\nwant %q", states, want)
	}
	checkWebhookReplayStates(t, h.f)
}
