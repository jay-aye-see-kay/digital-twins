package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsRulesetHistory follows an auditor and a tool about to push. A
// writer asks what holds a branch it hasn't made yet; an admin whose ruleset was
// loosened finds in its history who did it and when, reads the version before,
// and puts back what it said.
//
// Source: https://docs.github.com/en/rest/repos/rules#get-repository-ruleset-history.
// Believed: no recording has a ruleset.
func TestConsumerReadsRulesetHistory(t *testing.T) {
	t.Parallel()
	bob := newLifecycleClient(t)
	admin := bob
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	made := admin.object(admin.do(http.MethodPost, "/repos/acme/api/rulesets",
		`{"name":"trunk","enforcement":"active","conditions":{"ref_name":{"include":["~ALL"],"exclude":[]}},"rules":[{"type":"deletion"},{"type":"non_fast_forward"}]}`), http.StatusCreated)
	const branch = "/repos/acme/api/rules/branches/feature/new"
	rules := bob.list(bob.do(http.MethodGet, branch, ""))
	if len(rules) != 2 || rules[0]["type"] != "deletion" || rules[1]["type"] != "non_fast_forward" || rules[0]["ruleset_id"] != made["id"] {
		t.Errorf("what holds a branch not made yet: %v", rules)
	}
	self := fmt.Sprintf("/repos/acme/api/rulesets/%.0f", made["id"])
	admin.object(admin.do(http.MethodPut, self, `{"enforcement":"disabled","rules":[]}`), http.StatusOK)
	if rules := bob.list(bob.do(http.MethodGet, branch, "")); len(rules) != 0 {
		t.Errorf("a disabled ruleset's rules: %v", rules)
	}

	bob.object(bob.do(http.MethodGet, self+"/history", ""), http.StatusNotFound)
	versions := admin.list(admin.do(http.MethodGet, self+"/history", ""))
	owner := admin.object(admin.do(http.MethodGet, "/user", ""), http.StatusOK)
	if len(versions) != 2 || asObject(versions[0]["actor"])["id"] != owner["id"] {
		t.Fatalf("history: %v", versions)
	}
	before := admin.object(admin.do(http.MethodGet, fmt.Sprintf("%s/history/%.0f", self, versions[1]["version_id"]), ""), http.StatusOK)
	state := asObject(before["state"])
	if held, ok := state["rules"].([]any); !ok || len(held) != 2 || state["enforcement"] != "active" {
		t.Fatalf("the version before: %v", before)
	}
	body, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	back := admin.object(admin.do(http.MethodPut, self, string(body)), http.StatusOK)
	if fmt.Sprint(back["enforcement"], back["rules"]) != fmt.Sprint(state["enforcement"], state["rules"]) || len(admin.list(admin.do(http.MethodGet, self+"/history", ""))) != 3 {
		t.Errorf("put back: %v", back)
	}
}
