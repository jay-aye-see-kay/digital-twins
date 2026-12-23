package rest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Branch protection's required status checks on their own (card 168,
// docs/domain-branch-protection.md#reading-and-writing-rules). All believed:
// https://docs.github.com/en/rest/branches/branch-protection. Who may, which
// branches and a wildcard are in service_protection_test.go, for every
// operation.

// checksFixture is the base world with the CI App's run "ran" on acme/api and
// main requiring these checks, beside the approval it has.
func checksFixture(t *testing.T, required ...prdomain.RequiredCheck) (f *fixture, ciID int64) {
	t.Helper()
	f = newBase(t)
	sha := f.branchSHA(world.Owner, "acme/api", "main")
	wantStatus(t, f.send(http.MethodPost, "token:"+world.CIAppToken, "/repos/acme/api/check-runs", fmt.Sprintf(`{"name":"ran","head_sha":%q}`, sha)), http.StatusCreated, "")
	ciID = int64(num(t, f.get(world.Owner, "/apps/"+world.CIApp).object(t), "id"))
	raw, err := json.Marshal(map[string]any{"actor": world.Owner, "type": "branch_protection_rule_edited", "payload": rulePayload(required...)})
	if err != nil {
		t.Fatal(err)
	}
	f.append(string(raw))
	return f, ciID
}

// rulePayload is main's rule with one approval and strict checks.
func rulePayload(required ...prdomain.RequiredCheck) prdomain.BranchProtectionRuleEdited {
	return prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{Approvals: 1}, Checks: &prdomain.ChecksRule{Strict: true, Required: required},
	}}
}

// TestContextsWrites: each body the contexts writes take, what it answers and
// the event it is: the names as an object or a bare array; added after what is
// there, whose place and App stay; set afresh; and removed. Each new name is
// pinned to the App that ran it, and the event says so.
func TestContextsWrites(t *testing.T) {
	t.Parallel()
	contexts := protectionPath("acme/api", "main") + contextsPart
	free := func(name string) prdomain.RequiredCheck { return prdomain.RequiredCheck{Context: name} }
	_, ciID := checksFixture(t)
	pinned := func(name string) prdomain.RequiredCheck { return prdomain.RequiredCheck{Context: name, AppID: &ciID} }
	list := func(c ...prdomain.RequiredCheck) []prdomain.RequiredCheck { return c }
	for _, c := range []struct {
		name, method, body string
		have, want         []prdomain.RequiredCheck
		answer             string
		same               bool // nothing recorded
	}{
		{"add an array", http.MethodPost, `["new","ran"]`, list(free("a")), list(free("a"), free("new"), pinned("ran")), `["a","new","ran"]`, false},
		{"add an object", http.MethodPost, `{"contexts":["ran"]}`, nil, list(pinned("ran")), `["ran"]`, false},
		{"add one there, any source", http.MethodPost, `["ran","new"]`, list(free("ran"), free("a")), list(free("ran"), free("a"), free("new")), `["ran","a","new"]`, false},
		{"add one there, an App's", http.MethodPost, `["a"]`, list(pinned("a")), nil, `["a"]`, true},
		{"add none", http.MethodPost, `[]`, list(free("a")), nil, `["a"]`, true},
		{"set an array", http.MethodPut, `["ran","a"]`, list(free("a"), free("b")), list(pinned("ran"), free("a")), `["ran","a"]`, false},
		{"set an object", http.MethodPut, `{"contexts":["a"]}`, list(free("a"), free("b")), list(free("a")), `["a"]`, false},
		{"set pins one there afresh", http.MethodPut, `["ran"]`, list(free("ran")), list(pinned("ran")), `["ran"]`, false},
		{"set none", http.MethodPut, `[]`, list(free("a")), []prdomain.RequiredCheck{}, `[]`, false},
		{"set the same", http.MethodPut, `["a"]`, list(free("a")), nil, `["a"]`, true},
		{"remove an array", http.MethodDelete, `["a"]`, list(free("a"), pinned("b"), free("c")), list(pinned("b"), free("c")), `["b","c"]`, false},
		{"remove an object", http.MethodDelete, `{"contexts":["c","a"]}`, list(free("a"), pinned("b"), free("c")), list(pinned("b")), `["b"]`, false},
		{"remove the last", http.MethodDelete, `["a"]`, list(free("a")), []prdomain.RequiredCheck{}, `[]`, false},
		{"remove none", http.MethodDelete, `[]`, list(free("a")), nil, `["a"]`, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, _ := checksFixture(t, c.have...)
			var r reply
			send := func() { r = f.send(c.method, world.Owner, contexts, c.body) }
			if c.same {
				twintest.WantNothingAppended(t, f.tw, send)
			} else {
				twintest.WantAppended(t, f.tw, send, twintest.Want{Actor: world.Owner, Payload: rulePayload(c.want...)})
			}
			if r.Status != http.StatusOK || r.Raw != c.answer {
				t.Errorf("answered %d %s, want %s", r.Status, r.Raw, c.answer)
			}
			if got := f.get(world.Owner, contexts); got.Status != http.StatusOK || got.Raw != c.answer {
				t.Errorf("read back %d %s, want %s", got.Status, got.Raw, c.answer)
			}
		})
	}
}

// TestContextsRefused: the bodies GitHub's schema refuses (the words
// believed), and those whose answer no document gives, which are refused by
// name. None changes the rule.
func TestContextsRefused(t *testing.T) {
	t.Parallel()
	f, _ := checksFixture(t, prdomain.RequiredCheck{Context: "a"})
	sha := f.branchSHA(world.Owner, "acme/api", "main")
	wantStatus(t, f.send(http.MethodPost, "token:"+world.CIAppToken, "/repos/acme/api/statuses/"+sha, `{"context":"posted","state":"success"}`), http.StatusCreated, "")
	contexts := protectionPath("acme/api", "main") + contextsPart
	all := []string{http.MethodPost, http.MethodPut, http.MethodDelete}
	adding := all[:2]
	const invalid, unknown = http.StatusUnprocessableEntity, http.StatusNotImplemented
	for _, c := range []struct {
		methods []string
		body    string
		status  int
		message string // "" for any
	}{
		{all, `[`, http.StatusBadRequest, "Problems parsing JSON"},
		{all, `{}`, invalid, invalidRequest + `"contexts" wasn't supplied.`},
		{all, `"ci"`, invalid, invalidRequest + `"ci" is not an array.`},
		{all, `{"contexts":"ci"}`, invalid, invalidRequest + `For 'properties/contexts', "ci" is not an array.`},
		{all, `[1]`, invalid, invalidRequest + `For 'items', 1 is not a string.`},
		{all, `{"contexts":[true]}`, invalid, invalidRequest + `For 'properties/contexts/items', true is not a string.`},
		{all, ``, unknown, unimplemented + "GitHub's answer to no contexts at all"},
		{all, `null`, unknown, ""},
		{all, `{"contexts":null}`, unknown, ""},
		{all, `["a",null]`, unknown, ""},
		{adding, `[" "]`, unknown, ""},
		{adding, `["b","b"]`, unknown, unimplemented + `branch protection: context "b" required twice`},
		{adding, `["posted"]`, unknown, ""}, // unsettled (TestPinChecks)
		{[]string{http.MethodDelete}, `["a","b"]`, unknown, unimplemented + `GitHub's answer to removing a required status check that isn't one, "b"`},
	} {
		for _, method := range c.methods {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.send(method, world.Owner, contexts, c.body) })
			if r.Status != c.status || c.message != "" && str(t, r.object(t), "message") != c.message {
				t.Errorf("%s %s: %d %s, want %d %q", method, c.body, r.Status, r.Raw, c.status, c.message)
			}
		}
	}
}

// TestChecksPart: the part read, byte for byte and in both versions, changed
// by what a PATCH sends alone, and taken off with the rest of the rule kept.
func TestChecksPart(t *testing.T) {
	t.Parallel()
	const base = "http://twin.test/repos/acme/api/branches/main/protection/required_status_checks"
	part := protectionPath("acme/api", "main") + checksPart
	for _, version := range []string{"2022-11-28", "2026-03-10"} {
		f, ciID := checksFixture(t, prdomain.RequiredCheck{Context: "a"})
		h := []string{"X-GitHub-Api-Version", version}
		shown := func(strict bool, contexts, checks string) string {
			return fmt.Sprintf(`{"url":%q,"strict":%t,"contexts":%s,"contexts_url":%q,"checks":%s}`, base, strict, contexts, base+"/contexts", checks)
		}
		ran := fmt.Sprintf(`[{"context":"ran","app_id":%d}]`, ciID)
		for _, c := range []struct{ body, want string }{
			{``, shown(true, `["a"]`, `[{"context":"a","app_id":null}]`)},
			{`{}`, shown(true, `["a"]`, `[{"context":"a","app_id":null}]`)},
			{`{"strict":false}`, shown(false, `["a"]`, `[{"context":"a","app_id":null}]`)},
			{`{"contexts":["ran"]}`, shown(false, `["ran"]`, ran)},
			{`{"checks":[{"context":"ran","app_id":-1}]}`, shown(false, `["ran"]`, `[{"context":"ran","app_id":null}]`)},
			{`{"strict":true,"checks":[{"context":"ran"}]}`, shown(true, `["ran"]`, ran)},
			{`{"contexts":["x","ran"],"checks":[{"context":"ran"},{"context":"x"}]}`, shown(true, `["ran","x"]`, ran[:len(ran)-1]+`,{"context":"x","app_id":null}]`)},
			{`{"checks":[]}`, shown(true, `[]`, `[]`)},
		} {
			r := f.send(http.MethodPatch, world.Owner, part, c.body, h...)
			if r.Status != http.StatusOK || r.Raw != c.want {
				t.Errorf("%s, PATCH %s: %d\n got %s\nwant %s", version, c.body, r.Status, r.Raw, c.want)
			}
			if got := f.get(world.Owner, part, h...); got.Status != http.StatusOK || got.Raw != c.want {
				t.Errorf("%s, GET after %s: %d %s", version, c.body, got.Status, got.Raw)
			}
		}
		if got := f.get(world.Owner, part, h...).Header.Get("X-Accepted-Oauth-Scopes"); got != "" {
			t.Errorf("accepted scopes %q", got)
		}

		off := prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1}}}
		var r reply
		twintest.WantAppended(t, f.tw, func() { r = f.send(http.MethodDelete, world.Owner, part, "", h...) }, twintest.Want{Actor: world.Owner, Payload: off})
		if r.Status != http.StatusNoContent || r.Raw != "" {
			t.Errorf("%s, DELETE: %d %q", version, r.Status, r.Raw)
		}
		// The branch is still protected, and the part is a 404 to all seven.
		wantStatus(t, f.get(world.Owner, protectionPath("acme/api", "main"), h...), http.StatusOK, "")
		for _, c := range protectionCalls() {
			if c.part == checksPart || c.part == contextsPart {
				twintest.WantNothingAppended(t, f.tw, func() {
					wantStatus(t, f.send(c.method, world.Owner, protectionPath("acme/api", "main")+c.part, c.body, h...), http.StatusNotFound, "Required status checks not enabled")
				})
			}
		}
	}
}

// TestChecksPartBodies: a PATCH's body GitHub's schema refuses, and one whose
// answer no document gives.
func TestChecksPartBodies(t *testing.T) {
	t.Parallel()
	f, _ := checksFixture(t, prdomain.RequiredCheck{Context: "a"})
	part := protectionPath("acme/api", "main") + checksPart
	for _, c := range []struct {
		body    string
		status  int
		message string
	}{
		{`{`, http.StatusBadRequest, "Problems parsing JSON"},
		{`{"strict":"yes"}`, http.StatusUnprocessableEntity, invalidRequest + `For 'properties/strict', "yes" is not a boolean.`},
		{`{"contexts":"ci"}`, http.StatusUnprocessableEntity, invalidRequest + `For 'properties/contexts', "ci" is not an array.`},
		{`{"checks":[{}]}`, http.StatusUnprocessableEntity, invalidRequest + `"context" wasn't supplied.`},
		{`{"checks":[{"context":"b","app_id":"any"}]}`, http.StatusUnprocessableEntity, invalidRequest + `For 'properties/checks/items/properties/app_id', "any" is not an integer.`},
		{`{"checks":[{"context":"b","app_id":null}]}`, http.StatusNotImplemented, ""},
		{`{"checks":[{"context":"b","app_id":987654321}]}`, http.StatusNotImplemented, ""},
		{`{"contexts":["b"],"checks":[{"context":"c"}]}`, http.StatusNotImplemented, ""},
		{`{"strict":null}`, http.StatusNotImplemented, ""},
	} {
		var r reply
		twintest.WantNothingAppended(t, f.tw, func() { r = f.send(http.MethodPatch, world.Owner, part, c.body) })
		if r.Status != c.status || c.message != "" && str(t, r.object(t), "message") != c.message {
			t.Errorf("%s: %d %s, want %d %q", c.body, r.Status, r.Raw, c.status, c.message)
		}
	}
}
