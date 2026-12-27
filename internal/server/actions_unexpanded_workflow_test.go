package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

const crossPlatform = `name: Matrix
on: [push, pull_request]
concurrency: {group: "ci-${{ github.ref }}", cancel-in-progress: true}
jobs:
  lint: {runs-on: ubuntu-latest, steps: [{run: make lint}]}
  test: {needs: lint, name: "test on ${{ matrix.os }}", strategy: {matrix: {os: [ubuntu-latest, windows-latest]}}, runs-on: "${{ matrix.os }}", steps: [{run: make}]}
  e2e: {if: github.event_name == 'pull_request', strategy: {matrix: {os: [ubuntu-latest, windows-latest]}}, runs-on: ["${{ matrix.os }}", x64], steps: [{run: e2e}]}
`

// TestJobsOfAMatrixNeverExpanded: a matrix over runners that a push skips, and one that a
// newer push cancels before its turn, are each one job of the run, with the name and the
// labels that the file has, for the list of jobs as for its webhook. The name is observed,
// the labels believed (A21). Of all that, no delivery is withheld.
func TestJobsOfAMatrixNeverExpanded(t *testing.T) { //nolint:funlen // one repository, step by step
	t.Parallel()
	j := newJobTokens(t, world.BaseJSONL(), jobTokensStart())
	const api = "/repos/" + world.RepoAPI
	alice := world.Token(world.Alice)
	j.call(world.Token(world.Owner), http.MethodPost, api+"/hooks", `{"config":{"url":"http://127.0.0.1:9/","content_type":"json"},"events":["check_run","check_suite","workflow_job","workflow_run"]}`, http.StatusCreated)
	j.call(world.Token(world.Owner), http.MethodPost, api+"/git/refs", fmt.Sprintf(`{"ref":"refs/heads/cross","sha":%q}`, j.head(world.RepoAPI, "main")), http.StatusCreated)
	began := j.f.twin.Status().Seq
	put := func(path, text string) {
		t.Helper()
		j.call(alice, http.MethodPut, api+"/contents/"+path, fmt.Sprintf(`{"message":"Add","branch":"cross","content":%q}`, base64.StdEncoding.EncodeToString([]byte(text))), http.StatusCreated)
	}
	put(".github/workflows/cross.yml", crossPlatform)
	run := child(t, j.call(alice, http.MethodGet, api+"/actions/runs?branch=cross", "", http.StatusOK), "workflow_runs")
	put("newer.txt", "x")

	const want = `[["lint","cancelled",["ubuntu-latest"]],["e2e","skipped",["${{ matrix.os }}","x64"]],["test on ${{ matrix.os }}","cancelled",["${{ matrix.os }}"]]]`
	shows := func(jobs []any) string {
		t.Helper()
		out := make([]any, len(jobs))
		for i, job := range jobs {
			out[i] = []any{asObject(job)["name"], asObject(job)["conclusion"], asObject(job)["labels"]}
		}
		text, err := json.Marshal(out)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	list, _ := j.call(alice, http.MethodGet, fmt.Sprintf("%s/actions/runs/%.0f/jobs", api, run["id"]), "", http.StatusOK)["jobs"].([]any)
	if got := shows(list); got != want {
		t.Errorf("the run's jobs are\n%s\nwant\n%s", got, want)
	}
	told := map[any]any{}
	for _, d := range owedAfter(t, j.f, began) {
		if d.Body == "" {
			t.Errorf("%s %s is withheld: %s", d.Event, d.Action, d.Reason)
			continue
		}
		if d.Event != "workflow_job" {
			continue
		}
		if job := asObject(decodeBody(t, d)["workflow_job"]); d.Action == "completed" && job["run_id"] == run["id"] {
			told[job["id"]] = job
		}
	}
	heard := make([]any, 0, len(list))
	for _, job := range list {
		heard = append(heard, told[asObject(job)["id"]])
	}
	if got := shows(heard); got != want {
		t.Errorf("the webhooks tell of\n%s\nwant\n%s", got, want)
	}
	saved := j.f.do(http.MethodGet, "/_twin/events", "", "").body
	if again := newJobTokens(t, []byte(saved), j.f.twin.ReadClock().Now.Add(time.Hour)); again.f.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
}
