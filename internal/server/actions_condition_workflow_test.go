package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestChangedPathsGateAMerge is the workflow of many a monorepo: a job says in its outputs
// which parts a pull request changes, only those are built, and the required check is one job
// that runs, to fail, if one of them did: skipped, it passes. The harness first forgets the
// outputs, and is told so. The build that fails holds auto-merge, and it merges when that is run
// again and passes, the parts still those of the job that isn't run again. Offline: the outputs,
// the functions and that a skipped job passes are documented, how a job is copied observed on
// public repositories.
// https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax#jobsjob_idoutputs
// https://docs.github.com/en/actions/reference/workflows-and-actions/expressions#status-check-functions
func TestChangedPathsGateAMerge(t *testing.T) { //nolint:funlen // one pull request, step by step
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	tellEvent(owen, world.Owner, "branch_protection_rule_edited", map[string]any{
		"repo": world.RepoAPI, "pattern": "main", "rule": map[string]any{"checks": map[string]any{"required": []any{map[string]any{"context": "ci-ok"}}}},
	})
	id, number, head := openApproved(alice, bob, "paths")
	g := checksMergeGate{client: alice, id: id, number: number, head: head}
	alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { ...auto } } }`, id))
	planned := func(name, cond string, needs ...string) map[string]any {
		return map[string]any{"key": name, "name": name, "labels": []string{"ubuntu-latest"}, "needs": needs, "if": cond}
	}
	tellEvent(alice, world.Alice, "workflow_run_requested", map[string]any{
		"repo": world.RepoAPI, "path": world.CIWorkflow, "name": "CI", "event": "pull_request", "sha": head, "branch": "paths", "title": "Add gh.txt",
		"jobs": []any{
			planned("changes", ""), planned("backend", "needs.changes.outputs.backend == 'true'", "changes"),
			planned("frontend", "needs.changes.outputs.frontend == 'true'", "changes"),
			planned("ci-ok", "always() && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled'))", "backend", "frontend"),
		},
	})
	report := func(job, conclusion string, outputs map[string]string) reply {
		p := map[string]any{
			"repo": world.RepoAPI, "run": actionsJobID(alice, head, job), "conclusion": conclusion,
			"runner": map[string]any{"id": 1, "name": "runner-1", "group_id": 1, "group_name": "Default"},
		}
		if outputs != nil {
			p["outputs"] = outputs
		}
		line, err := json.Marshal(map[string]any{"actor": orgdomain.ActionsBot, "type": "check_run_updated", "payload": p})
		if err != nil {
			t.Fatal(err)
		}
		return alice.do(http.MethodPost, "/__control/events", string(line))
	}
	run := fmt.Sprintf("/repos/%s/actions/runs/%d", world.RepoAPI, actionsWorkflowRunID(alice, head))
	jobs := func(when string, want ...string) {
		t.Helper()
		var list struct {
			Jobs []struct {
				Name, Status string
				Conclusion   *string
			}
		}
		readerDecode(t, alice.do(http.MethodGet, run+"/jobs", ""), http.StatusOK, &list)
		got := make([]string, len(list.Jobs))
		for i, j := range list.Jobs {
			got[i] = j.Name + " " + j.Status
			if j.Conclusion != nil {
				got[i] = j.Name + " " + *j.Conclusion
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	taken := func(r reply) {
		t.Helper()
		if r.status != http.StatusOK {
			t.Fatalf("a report: %d %s", r.status, r.body)
		}
	}

	if r := report("changes", "success", nil); r.status == http.StatusOK || !strings.Contains(r.body, "outputs of the job `changes`") {
		t.Errorf("a report without the outputs that others read: %d %s", r.status, r.body)
	}
	jobs("refused", "changes queued")
	g.refusesMerge(`Required status check "ci-ok" is expected.`) // its if: isn't settled
	taken(report("changes", "success", map[string]string{"backend": "true", "frontend": "false"}))
	g.refusesMerge(`Required status check "ci-ok" is expected.`)
	jobs("only what changed", "changes success", "backend queued", "frontend skipped")
	taken(report("backend", "failure", nil))
	jobs("the build failed", "changes success", "backend failure", "frontend skipped", "ci-ok queued")
	taken(report("ci-ok", "failure", nil))
	g.refusesMerge(`Required status check "ci-ok" has failed.`)

	if r := bob.do(http.MethodPost, run+"/rerun-failed-jobs", ""); r.status != http.StatusCreated {
		t.Fatalf("re-running: %d %s", r.status, r.body)
	}
	g.refusesMerge(`Required status check "ci-ok" is expected.`)
	jobs("run again", "changes success", "frontend skipped", "backend queued")
	taken(report("backend", "success", nil))
	jobs("it passes", "changes success", "frontend skipped", "backend success", "ci-ok skipped")
	if alice.object(alice.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)["merged"] != true {
		t.Error("not merged with its check skipped")
	}
}
