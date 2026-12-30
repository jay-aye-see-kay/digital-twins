package agreement

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// TestMergeQueueWritesReadBackAcrossAPIs (card 257): alice queues two pull requests
// with enqueuePullRequest, takes one out with dequeuePullRequest and queues it again,
// and the checks reported on their groups land the front one and throw the other out,
// which is then queued by an asynchronous merge, and by auto-merge.
// After each step the pull requests, their timelines, and the repository's refs
// agree through both APIs for every kind of viewer, and the queue's
// configuration is what REST says of the branch's rule.
func TestMergeQueueWritesReadBackAcrossAPIs(t *testing.T) { //nolint:funlen,gocognit // one queue, step by step
	t.Parallel()
	w := newIssueWriter(t)
	push := func(branch, from string) []eventlog.Draft {
		return []eventlog.Draft{eventlog.By("alice", prdomain.CommitsPushed{Repo: "acme/api", Branch: branch, From: from, Commits: []prdomain.PushedCommit{{Message: "Add " + branch, Files: []prdomain.File{{Path: branch + ".txt", Content: "x\n"}}}}})}
	}
	opened := `{"actor":"alice","type":"pr_opened","payload":{"repo":"acme/api","title":"In line","base":"line","head":%q}}` + "\n"
	w.en.appendEvents(push("line", "main") + push("one", "line") + push("two", "line") + fmt.Sprintf(opened, "one") + fmt.Sprintf(opened, "two"))
	pulls := readCast(w.en).pulls
	pulls = pulls[len(pulls)-2:]
	ids := make([]string, len(pulls))
	report := func(sha any, state string) {
		t.Helper()
		w.send("a check", http.MethodPost, fmt.Sprintf("/repos/acme/api/statuses/%v", sha), `{"context":"ci","state":"`+state+`"}`, http.StatusCreated)
	}
	for i, subject := range pulls {
		p := w.send("the pull request", http.MethodGet, pullREST(subject, ""), "", http.StatusOK)
		ids[i] = str(p["node_id"])
		report(obj(p["head"])["sha"], "success")
	}
	w.en.appendEvents(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "line", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/line"}, Rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci"}}}, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 3, MaxMerge: 4, CheckTimeout: 60}}}}))

	agree := func() {
		t.Helper()
		who := []string{"owen", "alice", "dana", "erin", ""}
		for _, subject := range pulls {
			for _, e := range []string{"pull request", "pull request as an issue", "pull request timeline"} {
				entityAgrees(t, w.en, entityNamed(t, e), subject, who...)
			}
		}
		for _, e := range []string{"repository refs", "repository pull requests"} {
			entityAgrees(t, w.en, entityNamed(t, e), "acme/api", who...)
		}
	}
	mutate := func(mutation, input string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.alice, fmt.Sprintf(`mutation { %s(input: {%s}) { mergeQueueEntry { state position } } }`, mutation, input))
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", mutation, g.raw)
		}
		return obj(obj(g.data[mutation])["mergeQueueEntry"])
	}
	// group is the commit of a pull request's group, which REST has as the tip of
	// the queue's branch, named after its parent.
	group := func(i int) any {
		t.Helper()
		g := w.cl.graphql(w.alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { number mergeQueueEntry { headCommit { oid } baseCommit { oid } } } } }`, ids[i]))
		n := obj(g.data["node"])
		head, base := pathOf(n, "mergeQueueEntry.headCommit.oid"), pathOf(n, "mergeQueueEntry.baseCommit.oid")
		ref := w.send("the group", http.MethodGet, fmt.Sprintf("/repos/acme/api/git/ref/heads/gh-readonly-queue/line/pr-%v-%v", n["number"], base), "", http.StatusOK)
		if sha := obj(ref["object"])["sha"]; sha != head {
			t.Errorf("the group of %s: GraphQL %v, REST %v", pulls[i], head, sha)
		}
		return head
	}

	rules := w.cl.get(w.alice, "/repos/acme/api/rules/branches/line")
	var rest map[string]any
	for _, r := range list(rules.body) {
		if obj(r)["type"] == "merge_queue" {
			rest = obj(obj(r)["parameters"])
		}
	}
	gql := obj(pathOf(w.cl.graphql(w.alice, `{ repository(owner: "acme", name: "api") { mergeQueue(branch: "line") { configuration {
		checkResponseTimeout maximumEntriesToBuild maximumEntriesToMerge mergeMethod mergingStrategy minimumEntriesToMerge minimumEntriesToMergeWaitTime } } } }`).data, "repository.mergeQueue.configuration"))
	for key, field := range map[string]string{
		"check_response_timeout_minutes": "checkResponseTimeout", "max_entries_to_build": "maximumEntriesToBuild", "max_entries_to_merge": "maximumEntriesToMerge",
		"merge_method": "mergeMethod", "grouping_strategy": "mergingStrategy", "min_entries_to_merge": "minimumEntriesToMerge", "min_entries_to_merge_wait_minutes": "minimumEntriesToMergeWaitTime",
	} {
		if rest[key] == nil || rest[key] != gql[field] {
			t.Errorf("%s: REST %v, GraphQL %v", key, rest[key], gql[field])
		}
	}

	for i, id := range ids {
		if e := mutate("enqueuePullRequest", fmt.Sprintf(`pullRequestId: %q`, id)); e["state"] != "QUEUED" || e["position"] != float64(i+1) {
			t.Errorf("queued %s: %v", pulls[i], e)
		}
	}
	agree()
	mutate("dequeuePullRequest", fmt.Sprintf(`id: %q`, ids[0]))
	mutate("enqueuePullRequest", fmt.Sprintf(`pullRequestId: %q`, ids[0]))
	agree()
	front, behind := group(1), group(0)
	report(front, "success")
	report(behind, "failure")
	agree()
	for i, merged := range []bool{false, true} {
		if p := w.send("the outcome", http.MethodGet, pullREST(pulls[i], ""), "", http.StatusOK); p["merged"] != merged || merged && p["merge_commit_sha"] != front {
			t.Errorf("%s: merged %v at %v", pulls[i], p["merged"], p["merge_commit_sha"])
		}
	}

	// Again by the two other ways in (card 259): REST's asynchronous merge, and
	// auto-merge, which waits for the head's check.
	queued := func(want bool) {
		t.Helper()
		g := w.cl.graphql(w.alice, fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { isInMergeQueue } } }`, ids[0]))
		if obj(g.data["node"])["isInMergeQueue"] != want {
			t.Errorf("%s queued: %s, want %v", pulls[0], g.raw, want)
		}
		agree()
	}
	w.en.appendEvents(eventlog.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", RepoSettingsChange: orgdomain.RepoSettingsChange{AllowAutoMerge: new(true)}}))
	report(behind, "pending") // the clock stands still, so its new group is this very commit
	async := pullREST(pulls[0], "") + "/merge-async"
	uuid := obj(w.send("merge async", http.MethodPut, async, `{}`, http.StatusAccepted)["details"])["uuid"]
	if r := w.send("the result", http.MethodGet, fmt.Sprintf("%s/%v", async, uuid), "", http.StatusOK); r["status"] != "enqueued" {
		t.Errorf("the result: %v", r)
	}
	queued(true)
	mutate("dequeuePullRequest", fmt.Sprintf(`id: %q`, ids[0]))
	head := obj(w.send("the pull request", http.MethodGet, pullREST(pulls[0], ""), "", http.StatusOK)["head"])["sha"]
	report(head, "pending")
	if g := w.cl.graphql(w.alice, fmt.Sprintf(`mutation { enablePullRequestAutoMerge(input: {pullRequestId: %q}) { clientMutationId } }`, ids[0])); len(g.errors) > 0 {
		t.Fatalf("auto-merge: %s", g.raw)
	}
	queued(false)
	report(head, "success")
	queued(true)
}
