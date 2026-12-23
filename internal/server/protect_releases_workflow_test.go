package server

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// ruled runs one of the owner's branch protection mutations, answering its
// payload, and is the one delivery about a rule it owes the App.
func (h ruleHooks) ruled(mutation string) (map[string]any, deliveryJSON) {
	h.t.Helper()
	var data map[string]any
	owed := h.told(func() { h.t.Helper(); data = h.queryAs(world.Token(world.Owner), `mutation { rule: `+mutation+` }`) })
	if len(owed) != 1 {
		h.t.Fatalf("%s: owed %+v, want one delivery", mutation, owed)
	}
	return asObject(data["rule"]), owed[0]
}

// refusedAs sends a writer's request that a rule refuses.
func (h ruleHooks) refusedAs(login, method, path, body string, status int, message string) {
	h.t.Helper()
	r := h.f.do(method, path, world.Token(login), body)
	var got map[string]any
	readerDecode(h.t, r, status, &got)
	if got["message"] != message {
		h.t.Errorf("%s %s: %v, want %q", method, path, got["message"], message)
	}
}

// protectedBranches are the repository's protected branches over REST.
func (h ruleHooks) protectedBranches() []string {
	h.t.Helper()
	var list []map[string]any
	readerDecode(h.t, h.f.do(http.MethodGet, ledgerAPI+"/branches?protected=true", world.Token(world.Owner), ""), http.StatusOK, &list)
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, fmt.Sprint(b["name"]))
	}
	return out
}

// TestConsumerProtectsReleases follows a tool that guards a repository's release
// branches by one wildcard, which only GraphQL can write: a release branch made
// afterwards is guarded at once, an edit of the pattern lets the others go, a
// rule for one name is reported as a conflict, and the tool takes the wildcard
// off again. An App that watches the repository's protection is told of each.
//
// Source: https://docs.github.com/en/graphql/reference/mutations#createbranchprotectionrule.
// Believed: no recording has one of these mutations.
func TestConsumerProtectsReleases(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	h := newRuleHooks(t, world.ReviewerHookURL)
	h.branch("release/1.0", "main")
	repo := asObject(h.queryAs(world.Token(world.Owner), `{ repository(owner: "acme", name: "ledger") { id } }`)["repository"])["id"]

	made, told := h.ruled(fmt.Sprintf(`createBranchProtectionRule(input: {repositoryId: %q, pattern: "release/*", clientMutationId: "guard",
		requiresApprovingReviews: true, requiredApprovingReviewCount: 1, requiresStatusChecks: true, requiredStatusChecks: [{context: "ci/release", appId: "any"}]}) {
		clientMutationId branchProtectionRule { id pattern requiredApprovingReviewCount requiredStatusChecks { context app { slug } } matchingRefs(first: 10) { nodes { name } } } }`, repo))
	rule := asObject(made["branchProtectionRule"])
	id := rule["id"]
	want := map[string]any{
		"id": id, "pattern": "release/*", "requiredApprovingReviewCount": 1.0,
		"requiredStatusChecks": []any{map[string]any{"context": "ci/release", "app": nil}},
		"matchingRefs":         map[string]any{"nodes": []any{map[string]any{"name": "release/1.0"}}},
	}
	if made["clientMutationId"] != "guard" || !reflect.DeepEqual(rule, want) {
		t.Errorf("the rule made: %v, want %v", made, want)
	}
	checkRule(t, "made", told, []map[string]any{h.ruleReadings()["release/*"]}, nil, nil)
	if told.Action != "created" || told.State != "owed" {
		t.Errorf("told of the rule: %+v", told)
	}

	// A branch that starts to match is guarded from its first moment.
	h.branch("release/2.0", "main")
	h.branch("fix-rounding", "main")
	h.refusedAs(world.Alice, http.MethodPut, ledgerAPI+"/contents/NOTES", `{"message":"Add NOTES","content":"bm90ZXMK","branch":"release/2.0"}`,
		http.StatusConflict, "Could not create file: Changes must be made through a pull request.")
	h.put(world.Alice, "fix-rounding", "rounding.txt")
	pr := h.rest(world.Alice, http.MethodPost, ledgerAPI+"/pulls", `{"title":"Fix rounding","head":"fix-rounding","base":"release/2.0"}`)
	merge := fmt.Sprintf("%s/pulls/%v", ledgerAPI, pr["number"])
	h.refusedAs(world.Alice, http.MethodPut, merge+"/merge", `{}`, http.StatusMethodNotAllowed, "At least 1 approving review is required by reviewers with write access.")
	h.rest(world.Bob, http.MethodPost, merge+"/reviews", `{"event":"APPROVE"}`)
	h.refusedAs(world.Alice, http.MethodPut, merge+"/merge", `{}`, http.StatusMethodNotAllowed, `Required status check "ci/release" is expected.`)
	h.rest(world.Bob, http.MethodPost, fmt.Sprintf("%s/statuses/%v", ledgerAPI, asObject(pr["head"])["sha"]), `{"context":"ci/release","state":"success"}`)
	if merged := h.rest(world.Alice, http.MethodPut, merge+"/merge", `{}`); merged["merged"] != true {
		t.Errorf("the merge: %v", merged)
	}

	// The pattern alone: the same rule, on fewer branches.
	was := asObject(decodeBody(t, told)["rule"])
	if got := h.protectedBranches(); !slices.Equal(got, []string{"release/1.0", "release/2.0"}) {
		t.Errorf("protected before the edit: %q", got)
	}
	made, told = h.ruled(fmt.Sprintf(`updateBranchProtectionRule(input: {branchProtectionRuleId: %q, pattern: "release/2.*"}) { branchProtectionRule { id requiredApprovingReviewCount } }`, id))
	if want := map[string]any{"id": id, "requiredApprovingReviewCount": 1.0}; !reflect.DeepEqual(made["branchProtectionRule"], want) {
		t.Errorf("the rule edited: %v, want %v", made, want)
	}
	checkRule(t, "moved", told, []map[string]any{h.ruleReadings()["release/2.*"]}, nil, was)
	if got := h.protectedBranches(); told.Action != "edited" || told.State != "owed" || !slices.Equal(got, []string{"release/2.0"}) {
		t.Errorf("after the edit, %q are protected, and the App is told %+v", got, told)
	}

	// The same again changes nothing, and tells nobody.
	if owed := h.told(func() {
		h.queryAs(world.Token(world.Owner), fmt.Sprintf(`mutation { updateBranchProtectionRule(input: {branchProtectionRuleId: %q, pattern: "release/2.*", requiredApprovingReviewCount: 1}) { clientMutationId } }`, id))
	}); len(owed) != 0 {
		t.Errorf("an edit that changes nothing owes %+v", owed)
	}

	// REST gives release/2.0 a rule of its own, which the wildcard's conflicts name.
	h.rest(world.Owner, http.MethodPut, ledgerAPI+"/branches/release%2F2.0/protection", `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null}`)
	conflicts := func() string {
		t.Helper()
		data := h.queryAs(world.Token(world.Owner), fmt.Sprintf(`{ node(id: %q) { ... on BranchProtectionRule { branchProtectionRuleConflicts(first: 10) { nodes { ref { name } conflictingBranchProtectionRule { pattern } } } } } }`, id))
		nodes := list(asObject(asObject(data["node"])["branchProtectionRuleConflicts"])["nodes"])
		out := make([]string, 0, len(nodes))
		for _, c := range nodes {
			out = append(out, fmt.Sprintf("%v: %v", asObject(c["ref"])["name"], asObject(c["conflictingBranchProtectionRule"])["pattern"]))
		}
		return strings.Join(out, ", ")
	}
	if got := conflicts(); got != "release/2.0: release/2.0" {
		t.Errorf("the conflicts: %q", got)
	}

	gone := h.ruleReadings()["release/2.*"]
	_, told = h.ruled(fmt.Sprintf(`deleteBranchProtectionRule(input: {branchProtectionRuleId: %q}) { clientMutationId }`, id))
	checkRule(t, "deleted", told, []map[string]any{gone}, nil, asObject(decodeBody(t, h.lastTold("edited"))["rule"]))
	if told.Action != "deleted" || told.State != "owed" {
		t.Errorf("told of the deletion: %+v", told)
	}
	if left := h.ruleReadings(); len(left) != 1 || left["release/2.0"] == nil {
		t.Errorf("the rules left: %v", left)
	}
	checkWebhookReplay(t, h.f)
}

// lastTold is the last delivery of a rule with this action.
func (h ruleHooks) lastTold(action string) deliveryJSON {
	h.t.Helper()
	all := slices.DeleteFunc(owedAfter(h.t, h.f, 0), func(d deliveryJSON) bool { return d.Event != "branch_protection_rule" || d.Action != action })
	if len(all) == 0 {
		h.t.Fatalf("no rule was %s", action)
	}
	return all[len(all)-1]
}

// TestRESTKeepsWhatGraphQLWrote: REST's PUT and PATCH of a rule GraphQL made
// leave the two settings neither body can say, signatures and who may force
// push (B21), and GraphQL's update keeps what REST wrote.
func TestRESTKeepsWhatGraphQLWrote(t *testing.T) {
	t.Parallel()
	h := newRuleHooks(t, world.ReviewerHookURL)
	owner := world.Token(world.Owner)
	data := h.queryAs(owner, `{ repository(owner: "acme", name: "ledger") { id } user(login: "bob") { id } }`)
	made, told := h.ruled(fmt.Sprintf(`createBranchProtectionRule(input: {repositoryId: %q, pattern: "main", requiresCommitSignatures: true, bypassForcePushActorIds: [%q],
		requiresApprovingReviews: true, requiredApprovingReviewCount: 1}) { branchProtectionRule { id } }`, asObject(data["repository"])["id"], asObject(data["user"])["id"]))
	if told.State != "withheld" || !strings.Contains(told.Reason, "W64") {
		t.Errorf("a rule that lets only bob force push is told: %+v", told)
	}
	id := asObject(made["branchProtectionRule"])["id"]
	read := func(step string, approvals any, history bool) {
		t.Helper()
		rule := asObject(h.queryAs(owner, fmt.Sprintf(`{ node(id: %q) { ... on BranchProtectionRule { requiresCommitSignatures requiredApprovingReviewCount requiresLinearHistory
			bypassForcePushAllowances(first: 10) { nodes { actor { ... on User { login } } } } } } }`, id))["node"])
		want := map[string]any{
			"requiresCommitSignatures": true, "requiredApprovingReviewCount": approvals, "requiresLinearHistory": history,
			"bypassForcePushAllowances": map[string]any{"nodes": []any{map[string]any{"actor": map[string]any{"login": "bob"}}}},
		}
		if !reflect.DeepEqual(rule, want) {
			t.Errorf("%s: %v, want %v", step, rule, want)
		}
	}
	read("made", 1.0, false)
	h.rest(world.Owner, http.MethodPatch, mainProtection+"/required_pull_request_reviews", `{"required_approving_review_count":2}`)
	read("PATCH", 2.0, false)
	h.rest(world.Owner, http.MethodPut, mainProtection, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null,"required_linear_history":true}`)
	read("PUT", nil, true)
	h.queryAs(owner, fmt.Sprintf(`mutation { updateBranchProtectionRule(input: {branchProtectionRuleId: %q, requiresApprovingReviews: true, requiredApprovingReviewCount: 3}) { clientMutationId } }`, id))
	read("update", 3.0, true)
}
