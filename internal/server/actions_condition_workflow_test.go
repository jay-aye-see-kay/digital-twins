package server

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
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
	owen.tell(eventlog.By(world.Owner, prdomain.BranchProtectionRuleEdited{
		Repo: world.RepoAPI, Pattern: "main", Rule: prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci-ok"}}}},
	}))
	id, number, head := openApproved(alice, bob, "paths")
	g := checksMergeGate{client: alice, id: id, number: number, head: head}
	alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: %q}) { pullRequest { ...auto } } }`, id))
	planned := func(name, cond string, needs ...string) prdomain.PlannedJob {
		return prdomain.PlannedJob{Key: name, Name: name, Labels: []string{"ubuntu-latest"}, Needs: needs, If: cond}
	}
	alice.tell(eventlog.By(world.Alice, prdomain.WorkflowRunRequested{
		Repo: world.RepoAPI, Path: world.CIWorkflow, Name: "CI", Event: "pull_request", SHA: head, Branch: "paths", Title: "Add gh.txt",
		Jobs: prdomain.Plan{
			planned("changes", ""), planned("backend", "needs.changes.outputs.backend == 'true'", "changes"),
			planned("frontend", "needs.changes.outputs.frontend == 'true'", "changes"),
			planned("ci-ok", "always() && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled'))", "backend", "frontend"),
		},
	}))
	report := func(job string, conclusion prdomain.CheckConclusion, outputs map[string]string) eventlog.Draft {
		return eventlog.By(orgdomain.ActionsBot, prdomain.CheckRunUpdated{
			Repo: world.RepoAPI, Run: actionsJobID(alice, head, job), Conclusion: conclusion, Outputs: outputs,
			Runner: &prdomain.JobRunner{ID: 1, Name: "runner-1", GroupID: 1, GroupName: "Default"},
		})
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

	alice.refuses(report("changes", "success", nil), "outputs of the job `changes`")
	jobs("refused", "changes queued")
	g.refusesMerge(`Required status check "ci-ok" is expected.`) // its if: isn't settled
	alice.tell(report("changes", "success", map[string]string{"backend": "true", "frontend": "false"}))
	g.refusesMerge(`Required status check "ci-ok" is expected.`)
	jobs("only what changed", "changes success", "backend queued", "frontend skipped")
	alice.tell(report("backend", "failure", nil))
	jobs("the build failed", "changes success", "backend failure", "frontend skipped", "ci-ok queued")
	alice.tell(report("ci-ok", "failure", nil))
	g.refusesMerge(`Required status check "ci-ok" has failed.`)

	if r := bob.do(http.MethodPost, run+"/rerun-failed-jobs", ""); r.status != http.StatusCreated {
		t.Fatalf("re-running: %d %s", r.status, r.body)
	}
	g.refusesMerge(`Required status check "ci-ok" is expected.`)
	jobs("run again", "changes success", "frontend skipped", "backend queued")
	alice.tell(report("backend", "success", nil))
	jobs("it passes", "changes success", "frontend skipped", "backend success", "ci-ok skipped")
	if alice.object(alice.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)["merged"] != true {
		t.Error("not merged with its check skipped")
	}
}
