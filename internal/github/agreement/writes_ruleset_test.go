package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestRulesetWritesReadBack (cards 227 and 233): each write of a ruleset, over
// REST and then by its mutation, reads back as it was meant, over both APIs.
// That the two make the same events is TestRulesetWritesAreTheSameOverBoth in
// internal/server.
func TestRulesetWritesReadBack(t *testing.T) { //nolint:funlen // one ruleset over each API, step by step
	t.Parallel()
	w := newSettingsWriter(t)
	const path = "/repos/acme/api/rulesets"
	send := func(method, to, body string, status int) response {
		t.Helper()
		r := w.cl.send(method, to, w.owen.Token, "", body)
		if r.status != status {
			t.Fatalf("%s %s: %d %s", method, to, r.status, r.raw)
		}
		return r
	}
	// agree compares the ruleset, the list and main's rules over both APIs.
	agree := func(id string) {
		t.Helper()
		list, one, rules := rulesetEntities()[0], rulesetEntities()[1], rulesetEntities()[2]
		viewers := []string{"owen", "mia", "erin", ""}
		entityAgrees(t, w.en, list, "acme/api", viewers...)
		entityAgrees(t, w.en, one, "acme/api#"+id, viewers...)
		entityAgrees(t, w.en, rules, "acme/api", viewers...)
	}
	made := send(http.MethodPost, path, `{"name":"trunk","enforcement":"active","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}},"rules":[{"type":"non_fast_forward"},{"type":"deletion"}]}`, http.StatusCreated)
	id := fmt.Sprintf("%.0f", obj(made.body)["id"])
	one := path + "/" + id
	w.want("the POST", one, map[string]any{"name": "trunk", "enforcement": "active"})
	agree(id)
	send(http.MethodPut, one, `{"enforcement":"disabled"}`, http.StatusOK)
	w.want("the PUT", one, map[string]any{"name": "trunk", "enforcement": "disabled"})
	agree(id)
	// Each parameter given another value than its fixture's (tellRulesets).
	send(http.MethodPut, one, `{"enforcement":"active","rules":[{"type":"required_linear_history"},{"type":"required_signatures"},{"type":"update","parameters":{"update_allows_fetch_and_merge":true}},
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"do_not_enforce_on_create":true,"required_status_checks":[{"context":"b"},{"context":"a"}]}},
		{"type":"pull_request","parameters":{"required_approving_review_count":3,"dismiss_stale_reviews_on_push":false,"require_code_owner_review":true,"require_last_push_approval":false,
			"required_review_thread_resolution":true,"require_extra_approval_for_unattributed_changes":false,"allowed_merge_methods":["rebase","merge"]}}]}`, http.StatusOK)
	agree(id)
	send(http.MethodPut, one, `{"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[{"type":"merge_queue","parameters":{"check_response_timeout_minutes":61,"grouping_strategy":"ALLGREEN",
		"max_entries_to_build":7,"max_entries_to_merge":6,"merge_method":"REBASE","min_entries_to_merge":2,"min_entries_to_merge_wait_minutes":4}}]}`, http.StatusOK)
	agree(id)
	send(http.MethodPut, one, `{"rules":[],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"},{"actor_id":null,"actor_type":"OrganizationAdmin"}],"enforcement":"active"}`, http.StatusOK)
	agree(id)
	// About tags, it is none of main's.
	send(http.MethodPut, one, `{"target":"tag","conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":["refs/tags/v0.*"]}},"rules":[{"type":"update"},{"type":"creation"}],"bypass_actors":[]}`, http.StatusOK)
	w.want("the PUT about tags", one, map[string]any{"target": "tag"})
	agree(id)
	send(http.MethodDelete, one, "", http.StatusNoContent)
	agree(id)
	if r := w.cl.get(w.owen, one); r.status != http.StatusNotFound {
		t.Errorf("after the DELETE: %d %s", r.status, r.raw)
	}

	mutate := func(mutation, input, selection string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.owen, `mutation { `+mutation+`(input: {`+input+`}) { `+selection+` } }`)
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", mutation, g.raw)
		}
		return obj(g.data[mutation])
	}
	repo := str(obj(w.cl.graphql(w.owen, `{ `+gqlRepoRoot("acme/api")+` { id } }`).data["repository"])["id"])
	kept := obj(mutate("createRepositoryRuleset", fmt.Sprintf(`sourceId: %q, name: "kept", enforcement: ACTIVE, conditions: {refName: {include: ["~DEFAULT_BRANCH"], exclude: []}}, rules: [{type: DELETION}, {type: CREATION}]`, repo),
		`ruleset { id databaseId }`)["ruleset"])
	id = fmt.Sprintf("%.0f", num(kept["databaseId"]))
	one, named := path+"/"+id, fmt.Sprintf(`repositoryRulesetId: %q`, kept["id"])
	w.want("the creation", one, map[string]any{"name": "kept", "enforcement": "active", "node_id": kept["id"]})
	agree(id)
	mutate("updateRepositoryRuleset", named+`, name: "still kept", rules: [], bypassActors: [{repositoryRoleDatabaseId: 5, bypassMode: ALWAYS}, {organizationAdmin: true, bypassMode: PULL_REQUEST}]`, `clientMutationId`)
	w.want("the update", one, map[string]any{"name": "still kept", "enforcement": "active", "rules": []any{}})
	agree(id)
	mutate("deleteRepositoryRuleset", named, `clientMutationId`)
	agree(id)
}
