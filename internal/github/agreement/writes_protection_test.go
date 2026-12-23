package agreement

import (
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// protectionCols are a branch's rule as both APIs show the same settings.
// REST leaves a part that is off out, and GraphQL says it is off.
var protectionCols = []column{
	{name: "approvals", rest: "required_pull_request_reviews.required_approving_review_count", gql: "branchProtectionRule.requiredApprovingReviewCount", absentIsNull: true},
	{name: "dismiss stale", rest: "required_pull_request_reviews.dismiss_stale_reviews", gql: "branchProtectionRule.dismissesStaleReviews", restMap: offIfAbsent},
	{name: "checks on", rest: "required_status_checks.url", gql: "branchProtectionRule.requiresStatusChecks", restMap: func(_ any, present bool) (any, bool) { return present, true }},
	{name: "strict", rest: "required_status_checks.strict", gql: "branchProtectionRule.requiresStrictStatusChecks", restMap: offIfAbsent},
	{name: "contexts", rest: "required_status_checks.contexts", gql: "branchProtectionRule.requiredStatusCheckContexts", restMap: noneIfAbsent},
	{name: "checks", rest: "required_status_checks.checks.context", gql: "branchProtectionRule.requiredStatusChecks.context", restMap: noneIfAbsent},
	{name: "apps", rest: "required_status_checks.checks.app_id", gql: "branchProtectionRule.requiredStatusChecks.app.databaseId", restMap: noneIfAbsent},
}

func offIfAbsent(v any, present bool) (any, bool) {
	if !present {
		return false, true
	}
	return v, true
}

func noneIfAbsent(v any, present bool) (any, bool) {
	if !present {
		return []any{}, true
	}
	return v, true
}

// protectionEntity is a branch's rule, read as an admin: GET protection
// against Ref.branchProtectionRule. Only the writes test compares it, so
// allEntities leaves it out (coverage_git_test.go says so).
func protectionEntity() entity {
	return entity{
		name: "branch protection rule", ops: []string{"repos/get-branch-protection"}, nodeType: "Ref", columns: protectionCols,
		restOnly: []reasoned{
			{"url", "an API URL"}, {"*.url", "an API URL"}, {"*.contexts_url", "an API URL"},
			{"required_signatures", "not served over GraphQL yet (card 176)"},
			{"enforce_admins", "not served over GraphQL yet (card 176)"},
			{"*.enabled", "not served over GraphQL yet (card 176)"},
			{"required_pull_request_reviews.require_*", "not served over GraphQL yet (card 176)"},
			{"required_pull_request_reviews.bypass_pull_request_allowances", "not served over GraphQL yet (card 176)"},
		},
		rest: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, ref, _ := strings.Cut(s, "@")
			return restOne(c, v, "/repos/"+repo+"/branches/"+ref+"/protection", protectionCols)
		},
		graphql: func(c *client, v world.Viewer, s string, _ variant) result {
			repo, ref, _ := strings.Cut(s, "@")
			r := gqlIn(c, v, gqlRepoRoot(repo), "ref(qualifiedName: "+strconv.Quote("refs/heads/"+ref)+")", protectionCols)
			if r.outcome == answered && strings.Contains(r.detail, `"branchProtectionRule":null`) {
				return result{outcome: notFound, detail: r.detail} // no rule: REST's 404
			}
			return r
		},
	}
}

// TestProtectionRESTWritesReadBackAcrossAPIs (cards 167 to 169 and 174): each REST write of a
// branch's protection reads back the same through both APIs, as the rule and
// as the branch's protected flag, and as the write meant.
func TestProtectionRESTWritesReadBackAcrossAPIs(t *testing.T) { //nolint:funlen // one rule, step by step
	t.Parallel()
	w := newSettingsWriter(t)
	const (
		repo    = "acme/api"
		path    = "/repos/" + repo + "/branches/main/protection"
		reviews = path + "/required_pull_request_reviews"
		checked = path + "/required_status_checks"
		admins  = path + "/enforce_admins"
		signing = path + "/required_signatures"
	)
	branches := branchEntities()[1]
	send := func(step, method, to, body string, status int, protected bool) {
		t.Helper()
		if r := w.cl.send(method, to, w.owen.Token, "", body); r.status != status {
			t.Fatalf("%s: %d %s", step, r.status, r.raw)
		}
		entityAgrees(t, w.en, protectionEntity(), repo+"@main", "owen")
		entityAgrees(t, w.en, branches, repo, "owen", "alice", "erin", "")
		w.want(step, "/repos/"+repo+"/branches/main", map[string]any{"protected": protected})
		// A part's own read is that part of the whole, and the contexts' the
		// checks part's.
		whole := obj(w.cl.get(w.owen, path).body)
		for _, p := range []struct {
			at   string
			want any
		}{
			{reviews, whole["required_pull_request_reviews"]},
			{checked, whole["required_status_checks"]},
			{checked + "/contexts", obj(whole["required_status_checks"])["contexts"]},
			{admins, whole["enforce_admins"]},
			{signing, whole["required_signatures"]},
		} {
			part := w.cl.get(w.owen, p.at)
			if p.want == nil && part.status != http.StatusNotFound || p.want != nil && !reflect.DeepEqual(part.body, p.want) {
				t.Errorf("after %s, %s is %d %s, and in the whole %v", step, p.at, part.status, part.raw, p.want)
			}
		}
	}
	app := w.cl.get(w.owen, "/apps/"+world.CIApp)
	id, ok := obj(app.body)["id"].(float64)
	if !ok {
		t.Fatalf("no App ID: %s", app.raw)
	}
	checks := `"required_status_checks":{"strict":true,"checks":[{"context":"unseen"},{"context":"pinned","app_id":` + strconv.FormatInt(int64(id), 10) + `}]}`
	send("PUT checks alone", http.MethodPut, path, `{`+checks+`,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null}`, http.StatusOK, true)
	send("PUT both", http.MethodPut, path, `{`+checks+`,"enforce_admins":false,"required_pull_request_reviews":{"dismiss_stale_reviews":true,"required_approving_review_count":2},"restrictions":null}`, http.StatusOK, true)
	send("PATCH reviews", http.MethodPatch, reviews, `{"required_approving_review_count":3}`, http.StatusOK, true)
	w.want("PATCH reviews", reviews, map[string]any{"required_approving_review_count": 3, "dismiss_stale_reviews": true})
	send("PATCH checks", http.MethodPatch, checked, `{"strict":false}`, http.StatusOK, true) // card 168
	w.want("PATCH checks", checked, map[string]any{"strict": false, "contexts": []any{"unseen", "pinned"}})
	send("POST contexts", http.MethodPost, checked+"/contexts", `["late","pinned"]`, http.StatusOK, true)
	w.want("POST contexts", checked, map[string]any{"contexts": []any{"unseen", "pinned", "late"}})
	send("DELETE contexts", http.MethodDelete, checked+"/contexts", `["unseen"]`, http.StatusOK, true)
	w.want("DELETE contexts", checked, map[string]any{"contexts": []any{"pinned", "late"}})
	send("PUT contexts", http.MethodPut, checked+"/contexts", `{"contexts":["late"]}`, http.StatusOK, true)
	w.want("PUT contexts", checked, map[string]any{"contexts": []any{"late"}})
	for _, part := range []string{admins, signing} { // cards 169 and 174
		send("POST "+part, http.MethodPost, part, "", http.StatusOK, true)
		w.want("POST "+part, part, map[string]any{"enabled": true})
		send("DELETE "+part, http.MethodDelete, part, "", http.StatusNoContent, true)
		w.want("DELETE "+part, part, map[string]any{"enabled": false})
	}
	send("PATCH the bypass list", http.MethodPatch, reviews, `{"bypass_pull_request_allowances":{"users":["bob"],"teams":["platform"]}}`, http.StatusOK, true)
	for _, at := range []string{checked, reviews, path} { // the parts, then the rule
		send("DELETE "+at, http.MethodDelete, at, "", http.StatusNoContent, at != path)
	}
	send("PUT nothing on", http.MethodPut, path, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null}`, http.StatusOK, true)
}
