package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/clock"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerRunsWorkflowsOnAnything: a repository with the workflows people have beside
// CI. The branch's tests pass and a workflow on `workflow_run` deploys; a pull request is
// labelled by one on `pull_request_target`; a comment asks for a deployment; an issue is
// greeted; a star, a fork and going public each have theirs; and one runs twice a day, for as
// long as the harness moves the clock. A rule runs every job. A dashboard lists the runs by
// their event, and nothing is missing. A year and more at once leaves out what is too much, and says so.
//
// Documented: which events there are, whose file and which commit each has, and cron.
// Believed: the actors, the titles without a run-name, and that a schedule is on the minute.
// No recording.
// https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows
func TestConsumerRunsWorkflowsOnAnything(t *testing.T) { //nolint:funlen // one story, step by step
	t.Parallel()
	clk, err := clock.NewStep(time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC), 0)
	if err != nil {
		t.Fatal(err)
	}
	f := serveTwin(t, "", world.BaseJSONL(), twin.Config{Clock: clk, Blobs: newLogStore(t, t.TempDir())})
	j := jobTokens{t, f}
	alice, owner := world.Token(world.Alice), world.Token(world.Owner)
	const api = "/repos/" + world.RepoOps
	j.call("", http.MethodPost, control.RunnersPath, `{"run_for":60,"outcome":{"conclusion":"success"}}`, http.StatusOK)
	files := map[string]string{
		"ci":      "name: CI\non: push\njobs: {test: {runs-on: x, steps: [{run: make}]}}\n",
		"deploy":  "name: Deploy\nrun-name: Deploy ${{ github.event.workflow_run.head_branch }}\non: {workflow_run: {workflows: [CI], types: [completed], branches: [main]}}\njobs: {ship: {if: github.event.workflow_run.conclusion == 'success', runs-on: x, steps: [{run: ship}]}}\n",
		"label":   "name: Label\non: pull_request_target\njobs: {label: {runs-on: x, permissions: {pull-requests: write}, steps: [{run: label}]}}\n",
		"command": "name: Command\non: issue_comment\njobs: {ask: {if: \"github.event.issue.pull_request && startsWith(github.event.comment.body, '/deploy')\", runs-on: x, steps: [{run: ask}]}}\n",
		"greet":   "name: Greet\non: {issues: {types: [opened]}}\njobs: {greet: {runs-on: x, steps: [{run: greet}]}}\n",
		"social":  "name: Social\nrun-name: ${{ github.event_name }}\non: [watch, fork, public]\njobs: {tell: {runs-on: x, steps: [{run: tell}]}}\n",
		"nightly": "name: Nightly\non: {schedule: [{cron: '30 2,14 * * *'}]}\njobs: {sweep: {runs-on: x, steps: [{run: sweep}]}}\n",
	}
	put := func(branch, path, text string) {
		t.Helper()
		j.call(alice, http.MethodPut, api+"/contents/"+path, fmt.Sprintf(`{"message":"Add %s","branch":%q,"content":%q}`, path, branch, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	for _, name := range []string{"deploy", "label", "command", "greet", "social", "nightly", "ci"} {
		put("main", ".github/workflows/"+name+".yml", files[name])
	}
	later := func(d string) {
		t.Helper()
		j.call("", http.MethodPost, "/_twin/clock", fmt.Sprintf(`{"advance":%q}`, d), http.StatusOK)
	}
	seen := map[any]bool{}
	want := func(what string, want ...string) {
		t.Helper()
		got := []string{}
		list, _ := j.call(alice, http.MethodGet, api+"/actions/runs?per_page=100", "", http.StatusOK)["workflow_runs"].([]any)
		for _, r := range slices.Backward(list) {
			if r := asObject(r); !seen[r["id"]] {
				seen[r["id"]] = true
				got = append(got, fmt.Sprintf("%v by %v on %v: %v", r["event"], asObject(r["actor"])["login"], r["head_branch"], r["display_title"]))
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	later("5m")
	want("CI on main, and what follows", "push by alice on main: Add .github/workflows/ci.yml", "workflow_run by alice on main: Deploy main")
	j.call(alice, http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/fix","sha":%q}`, j.head(world.RepoOps, "main")), http.StatusCreated)
	put("fix", "fix.txt", "x")
	number := fmt.Sprintf("%.0f", j.call(alice, http.MethodPost, api+"/pulls", `{"title":"Fix it","head":"fix","base":"main"}`, http.StatusCreated)["number"])
	j.call(alice, http.MethodPost, api+"/issues/"+number+"/comments", `{"body":"/deploy please"}`, http.StatusCreated)
	j.call(alice, http.MethodPost, api+"/issues", `{"title":"Broken"}`, http.StatusCreated)
	later("5m")
	want("a pull request, a comment and an issue", "push by alice on fix: Add .github/workflows/ci.yml", "push by alice on fix: Add fix.txt",
		"pull_request_target by alice on fix: Fix it", "issue_comment by alice on main: Fix it", "issues by alice on main: Broken")
	j.call(owner, http.MethodPatch, api, `{"private":false}`, http.StatusOK)
	j.call(world.Token(world.Bob), http.MethodPut, "/user/starred/"+world.RepoOps, "", http.StatusNoContent)
	j.call(alice, http.MethodPost, api+"/forks", "", http.StatusAccepted)
	want("a repository's own", "public by owen on main: public", "watch by bob on main: watch", "fork by alice on main: fork")
	later("48h")
	want("two days", slices.Repeat([]string{"schedule by alice on main: Nightly"}, 4)...)
	missing := func() []any {
		list, _ := j.call("", http.MethodGet, "/_twin/actions", "", http.StatusOK)["not_started"].([]any)
		return list
	}
	if m := missing(); len(m) != 0 {
		t.Errorf("runs are missing: %v", m)
	}

	// 400 days at once.
	later("9600h")
	total := j.call(alice, http.MethodGet, api+"/actions/runs?event=schedule&per_page=1", "", http.StatusOK)["total_count"]
	m := missing()
	if total != float64(504) || len(m) != 1 || !strings.HasPrefix(fmt.Sprint(asObject(m[0])["reasons"]), "[schedules-too-many: ") || asObject(m[0])["refuses_lists"] != false {
		t.Errorf("%v runs, and what is said to be missing: %v", total, m)
	}
}
