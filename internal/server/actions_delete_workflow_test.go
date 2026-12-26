package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerPrunesRuns is a retention job over an App's token: it turns a noisy
// workflow off, deletes the runs older than a day that are over, by the list's created
// filter, and finds each gone over both APIs, with the checks it left on its commit. A
// trigger of the workflow is refused until it is on again; the run it had goes on. No
// webhook of any kind hears of it, and what was sent before stands. Offline: documented,
// but that a run's checks go with it, which is believed (A11), and no recording.
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/delete-a-workflow-run
// https://docs.github.com/en/actions/how-tos/manage-workflow-runs/disable-and-enable-workflows
func TestConsumerPrunesRuns(t *testing.T) { //nolint:funlen // one job, step by step
	t.Parallel()
	h := newCancelHook(t)
	const branch, flow = "skip-voided", ledgerAPI + "/actions/workflows/ci.yml"
	old := h.tip(branch)
	h.plan(world.RepoLedger, "push", old, branch, job("noisy", ""))
	h.report(old, "noisy", `"conclusion":"failure",`+jobRunner)
	h.advance(48 * time.Hour)
	h.token = issuerOn(t, h.f).Token(world.Reviewer, world.Org, apptest.Ask{}).Token // the first has expired
	h.put(world.Alice, branch, "recent.txt")
	recent := h.tip(branch)
	h.plan(world.RepoLedger, "push", recent, branch, job("noisy", ""))
	h.settle()

	do := func(method, path string, want int) {
		t.Helper()
		if r := h.f.do(method, path, h.token, ""); r.status != want {
			t.Fatalf("%s %s: %d %s", method, path, r.status, r.body)
		}
	}
	type listed struct {
		Total int `json:"total_count"`
		Runs  []struct {
			ID     int64  `json:"id"`
			NodeID string `json:"node_id"`
			URL    string `json:"url"`
		} `json:"workflow_runs"`
	}
	runs := func(query string) (out listed) {
		t.Helper()
		readerDecode(t, h.f.do(http.MethodGet, flow+"/runs?"+query, h.token, ""), http.StatusOK, &out)
		return out
	}
	rollup := func(sha string) string {
		t.Helper()
		r := h.f.do(http.MethodPost, "/graphql", world.Token(world.Alice), fmt.Sprintf(`{"query":"{ repository(owner: \"acme\", name: \"ledger\") { object(oid: \"%s\") { ... on Commit { statusCheckRollup { state } } } } }"}`, sha))
		return r.body
	}
	if got := rollup(old); !strings.Contains(got, "FAILURE") {
		t.Fatalf("the old commit's checks: %s", got)
	}
	owed := h.f.do(http.MethodGet, "/_twin/webhooks", "", "").body
	start := h.f.twin.Status().Seq

	do(http.MethodPut, flow+"/disable", http.StatusNoContent)
	day := h.f.twin.ReadClock().Now.Add(-24 * time.Hour).UTC().Format(time.RFC3339)
	prune := runs("status=completed&created=<" + day)
	if len(prune.Runs) != 1 {
		t.Fatalf("%+v to prune", prune)
	}
	for _, run := range prune.Runs {
		path := strings.TrimPrefix(run.URL, h.f.srv.URL)
		do(http.MethodDelete, path, http.StatusNoContent)
		do(http.MethodGet, path, http.StatusNotFound)
		r := h.f.do(http.MethodPost, "/graphql", world.Token(world.Alice), fmt.Sprintf(`{"query":"{ node(id: \"%s\") { id } }"}`, run.NodeID))
		if !strings.Contains(r.body, `"type":"NOT_FOUND"`) || !strings.Contains(r.body, `"node":null`) {
			t.Errorf("node(id:) of a deleted run: %s", r.body)
		}
	}
	if left := runs(""); left.Total != 1 || len(left.Runs) != 1 {
		t.Errorf("left: %+v", left)
	}
	if got := rollup(old); !strings.Contains(got, `"statusCheckRollup":null`) {
		t.Errorf("the old commit's checks, its run deleted: %s", got)
	}
	if after := owedAfter(t, h.f, start); len(after) != 0 {
		t.Errorf("sent %q of a workflow turned off and a run deleted", shown(after))
	}
	if now := h.f.do(http.MethodGet, "/_twin/webhooks", "", "").body; now != owed {
		t.Errorf("the deliveries before it are now %s\nand were %s", now, owed)
	}

	trigger := fmt.Sprintf(`{"actor":"alice","type":"workflow_run_requested","payload":{"repo":"acme/ledger","path":".github/workflows/ci.yml","name":"CI","event":"push","sha":%q,"branch":%q,"title":"CI","jobs":[%s]}}`, recent, branch, job("noisy", ""))
	if r := h.f.do(http.MethodPost, "/_twin/events", "", trigger); r.status != http.StatusUnprocessableEntity || !strings.Contains(r.body, "the workflow is disabled") {
		t.Errorf("a trigger of a workflow that is off: %d %s", r.status, r.body)
	}
	h.report(recent, "noisy", `"conclusion":"success",`+jobRunner)
	if got := rollup(recent); !strings.Contains(got, "SUCCESS") {
		t.Errorf("a run that was going when its workflow was turned off: %s", got)
	}
	do(http.MethodPut, flow+"/enable", http.StatusNoContent)
	h.plan(world.RepoLedger, "push", recent, branch, job("noisy", ""))
	checkWebhookReplayStates(t, h.f)
}
