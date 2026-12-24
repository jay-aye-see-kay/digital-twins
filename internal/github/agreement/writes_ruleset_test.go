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
	send(http.MethodPut, one, `{"rules":[],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole"},{"actor_id":null,"actor_type":"OrganizationAdmin"}],"enforcement":"active"}`, http.StatusOK)
	agree(id)
	send(http.MethodDelete, one, "", http.StatusNoContent)
	agree(id)
	if r := w.cl.get(w.owen, one); r.status != http.StatusNotFound {
		t.Errorf("after the DELETE: %d %s", r.status, r.raw)
	}
}
