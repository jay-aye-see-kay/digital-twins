package server

import (
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/gittest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// protectionQueue is the event that turns on "Require merge queue" in the protection
// rule of acme/api's main, as an owner does on the web page. minutes is its timeout.
func protectionQueue(minutes int, admins bool) string {
	return eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, EnforceAdmins: admins, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: minutes}}})
}

// TestConsumerLandsThroughProtectionsQueue is an ordinary client workflow over the real
// HTTP server (not a fidelity recording). An owner has turned on "Require merge queue" in
// main's protection rule, on the web page, so neither API shows it there; a client finds
// the queue as it would a ruleset's. A writer's merge and push are refused in
// protection's words. Two pull requests are queued, one over each API, and land
// together. The owner, whom the rule doesn't include, merges a third past the queue, and
// the one that waited is built again. No API can change the rule, but one can delete it,
// and the queue goes with it.
//
// Source: "Managing a merge queue", docs/merge-queue.md#turning-it-on. Nothing is
// captured.
func TestConsumerLandsThroughProtectionsQueue(t *testing.T) { //nolint:funlen,gocognit // one workflow, step by step
	t.Parallel()
	gittest.Require(t)
	alice := newGitClient(t)
	bob, owen := alice, alice
	bob.token, owen.token = world.Token(world.Bob), world.Token(world.Owner)
	const api, rule = "/repos/acme/api", "/repos/acme/api/branches/main/protection"
	alice.object(alice.tell(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, EnforceAdmins: false, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60}}})), http.StatusOK)

	tip := func() string {
		t.Helper()
		return fmt.Sprint(asObject(alice.object(alice.do(http.MethodGet, api+"/git/ref/heads/main", ""), http.StatusOK)["object"])["sha"])
	}
	report := func(sha any) {
		t.Helper()
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("%s/statuses/%v", api, sha), `{"context":"test","state":"success"}`), http.StatusCreated)
	}
	groups := func() map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, ref := range alice.list(alice.do(http.MethodGet, api+"/git/matching-refs/heads/gh-readonly-queue/main/", "")) {
			number, _, _ := strings.Cut(strings.TrimPrefix(fmt.Sprint(ref["ref"]), "refs/heads/gh-readonly-queue/main/pr-"), "-")
			out[number] = fmt.Sprint(asObject(ref["object"])["sha"])
		}
		return out
	}
	main := tip()
	pulls := make([]map[string]any, 4)
	for i := range pulls {
		branch := fmt.Sprintf("protected-%d", i)
		alice.object(alice.do(http.MethodPost, api+"/git/refs", `{"ref":"refs/heads/`+branch+`","sha":"`+main+`"}`), http.StatusCreated)
		alice.object(alice.do(http.MethodPut, api+"/contents/"+branch+".txt", `{"message":"Add `+branch+`","content":"eAo=","branch":"`+branch+`"}`), http.StatusCreated)
		pulls[i] = alice.object(alice.do(http.MethodPost, api+"/pulls", `{"title":"Add `+branch+`","base":"main","head":"`+branch+`"}`), http.StatusCreated)
		bob.object(bob.do(http.MethodPost, fmt.Sprintf("%s/pulls/%v/reviews", api, pulls[i]["number"]), `{"event":"APPROVE"}`), http.StatusOK)
		report(asObject(pulls[i]["head"])["sha"])
	}
	path := func(i int) string { return fmt.Sprintf("%s/pulls/%v", api, pulls[i]["number"]) }
	number := func(i int) string { return fmt.Sprint(pulls[i]["number"]) }

	// What says that there is a queue, and what doesn't.
	if r := owen.do(http.MethodGet, rule, ""); r.status != http.StatusOK || strings.Contains(r.body, "queue") {
		t.Errorf("the rule over REST: %d %s", r.status, r.body)
	}
	if rules := alice.list(alice.do(http.MethodGet, api+"/rules/branches/main", "")); len(rules) != 0 {
		t.Errorf("main's rules of rulesets: %v", rules)
	}
	var seen struct {
		Repository struct {
			MergeQueue struct {
				Configuration struct {
					MergeMethod, MergingStrategy string
					CheckResponseTimeout         int
				}
			}
			Ref struct {
				RefUpdateRule struct{ ViewerCanPush bool }
			}
		}
		Node struct{ IsMergeQueueEnabled, ViewerCanMergeAsAdmin bool }
	}
	look := fmt.Sprintf(`{ repository(owner: "acme", name: "api") { mergeQueue { configuration { mergeMethod mergingStrategy checkResponseTimeout } } ref(qualifiedName: "refs/heads/main") { refUpdateRule { viewerCanPush } } }
		node(id: "%v") { ... on PullRequest { isMergeQueueEnabled viewerCanMergeAsAdmin } } }`, pulls[0]["node_id"])
	alice.graphql(look, &seen)
	if c := seen.Repository.MergeQueue.Configuration; c.MergeMethod != "SQUASH" || c.MergingStrategy != "ALLGREEN" || c.CheckResponseTimeout == 0 || !seen.Node.IsMergeQueueEnabled || seen.Node.ViewerCanMergeAsAdmin || seen.Repository.Ref.RefUpdateRule.ViewerCanPush {
		t.Errorf("GraphQL, to a writer: %+v", seen)
	}

	// What it holds.
	const held = "Changes must be made through the merge queue"
	if r := alice.do(http.MethodPut, path(0)+"/merge", ""); alice.object(r, http.StatusMethodNotAllowed)["message"] != held {
		t.Errorf("a merge by hand: %d %s", r.status, r.body)
	}
	if _, errs := alice.graphqlVars(`mutation($id: ID!) { mergePullRequest(input: {pullRequestId: $id}) { clientMutationId } }`, map[string]any{"id": pulls[0]["node_id"]}); len(errs) != 1 || !strings.Contains(errs[0], `"`+held+`"`) || !strings.Contains(errs[0], "UNPROCESSABLE") {
		t.Errorf("a merge over GraphQL: %v", errs)
	}
	if r := alice.do(http.MethodPut, path(0)+"/merge-async", `{"merge_action":"direct_merge"}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, held) {
		t.Errorf("a direct merge, asynchronously: %d %s", r.status, r.body)
	}
	if r := alice.do(http.MethodPut, api+"/contents/direct.txt", `{"message":"Direct","content":"eAo=","branch":"main"}`); r.status != http.StatusConflict || !strings.Contains(r.body, held) || strings.Contains(r.body, "Repository rule") {
		t.Errorf("a file written to main: %d %s", r.status, r.body)
	}
	dir := t.TempDir()
	remote := strings.Replace(alice.srv.URL, "://", "://x-access-token:"+alice.token+"@", 1) + "/acme/api.git"
	runGit(t, dir, "clone", "--quiet", "--branch", "main", remote, ".")
	runGit(t, dir, "-c", "user.name=Alice", "-c", "user.email=alice@example.com", "commit", "--quiet", "--allow-empty", "--message", "Straight in")
	said := refusedPush(t, dir, []string{"GIT_CONFIG_GLOBAL=" + os.DevNull}, "origin", "HEAD:refs/heads/main")
	if want := "remote: error: GH006: Protected branch update failed for refs/heads/main.\nremote: error: " + held; !strings.HasPrefix(said, want) || !strings.Contains(said, "(protected branch hook declined)") {
		t.Errorf("a push says\n%s\nwant\n%s", said, want)
	}

	// In by both APIs, and landed as one.
	const enqueue = `mutation($id: ID!) { enqueuePullRequest(input: {pullRequestId: $id}) { mergeQueueEntry { position } } }`
	if _, errs := bob.graphqlVars(enqueue, map[string]any{"id": pulls[0]["node_id"]}); len(errs) > 0 {
		t.Fatalf("queued over GraphQL: %v", errs)
	}
	bob.object(bob.do(http.MethodPut, path(1)+"/merge-async", ""), http.StatusAccepted)
	if r := alice.do(http.MethodPut, path(0)+"/merge", ""); alice.object(r, http.StatusMethodNotAllowed)["message"] != "Pull Request is in the merge queue." {
		t.Errorf("a merge by hand of one queued: %d %s", r.status, r.body)
	}
	built := groups()
	report(built[number(1)])
	report(built[number(0)])
	if tip() != built[number(1)] || len(groups()) != 0 {
		t.Fatalf("main is at %s, want the second group's of %v; left %v", tip(), built, groups())
	}
	if p := alice.object(alice.do(http.MethodGet, path(0), ""), http.StatusOK); p["merged"] != true || p["merge_commit_sha"] != built[number(0)] || asObject(p["merged_by"])["login"] != world.Bob {
		t.Errorf("landed: %v at %v by %v", p["merged"], p["merge_commit_sha"], p["merged_by"])
	}

	// An admin gets past it, unless included.
	if _, errs := bob.graphqlVars(enqueue, map[string]any{"id": pulls[2]["node_id"]}); len(errs) > 0 {
		t.Fatalf("queued: %v", errs)
	}
	was := groups()[number(2)]
	alice.object(alice.tell(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, EnforceAdmins: true, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60}}})), http.StatusOK)
	if r := owen.do(http.MethodPut, path(3)+"/merge", `{"merge_method":"squash"}`); owen.object(r, http.StatusMethodNotAllowed)["message"] != held {
		t.Errorf("an admin's merge, included: %d %s", r.status, r.body)
	}
	if now := groups()[number(2)]; now != was {
		t.Errorf("the group is %s after another edit of the rule, want %s kept", now, was)
	}
	alice.object(alice.tell(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, EnforceAdmins: false, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: 60}}})), http.StatusOK)
	if r := owen.do(http.MethodPut, path(3)+"/merge-async", `{"merge_action":"direct_merge"}`); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "past a merge queue") {
		t.Errorf("an admin's direct merge that doesn't ask to bypass: %d %s", r.status, r.body)
	}
	owen.object(owen.do(http.MethodPut, path(3)+"/merge", `{"merge_method":"squash"}`), http.StatusOK)
	if now := groups()[number(2)]; now == was || now == "" {
		t.Errorf("the group after main moved under it: %q, was %s", now, was)
	}

	// The rule can't be written over an API (Q4), but can go.
	before := alice.written()
	for _, w := range [][3]string{
		{http.MethodPut, "", `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null}`},
		{http.MethodPatch, "/required_pull_request_reviews", `{"required_approving_review_count":1}`}, // as it is
		{http.MethodPatch, "/required_status_checks", `{"strict":true}`},
		{http.MethodDelete, "/required_status_checks", ""},
		{http.MethodPost, "/enforce_admins", ""},
		{http.MethodPost, "/required_signatures", ""},
	} {
		if r := owen.do(w[0], rule+w[1], w[2]); r.status != http.StatusNotImplemented || !strings.Contains(r.body, "(Q4)") {
			t.Errorf("%s %s: %d %s", w[0], w[1], r.status, r.body)
		}
	}
	var ruled struct {
		Repository struct {
			Ref struct{ BranchProtectionRule struct{ ID string } }
		}
	}
	owen.graphql(`{ repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/heads/main") { branchProtectionRule { id } } } }`, &ruled)
	if _, errs := owen.graphqlVars(`mutation($id: ID!) { updateBranchProtectionRule(input: {branchProtectionRuleId: $id, lockBranch: true}) { clientMutationId } }`, map[string]any{"id": ruled.Repository.Ref.BranchProtectionRule.ID}); len(errs) != 1 || !strings.Contains(errs[0], "NOT_IMPLEMENTED") || !strings.Contains(errs[0], "(Q4)") {
		t.Errorf("the rule written over GraphQL: %v", errs)
	}
	if alice.written() != before {
		t.Error("a refused write was recorded")
	}
	if r := owen.do(http.MethodDelete, rule, ""); r.status != http.StatusNoContent {
		t.Errorf("the rule deleted: %d %s", r.status, r.body)
	}
	events := alice.list(alice.do(http.MethodGet, strings.Replace(path(2), "/pulls/", "/issues/", 1)+"/timeline?per_page=100", ""))
	kinds := make([]string, 0, len(events))
	for _, e := range events {
		kinds = append(kinds, fmt.Sprint(e["event"]))
	}
	if len(groups()) != 0 || !slices.Equal(kinds[max(0, len(kinds)-2):], []string{"added_to_merge_queue", "removed_from_merge_queue"}) {
		t.Errorf("without the rule: groups %v, timeline %v", groups(), kinds)
	}
}

// TestProtectionQueueWebhooks is what an App is told of protection's own merge queue:
// the rule's merge_queue_enforcement_level, which is as strong as the rule's other
// settings; a pull request's group; and its way out once the rule is deleted. An edit
// that changes the queue's parameters alone shows in nothing the payload has (W62).
// Offline and believed, not a recording:
// https://docs.github.com/en/webhooks/webhook-events-and-payloads#branch_protection_rule
func TestProtectionQueueWebhooks(t *testing.T) { //nolint:funlen // one world, step by step
	t.Parallel()
	h := &queueHooks{pullHooks: newPullHooks(t, world.ReviewerHookURL)}
	h.token = h.register(landerApp, strings.Replace(landerMay, "{", `{"administration":"read",`, 1), `["branch_protection_rule","merge_group","pull_request"]`, world.ReviewerHookURL)
	number, head := h.open("queued", "queued.txt")
	h.report(head, "success")

	// rule is the one delivery about the rule that a step owes.
	rule := func(what string, step func()) deliveryJSON {
		t.Helper()
		seq := h.f.twin.Status().Seq
		step()
		owed := slices.DeleteFunc(owedAfter(t, h.f, seq), func(d deliveryJSON) bool { return d.App != landerApp || d.Event != "branch_protection_rule" })
		if len(owed) != 1 {
			t.Fatalf("%s: %d deliveries about the rule", what, len(owed))
		}
		return owed[0]
	}
	edit := func(minutes int, admins bool) func() {
		return func() {
			h.f.tell(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "test"}}}, EnforceAdmins: admins, MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Squash, Grouping: prdomain.AllGreen, MaxBuild: 5, MinMerge: 1, MinMergeWait: 5, MaxMerge: 5, CheckTimeout: minutes}}}))
		}
	}
	for _, c := range []struct {
		what   string
		step   func()
		level  string
		change bool // whether the payload has changes, of what the schema names
	}{
		{"turned on", edit(60, false), "non_admins", true},
		{"admins included", edit(60, true), "everyone", true},
	} {
		d := rule(c.what, c.step)
		if d.State == "withheld" {
			t.Fatalf("%s: %s", c.what, d.Reason)
		}
		body := decodeBody(t, d)
		if got := asObject(body["rule"])["merge_queue_enforcement_level"]; d.Action != "edited" || got != c.level {
			t.Errorf("%s: %s, level %v, want %s", c.what, d.Action, got, c.level)
		}
		if changes, ok := body["changes"]; ok != c.change || asObject(changes)["merge_queue_enforcement_level"] != nil {
			t.Errorf("%s: changes %v", c.what, changes)
		}
	}
	if d := rule("other parameters", edit(30, true)); d.State != "withheld" || !strings.Contains(d.Reason, "W62") {
		t.Errorf("other parameters: %s %s", d.State, d.Reason)
	}

	queue := func(step func()) []string {
		t.Helper()
		return slices.DeleteFunc(h.told(step), func(s string) bool {
			return strings.HasPrefix(s, "branch_protection_rule") || strings.HasPrefix(s, "check_suite")
		})
	}
	in := queue(func() { h.enqueue(world.Alice, number) })
	if want := []string{fmt.Sprintf("pull_request enqueued #%d by alice", number), fmt.Sprintf("merge_group checks_requested %d by github-merge-queue", number)}; !slices.Equal(in, want) {
		t.Errorf("queued: told %q, want %q", in, want)
	}
	seq := h.f.twin.Status().Seq
	h.rest(world.Owner, http.MethodDelete, queueAPI+"/branches/main/protection", "")
	var out []string
	for _, d := range owedAfter(t, h.f, seq) {
		if d.App != landerApp || d.State == "withheld" {
			continue
		}
		body := decodeBody(t, d)
		what := d.Event + " " + d.Action
		if d.Event == "branch_protection_rule" {
			what += " " + fmt.Sprint(asObject(body["rule"])["merge_queue_enforcement_level"])
		}
		if why, ok := body["reason"]; ok {
			what += " " + fmt.Sprint(why)
		}
		out = append(out, what)
	}
	slices.Sort(out)
	if want := []string{"branch_protection_rule deleted everyone", "merge_group destroyed dequeued", "pull_request dequeued QUEUE_CLEARED"}; !slices.Equal(out, want) {
		t.Errorf("the rule deleted: told %q, want %q", out, want)
	}
}
