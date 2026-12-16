package agreement

import (
	"net/http"
	"testing"
)

// TestPullUpdateReadsBackAcrossAPIs (milestone 4, pulls/update): a pull
// request retitled, edited, closed and reopened through REST's pull request
// PATCH reads back the same through both APIs, as the pull request and its
// issue facet compare it for every kind of viewer, and GraphQL's own view of
// it shows each change (title, body, state, closed, closedAt, updatedAt).
func TestPullUpdateReadsBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newIssueWriter(t)
	const pull = "/repos/acme/api/pulls/3"
	const q = `{ repository(owner: "acme", name: "api") { pullRequest(number: 3) { title body state closed closedAt updatedAt } } }`
	graphql := func(step string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.alice, q)
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", step, g.raw)
		}
		return obj(obj(g.data["repository"])["pullRequest"])
	}
	check := func(step string, rest map[string]any, state string, closed bool) {
		t.Helper()
		pr := graphql(step)
		if pr["title"] != rest["title"] || pr["body"] != rest["body"] || pr["state"] != state || pr["closed"] != closed {
			t.Errorf("%s: GraphQL %v, REST title %v body %v state %v", step, pr, rest["title"], rest["body"], rest["state"])
		}
		if pr["updatedAt"] != rest["updated_at"] || pr["closedAt"] != rest["closed_at"] {
			t.Errorf("%s: GraphQL updatedAt %v closedAt %v, REST %v %v", step, pr["updatedAt"], pr["closedAt"], rest["updated_at"], rest["closed_at"])
		}
	}

	r := w.send("retitle and edit", http.MethodPatch, pull, `{"title":"Rework config loading","body":"Loads it once, at start."}`, http.StatusOK)
	check("retitle and edit", r, "OPEN", false)
	w.agree()
	r = w.send("close", http.MethodPatch, pull, `{"state":"closed"}`, http.StatusOK)
	check("close", r, "CLOSED", true)
	w.want("close", "/repos/acme/api/issues/3", map[string]any{"state": "closed", "title": "Rework config loading"})
	w.agree()
	r = w.send("reopen", http.MethodPatch, pull, `{"state":"open"}`, http.StatusOK)
	check("reopen", r, "OPEN", false)
	w.agree()
}
