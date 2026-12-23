package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerAutoMerges is an ordinary client workflow over the real HTTP server
// (not a fidelity recording): gh's `pr merge --auto`. Main needs an approval and
// the check ci/build. alice asks for a squash of her pull request; the approval
// and the check arrive, from others, and it is merged, by her, as she asked: both
// APIs and git say so. Then bob asks for dana's, from her fork, and her next push
// disables it, so meeting the rule merges nothing. The log saved after all that
// loads as the same world, with the one merge.
//
// Sources: "Automatically merging a pull request",
// https://docs.github.com/en/pull-requests/collaborating-with-pull-requests/incorporating-changes-from-a-pull-request/automatically-merging-a-pull-request
// (who is the merger, and the push that disables it). Nothing is captured.
func TestConsumerAutoMerges(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	bob, dana, owen := alice, alice, alice
	bob.token, dana.token, owen.token = world.Token(world.Bob), world.Token(world.Dana), world.Token(world.Owner)
	owen.object(owen.do(http.MethodPatch, "/repos/acme/api", `{"allow_auto_merge":true}`), http.StatusOK)
	owen.object(owen.do(http.MethodPut, "/repos/acme/api/branches/main/protection",
		`{"required_pull_request_reviews":{"required_approving_review_count":1},"required_status_checks":{"strict":false,"contexts":["ci/build"]},"enforce_admins":false,"restrictions":null}`), http.StatusOK)

	alice.pushBranch("auto")
	remote := strings.Replace(alice.srv.URL, "://", "://x-access-token:"+alice.token+"@", 1) + "/acme/api.git"
	dir := t.TempDir()
	was := runGit(t, dir, "ls-remote", remote, "refs/heads/main")
	pull := alice.object(alice.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Add gh.txt","base":"main","head":"auto"}`), http.StatusCreated)
	path := fmt.Sprintf("/repos/acme/api/pulls/%v", pull["number"])
	enabled := alice.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: "%v", mergeMethod: SQUASH, commitHeadline: "Add gh.txt, once built"}) { pullRequest { ...auto } } }`, pull["node_id"]))
	want := autoMergeView{State: "OPEN", MergeStateStatus: "BLOCKED", CanDisable: true}
	want.AutoMergeRequest = &autoMergeRequestView{MergeMethod: "SQUASH", CommitHeadline: "Add gh.txt, once built"}
	want.AutoMergeRequest.EnabledBy.Login = world.Alice
	if !reflect.DeepEqual(enabled, want) {
		t.Fatalf("enabled: %+v, want %+v", enabled, want)
	}
	rest := asObject(alice.object(alice.do(http.MethodGet, path, ""), http.StatusOK)["auto_merge"])
	if asObject(rest["enabled_by"])["login"] != world.Alice || rest["merge_method"] != "squash" || rest["commit_title"] != "Add gh.txt, once built" || rest["commit_message"] != nil {
		t.Errorf("REST's auto_merge: %v", rest)
	}

	bob.object(bob.do(http.MethodPost, path+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	if p := alice.object(alice.do(http.MethodGet, path, ""), http.StatusOK); p["merged"] != false {
		t.Fatalf("merged without its check: %v", p)
	}
	status := func(sha any) {
		t.Helper()
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("/repos/acme/api/statuses/%v", sha), `{"context":"ci/build","state":"success"}`), http.StatusCreated)
	}
	status(asObject(pull["head"])["sha"])

	merged := alice.object(alice.do(http.MethodGet, path, ""), http.StatusOK)
	if merged["merged"] != true || asObject(merged["merged_by"])["login"] != world.Alice || asObject(merged["auto_merge"])["merge_method"] != "squash" {
		t.Fatalf("once built: merged %v, by %v, auto_merge %v", merged["merged"], merged["merged_by"], merged["auto_merge"])
	}
	commit := asObject(alice.object(alice.do(http.MethodGet, fmt.Sprintf("/repos/acme/api/commits/%v", merged["merge_commit_sha"]), ""), http.StatusOK)["commit"])
	if commit["message"] != "Add gh.txt, once built" {
		t.Errorf("the squash's message: %q", commit["message"])
	}
	var data struct {
		Node struct {
			MergedBy      struct{ Login string }
			MergeCommit   struct{ Oid string }
			TimelineItems struct {
				Nodes []struct {
					Typename string `json:"__typename"`
					Actor    struct{ Login string }
				}
			}
		}
	}
	alice.graphql(fmt.Sprintf(`{ node(id: "%v") { ... on PullRequest { mergedBy { login } mergeCommit { oid } timelineItems(last: 3) { nodes { __typename ... on AutoSquashEnabledEvent { actor { login } } ... on MergedEvent { actor { login } } ... on ClosedEvent { actor { login } } } } } } }`, pull["node_id"]), &data)
	items := make([]string, 0, len(data.Node.TimelineItems.Nodes))
	for _, n := range data.Node.TimelineItems.Nodes {
		items = append(items, n.Typename+" "+n.Actor.Login)
	}
	if data.Node.MergedBy.Login != world.Alice || data.Node.MergeCommit.Oid != merged["merge_commit_sha"] || !slices.Equal(items, []string{"PullRequestReview ", "MergedEvent alice", "ClosedEvent alice"}) {
		t.Errorf("GraphQL: %+v, last items %q", data.Node, items)
	}
	if now := runGit(t, dir, "ls-remote", remote, "refs/heads/main"); now == was || !strings.HasPrefix(now, fmt.Sprint(merged["merge_commit_sha"])) {
		t.Errorf("git's main is %s (was %s), REST's merge %v", now, was, merged["merge_commit_sha"])
	}

	fork := forkedPullLosesAutoMerge(t, bob, dana, status)
	saved := alice.do(http.MethodGet, "/_twin/events", "").body
	if n := strings.Count(saved, `"type":"pr_merged"`) - strings.Count(string(world.BaseJSONL()), `"type":"pr_merged"`); n != 1 {
		t.Errorf("%d merges in the saved log, want 1", n)
	}
	now, err := time.Parse(time.RFC3339, fmt.Sprint(alice.object(alice.do(http.MethodGet, "/_twin/clock", ""), http.StatusOK)["now"]))
	if err != nil {
		t.Fatal(err)
	}
	again := serveEventsAs(t, alice.srv.URL, []byte(saved), now)
	if again.do(http.MethodGet, "/_twin/events", "", "").body != saved {
		t.Error("the saved log loads as another")
	}
	for _, path := range []string{path, fork, "/repos/acme/api/pulls?state=all", "/repos/acme/api/commits"} {
		if was, is := alice.do(http.MethodGet, path, "").body, strings.ReplaceAll(again.do(http.MethodGet, path, alice.token, "").body, again.srv.URL, alice.srv.URL); is != was {
			t.Errorf("%s, loaded again:\n%s\nwas\n%s", path, is, was)
		}
	}
}

// forkedPullLosesAutoMerge has bob enable auto-merge on a pull request from dana's
// fork, which her push disables: with the rule met, it stays open. Its path.
func forkedPullLosesAutoMerge(t *testing.T, bob, dana lifecycleClient, status func(any)) string {
	t.Helper()
	dana.object(dana.do(http.MethodPost, "/repos/acme/api/forks", `{"default_branch_only":true}`), http.StatusAccepted)
	put := func(file string) {
		t.Helper()
		dana.object(dana.do(http.MethodPut, "/repos/dana/api/contents/"+file, `{"message":"Add `+file+`","content":"eAo=","branch":"main"}`), http.StatusCreated)
	}
	put("theirs.txt")
	pull := dana.object(dana.do(http.MethodPost, "/repos/acme/api/pulls", `{"title":"Theirs","base":"main","head":"dana:main","maintainer_can_modify":true}`), http.StatusCreated)
	path := fmt.Sprintf("/repos/acme/api/pulls/%v", pull["number"])
	if on := bob.autoMerge(fmt.Sprintf(`mutation { answer: enablePullRequestAutoMerge(input: {pullRequestId: "%v"}) { pullRequest { ...auto } } }`, pull["node_id"])); on.AutoMergeRequest == nil || on.AutoMergeRequest.MergeMethod != "MERGE" {
		t.Fatalf("enabled: %+v", on)
	}
	put("more.txt")
	now := bob.object(bob.do(http.MethodGet, path, ""), http.StatusOK)
	bob.object(bob.do(http.MethodPost, path+"/reviews", `{"event":"APPROVE"}`), http.StatusOK)
	status(asObject(now["head"])["sha"])
	var data struct {
		Node struct {
			State, MergeStateStatus string
			TimelineItems           struct{ Nodes []struct{ Reason string } }
		}
	}
	bob.graphql(fmt.Sprintf(`{ node(id: "%v") { ... on PullRequest { state mergeStateStatus timelineItems(last: 1, itemTypes: [AUTO_MERGE_DISABLED_EVENT]) { nodes { ... on AutoMergeDisabledEvent { reason } } } } } }`, pull["node_id"]), &data)
	if off := data.Node.TimelineItems.Nodes; now["auto_merge"] != nil || data.Node.State != "OPEN" || data.Node.MergeStateStatus != "CLEAN" || len(off) != 1 || off[0].Reason != "Head branch was pushed to by a user without write access" {
		t.Errorf("after dana's push: auto_merge %v, then %+v", now["auto_merge"], data.Node)
	}
	return path
}

type autoMergeRequestView struct {
	EnabledBy                   struct{ Login string }
	MergeMethod, CommitHeadline string
}

type autoMergeView struct {
	State, MergeStateStatus string
	CanDisable              bool
	AutoMergeRequest        *autoMergeRequestView
}

// autoMerge runs a mutation whose answer is aliased, and is its pull request.
func (c lifecycleClient) autoMerge(mutation string) autoMergeView {
	c.t.Helper()
	var data struct {
		Answer struct{ PullRequest autoMergeView }
	}
	c.graphql(mutation+` fragment auto on PullRequest { state mergeStateStatus canDisable: viewerCanDisableAutoMerge autoMergeRequest { enabledBy { login } mergeMethod commitHeadline } }`, &data)
	return data.Answer.PullRequest
}

// TestAutoMergeWebhooks: an App hears auto-merge enabled, disabled by someone, with
// why, and the merge it makes; the disabling GitHub does itself is withheld, as who
// it names as the sender isn't documented.
//
// Source: https://docs.github.com/en/webhooks/webhook-events-and-payloads#pull_request
func TestAutoMergeWebhooks(t *testing.T) {
	t.Parallel()
	h := newPullHooks(t, world.ReviewerHookURL)
	tell(t, h.f, ownerEvent("repo_settings_changed", `{"repo":"acme/ledger","allow_auto_merge":true}`)+"\n"+
		ownerEvent("branch_protection_rule_created", `{"repo":"acme/ledger","pattern":"main","rule":{"checks":{"required":[{"context":"ci"}]}}}`))
	id := fmt.Sprint(h.pull(world.RepoLedger, 1)["node_id"])
	enable := func() {
		h.mutate(`enablePullRequestAutoMerge(input: {pullRequestId: "` + id + `", mergeMethod: SQUASH})`)
	}
	state := func(state string) func() {
		return func() {
			h.rest(world.Alice, http.MethodPatch, ledgerAPI+"/pulls/1", `{"state":"`+state+`"}`)
		}
	}
	for _, step := range []struct {
		name   string
		do     func()
		want   []string
		reason any // of the last delivery's body
	}{
		{"enabled", enable, []string{"auto_merge_enabled"}, nil},
		{"enabled again", enable, nil, nil},
		{"disabled", func() { h.mutate(`disablePullRequestAutoMerge(input: {pullRequestId: "` + id + `"})`) }, []string{"auto_merge_disabled"}, "Manually disabled by user"},
		{"enabled", enable, []string{"auto_merge_enabled"}, nil},
		{"a draft", func() { h.mutate(`convertPullRequestToDraft(input: {pullRequestId: "` + id + `"})`) }, []string{"converted_to_draft", "auto_merge_disabled W72"}, nil},
		{"ready", func() { h.mutate(`markPullRequestReadyForReview(input: {pullRequestId: "` + id + `"})`) }, []string{"ready_for_review"}, nil},
		{"enabled", enable, []string{"auto_merge_enabled"}, nil},
		{"closed", state("closed"), []string{"closed", "auto_merge_disabled W72"}, nil},
		{"reopened", state("open"), []string{"reopened"}, nil},
		{"enabled", enable, []string{"auto_merge_enabled"}, nil},
		{"checked", func() {
			sha := asObject(h.pull(world.RepoLedger, 1)["head"])["sha"]
			h.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/statuses/%v", ledgerAPI, sha), `{"context":"ci","state":"success"}`)
		}, []string{"closed"}, nil},
	} {
		got := h.after(step.do)
		ok := len(got) == len(step.want)
		for i := 0; ok && i < len(got); i++ {
			action, reason, withheld := strings.Cut(step.want[i], " ")
			ok = got[i].Action == action && (got[i].State == "withheld") == withheld && strings.Contains(got[i].Reason, reason)
		}
		if !ok {
			t.Fatalf("%s: %q, want %q", step.name, briefs(t, got), step.want)
		}
		if len(got) == 0 || got[len(got)-1].State == "withheld" {
			continue
		}
		body := decodeBody(t, got[len(got)-1])
		pull := asObject(body["pull_request"])
		if auto := asObject(pull["auto_merge"]); body["reason"] != step.reason || asObject(body["sender"])["login"] != world.Alice || (auto != nil) != strings.HasPrefix(step.name, "enabled") && step.name != "checked" {
			t.Errorf("%s: sender %v, reason %v, auto_merge %v", step.name, asObject(body["sender"])["login"], body["reason"], auto)
		}
		if step.name == "checked" && (pull["merged"] != true || asObject(pull["merged_by"])["login"] != world.Alice) {
			t.Errorf("the merge's delivery: merged %v by %v", pull["merged"], pull["merged_by"])
		}
	}
	checkWebhookReplay(t, h.f)
}
