package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerReadsRulesetsOverGraphQL follows a tool that finds out what holds
// a branch before it pushes: a writer asks the branch for its rules and which
// ruleset each is from, page by page, and reads that ruleset again by its node
// ID. Who gets past it is the admin's to read, as the ruleset REST made. Once it
// is disabled the branch has no rules.
//
// Source: https://docs.github.com/en/graphql/reference/objects#repositoryruleset.
// Believed: no recording has a ruleset.
func TestConsumerReadsRulesetsOverGraphQL(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	bob := newLifecycleClient(t)
	admin := bob
	bob.token, admin.token = world.Token(world.Bob), world.Token(world.Owner)
	const path = "/repos/acme/api/rulesets"
	conditions := `"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}}`
	keep := admin.object(admin.do(http.MethodPost, path, `{"name":"keep","enforcement":"active",`+conditions+`,"rules":[{"type":"deletion"},{"type":"non_fast_forward"}]}`), http.StatusCreated)
	team := admin.object(admin.do(http.MethodGet, "/orgs/acme/teams/platform", ""), http.StatusOK)
	past := admin.object(admin.do(http.MethodPost, path, fmt.Sprintf(`{"name":"past","enforcement":"active",%s,"bypass_actors":[{"actor_id":%.0f,"actor_type":"Team","bypass_mode":"pull_request"}]}`,
		conditions, team["id"])), http.StatusCreated)

	ask := func(c lifecycleClient, query string, vars map[string]any, into any) {
		t.Helper()
		data, errs := c.graphqlVars(query, vars)
		if len(errs) != 0 {
			t.Fatalf("%s: %v", query, errs)
		}
		decodeJSON(t, data, into)
	}
	type rule struct {
		Type              string
		RepositoryRuleset struct{ ID, Name string }
	}
	rules := func() []rule {
		t.Helper()
		var out []rule
		vars := map[string]any{"after": nil}
		for {
			var page struct {
				Repository struct {
					Ref struct {
						Rules struct {
							Nodes    []rule
							PageInfo struct {
								HasNextPage bool
								EndCursor   string
							}
						}
					}
				}
			}
			ask(bob, `query($after: String) { repository(owner: "acme", name: "api") { ref(qualifiedName: "refs/heads/main") { rules(first: 1, after: $after) {
				nodes { type repositoryRuleset { id name } } pageInfo { hasNextPage endCursor } } } } }`, vars, &page)
			got := page.Repository.Ref.Rules
			out = append(out, got.Nodes...)
			if !got.PageInfo.HasNextPage {
				return out
			}
			vars["after"] = got.PageInfo.EndCursor
		}
	}
	held := rules()
	if len(held) != 2 || held[0].Type != "DELETION" || held[1].Type != "NON_FAST_FORWARD" || held[0].RepositoryRuleset.Name != "keep" || held[0].RepositoryRuleset.ID != keep["node_id"] {
		t.Fatalf("main is held by %+v, want the two rules of %v", held, keep["node_id"])
	}

	type ruleset struct {
		DatabaseID   float64
		Enforcement  string
		BypassActors *struct {
			Nodes []struct {
				BypassMode string
				Actor      struct{ ID string }
			}
		}
	}
	const parts = `databaseId enforcement bypassActors(first: 10) { nodes { bypassMode actor { ... on Team { id } } } }`
	var node struct{ Node ruleset }
	ask(bob, `query($id: ID!) { node(id: $id) { ... on RepositoryRuleset { `+parts+` } } }`, map[string]any{"id": held[0].RepositoryRuleset.ID}, &node)
	if node.Node.DatabaseID != keep["id"] || node.Node.Enforcement != "ACTIVE" || node.Node.BypassActors != nil {
		t.Errorf("a writer reads %+v, want %v without who gets past", node.Node, keep["id"])
	}
	var one struct{ Repository struct{ Ruleset ruleset } }
	ask(admin, `query($n: Int!) { repository(owner: "acme", name: "api") { ruleset(databaseId: $n) { `+parts+` } } }`, map[string]any{"n": past["id"]}, &one)
	if who := one.Repository.Ruleset.BypassActors; who == nil || len(who.Nodes) != 1 || who.Nodes[0].Actor.ID != team["node_id"] || who.Nodes[0].BypassMode != "PULL_REQUEST" {
		t.Errorf("an admin reads that %+v get past, want %v", who, team["node_id"])
	}

	admin.object(admin.do(http.MethodPut, fmt.Sprintf("%s/%.0f", path, keep["id"]), `{"enforcement":"disabled"}`), http.StatusOK)
	if left := rules(); len(left) != 0 {
		t.Errorf("main is still held by %+v", left)
	}
	// Whether a writer sees a disabled ruleset isn't known (R14).
	_, errs := bob.graphqlVars(`{ repository(owner: "acme", name: "api") { rulesets(first: 5) { totalCount } } }`, nil)
	if len(errs) != 1 || !strings.Contains(errs[0], `"NOT_IMPLEMENTED"`) {
		t.Errorf("a disabled ruleset, listed to a writer: %v", errs)
	}
}
