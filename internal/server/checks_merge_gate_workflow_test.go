package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerGatesMergeOnChecks follows a merge bot polling REST's combined
// commit status and an App's check runs on the PR head. A required signal can
// veto a merge over either API even when the other signal is green. An optional
// failure is unstable, and under a strict rule a base update makes even a green
// head fall behind. Updating the branch requires fresh CI on the new head.
//
// Sources: https://docs.github.com/en/repositories/configuring-branches-and-merges-in-your-repository/managing-protected-branches/about-protected-branches#require-status-checks-before-merging
// and https://docs.github.com/en/rest/pulls/pulls#merge-a-pull-request.
// The states and rule-specific refusals are believed (C7), not live evidence.
func TestConsumerGatesMergeOnChecks(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, admin := alice, alice
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	id, number, head := openApproved(alice, bob, "checks-merge-gate")
	g := checksMergeGate{client: alice, ci: checkRunWriter(alice), id: id, number: number, head: head}

	g.poll("before the rule", checkGateView{"CLEAN", "pending", "", ""})
	rule := []eventlog.Draft{eventlog.By(world.Owner, prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "integration"}}}}})}
	admin.object(admin.tell(rule...), http.StatusOK)
	g.poll("nothing reported", checkGateView{"BLOCKED", "pending", "", ""})

	g.postStatus("ci/build", "success")
	run := g.createRun(`"status":"queued"`)
	g.poll("required run queued", checkGateView{"BLOCKED", "success", "queued", ""})
	g.refusesMerge(`Required status check "integration" is in progress.`)
	g.completeRun(run, "failure")
	g.poll("required run failed", checkGateView{"BLOCKED", "success", "completed", "failure"})
	g.refusesMerge(`Required status check "integration" has failed.`)
	g.completeRun(run, "success")

	g.postStatus("ci/build", "pending")
	g.poll("required status pending", checkGateView{"BLOCKED", "pending", "completed", "success"})
	g.refusesMerge(`Required status check "ci/build" is in progress.`)
	g.postStatus("ci/build", "failure")
	g.poll("required status failed", checkGateView{"BLOCKED", "failure", "completed", "success"})
	g.refusesMerge(`Required status check "ci/build" has failed.`)
	g.postStatus("ci/build", "success")

	g.postStatus("ci/lint", "failure")
	g.poll("only optional status failed", checkGateView{"UNSTABLE", "failure", "completed", "success"})
	g.postStatus("ci/lint", "success")
	g.poll("all green", checkGateView{"CLEAN", "success", "completed", "success"})

	admin.object(admin.do(http.MethodPut, "/repos/acme/api/contents/checks-gate-base.txt",
		`{"message":"Advance the base","content":"YmFzZQo=","branch":"main"}`), http.StatusCreated)
	g.poll("green but behind", checkGateView{"BEHIND", "success", "completed", "success"})
	g.head = g.updateHead(bob)
	g.poll("new head needs CI again", checkGateView{"BLOCKED", "pending", "", ""})
	g.postStatus("ci/build", "success")
	g.createRun(`"status":"completed","conclusion":"success"`)
	g.poll("new head green", checkGateView{"CLEAN", "success", "completed", "success"})
	g.merge()
}

// An incomplete required check still blocks when it goes stale, but the
// refusal must switch from "in progress" to "has failed" over both APIs.
func TestStaleRequiredRunRefusesMerge(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, admin := alice, alice
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	id, number, head := openApproved(alice, bob, "stale-required-run")
	g := checksMergeGate{client: alice, ci: checkRunWriter(alice), id: id, number: number, head: head}
	rule := []eventlog.Draft{eventlog.By(world.Owner, prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "integration"}}}}})}
	admin.object(admin.tell(rule...), http.StatusOK)
	g.createRun(`"status":"queued"`)
	g.refusesMerge(`Required status check "integration" is in progress.`)

	advance := fmt.Sprintf(`{"advance":%q}`, prdomain.CheckRunStaleAfter.String())
	admin.object(admin.do(http.MethodPost, "/__control/clock", advance), http.StatusOK)
	g.poll("required run stale", checkGateView{"BLOCKED", "pending", "completed", "stale"})
	g.refusesMerge(`Required status check "integration" has failed.`)
}

type checksMergeGate struct {
	client, ci lifecycleClient
	id, head   string
	number     int
}

func (g checksMergeGate) pullPath() string { return fmt.Sprintf("/repos/acme/api/pulls/%d", g.number) }

func (g checksMergeGate) postStatus(context, state string) {
	g.client.t.Helper()
	body := fmt.Sprintf(`{"context":%q,"state":%q}`, context, state)
	g.client.object(g.client.do(http.MethodPost, "/repos/acme/api/statuses/"+g.head, body), http.StatusCreated)
}

func (g checksMergeGate) createRun(fields string) int64 {
	g.client.t.Helper()
	body := fmt.Sprintf(`{"name":"integration","head_sha":%q,%s}`, g.head, fields)
	var run workflowCheckRun
	readerDecode(g.client.t, g.ci.do(http.MethodPost, checkRunsPath, body), http.StatusCreated, &run)
	if run.ID <= 0 {
		g.client.t.Fatalf("CI did not get a run ID: %+v", run)
	}
	return run.ID
}

func (g checksMergeGate) completeRun(id int64, conclusion string) {
	g.client.t.Helper()
	body := fmt.Sprintf(`{"status":"completed","conclusion":%q}`, conclusion)
	g.ci.object(g.ci.do(http.MethodPatch, checkRunPath(id), body), http.StatusOK)
}

type checkGateView struct {
	mergeState, combinedStatus, runStatus, runConclusion string
}

func (g checksMergeGate) poll(phase string, want checkGateView) {
	g.client.t.Helper()
	pull := g.client.object(g.client.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)
	if pull["state"] != "open" || pull["merged"] != false || asObject(pull["head"])["sha"] != g.head {
		g.client.t.Fatalf("%s: expected PR open and unmerged at %s: %v", phase, g.head, pull)
	}
	if state := pull["mergeable_state"]; state != strings.ToLower(want.mergeState) {
		g.client.t.Fatalf("%s: REST mergeable_state = %v, want %s", phase, state, strings.ToLower(want.mergeState))
	}
	g.wantGraphQLState(phase, want.mergeState)

	combined := g.client.object(g.client.do(http.MethodGet, "/repos/acme/api/commits/"+g.head+"/status", ""), http.StatusOK)
	if combined["state"] != want.combinedStatus || combined["sha"] != g.head {
		g.client.t.Fatalf("%s: combined status = %v at %v, want %s at %s", phase, combined["state"], combined["sha"], want.combinedStatus, g.head)
	}
	runs := readCheckRuns(g.client, g.head, "", 0)
	if want.runStatus == "" {
		if len(runs) != 0 {
			g.client.t.Fatalf("%s: no check runs expected, got %+v", phase, runs)
		}
		return
	}
	if len(runs) != 1 || runs[0].HeadSHA != g.head || runs[0].Name != "integration" || runs[0].App.Slug != world.CIApp ||
		runs[0].Status != want.runStatus || runs[0].Conclusion != want.runConclusion {
		g.client.t.Fatalf("%s: check runs = %+v, want CI's integration on %s: %s/%s", phase, runs, g.head, want.runStatus, want.runConclusion)
	}
}

func (g checksMergeGate) wantGraphQLState(phase, want string) {
	g.client.t.Helper()
	var data struct {
		Repository struct {
			PullRequest struct{ HeadRefOid, MergeStateStatus, State string }
		}
	}
	g.client.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%d) { headRefOid mergeStateStatus state } } }`, g.number), &data)
	if pr := data.Repository.PullRequest; pr.HeadRefOid != g.head || pr.MergeStateStatus != want || pr.State != "OPEN" {
		g.client.t.Fatalf("%s: GraphQL pull request = %+v, want OPEN at %s with mergeStateStatus %s", phase, pr, g.head, want)
	}
}

func (g checksMergeGate) mainSHA() string {
	g.client.t.Helper()
	ref := g.client.object(g.client.do(http.MethodGet, "/repos/acme/api/git/ref/heads/main", ""), http.StatusOK)
	sha, _ := asObject(ref["object"])["sha"].(string)
	if len(sha) != 40 {
		g.client.t.Fatalf("main ref has no SHA: %v", ref)
	}
	return sha
}

func (g checksMergeGate) refusesMerge(want string) {
	g.client.t.Helper()
	base := g.mainSHA()
	rest := g.client.object(g.client.do(http.MethodPut, g.pullPath()+"/merge", fmt.Sprintf(`{"sha":%q}`, g.head)), http.StatusMethodNotAllowed)
	if rest["message"] != want {
		g.client.t.Fatalf("REST refusal should say %q: %v", want, rest)
	}
	query := fmt.Sprintf(`mutation { mergePullRequest(input: {pullRequestId:%q,expectedHeadOid:%q}) { pullRequest { merged } } }`, g.id, g.head)
	var out struct {
		Data   struct{ MergePullRequest *json.RawMessage }
		Errors []struct {
			Type, Message string
			Path          []string
		}
	}
	readerDecode(g.client.t, g.client.do(http.MethodPost, "/graphql", fmt.Sprintf(`{"query":%q}`, query)), http.StatusOK, &out)
	if len(out.Errors) != 1 || out.Errors[0].Type != "UNPROCESSABLE" || !slices.Equal(out.Errors[0].Path, []string{"mergePullRequest"}) ||
		out.Errors[0].Message != want || out.Data.MergePullRequest != nil {
		g.client.t.Fatalf("GraphQL refusal should say %q: %+v", want, out)
	}
	if got := g.mainSHA(); got != base {
		g.client.t.Fatalf("a refused merge moved main from %s to %s", base, got)
	}
	if r := g.client.do(http.MethodGet, g.pullPath()+"/merge", ""); r.status != http.StatusNotFound {
		g.client.t.Fatalf("a refused merge changed the PR: HTTP %d: %s", r.status, r.body)
	}
}

func (g checksMergeGate) updateHead(reviewer lifecycleClient) string {
	g.client.t.Helper()
	g.client.object(g.client.do(http.MethodPut, g.pullPath()+"/update-branch", fmt.Sprintf(`{"expected_head_sha":%q}`, g.head)), http.StatusAccepted)
	pull := g.client.object(g.client.do(http.MethodGet, g.pullPath(), ""), http.StatusOK)
	head, _ := asObject(pull["head"])["sha"].(string)
	if len(head) != 40 || head == g.head {
		g.client.t.Fatalf("updating the branch should advance head from %s, got %q", g.head, head)
	}
	// The base world's review rule dismisses Bob's old approval on head movement.
	reviewer.object(reviewer.do(http.MethodPost, g.pullPath()+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	return head
}

func (g checksMergeGate) merge() {
	g.client.t.Helper()
	merged := g.client.object(g.client.do(http.MethodPut, g.pullPath()+"/merge", fmt.Sprintf(`{"sha":%q}`, g.head)), http.StatusOK)
	if merged["merged"] != true || merged["sha"] != g.mainSHA() {
		g.client.t.Fatalf("ready merge should advance main to the reported merge commit: %v", merged)
	}
	var data struct {
		Repository struct {
			PullRequest struct {
				State       string
				Merged      bool
				MergeCommit struct{ Oid string }
			}
		}
	}
	g.client.graphql(fmt.Sprintf(`{ repository(owner:"acme",name:"api") { pullRequest(number:%d) { state merged mergeCommit { oid } } } }`, g.number), &data)
	if pr := data.Repository.PullRequest; !pr.Merged || pr.State != "MERGED" || pr.MergeCommit.Oid != merged["sha"] {
		g.client.t.Fatalf("GraphQL does not see the REST merge %v: %+v", merged, pr)
	}
}
