package agreement

import (
	"fmt"
	"net/http"
	"testing"
)

// TestRulesetWritesReadBack (card 227): each REST write of a ruleset reads back
// as it was meant, over both APIs.
func TestRulesetWritesReadBack(t *testing.T) {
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
	send(http.MethodPut, one, `{"enforcement":"active","rules":[{"type":"required_linear_history"},{"type":"update","parameters":{"update_allows_fetch_and_merge":true}},
		{"type":"required_status_checks","parameters":{"strict_required_status_checks_policy":false,"do_not_enforce_on_create":true,"required_status_checks":[{"context":"b"},{"context":"a"}]}},
		{"type":"pull_request","parameters":{"required_approving_review_count":3,"dismiss_stale_reviews_on_push":false,"require_code_owner_review":true,"require_last_push_approval":false,
			"required_review_thread_resolution":true,"require_extra_approval_for_unattributed_changes":false,"allowed_merge_methods":["rebase","merge"]}}]}`, http.StatusOK)
	agree(id)
	send(http.MethodPut, one, `{"rules":[],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"},{"actor_id":null,"actor_type":"OrganizationAdmin"}],"enforcement":"active"}`, http.StatusOK)
	agree(id)
	send(http.MethodDelete, one, "", http.StatusNoContent)
	agree(id)
	if r := w.cl.get(w.owen, one); r.status != http.StatusNotFound {
		t.Errorf("after the DELETE: %d %s", r.status, r.raw)
	}
}
