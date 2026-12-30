package server

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// auditedRule is what an audit keeps of a rule.
type auditedRule struct {
	Pattern, Creator string
	Admins           bool
	// Bypassers are who may skip the pull request, Refs the branches it
	// protects, and Conflicts the branches another rule matches too, with that
	// rule's pattern.
	Bypassers, Refs, Conflicts []string
}

// TestConsumerAuditsProtection follows an audit of who can change acme/api's
// branches, over GraphQL: an owner lists the repository's rules, and in each the
// people it lets past, the branches it protects and the rules it overlaps, one
// at a time by cursor; a writer, who isn't sent the rules' settings by REST,
// asks the branches themselves what holds them.
//
// Source: https://docs.github.com/en/graphql/reference/objects#branchprotectionrule.
// Believed: no recording has a rule over GraphQL.
func TestConsumerAuditsProtection(t *testing.T) {
	t.Parallel()
	alice := newLifecycleClient(t)
	bob, owner := alice, alice
	bob.token, owner.token = world.Token(world.Bob), world.Token(world.Owner)
	// main's rule over REST, and two wildcards, which REST can't write.
	owner.object(owner.do(http.MethodPut, "/repos/acme/api/branches/main/protection", `{
		"required_pull_request_reviews": {"required_approving_review_count": 1, "bypass_pull_request_allowances": {"users": ["bob"], "teams": ["platform"]}},
		"required_status_checks": null, "enforce_admins": false, "restrictions": null, "required_linear_history": true}`), http.StatusOK)
	owner.tell(eventlog.By(world.Owner, prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "re*", Rule: prdomain.ProtectionRule{Lock: true, EnforceAdmins: true}}),
		eventlog.By(world.Owner, prdomain.BranchProtectionRuleCreated{Repo: "acme/api", Pattern: "rel*", Rule: prdomain.ProtectionRule{Deletions: true}}))

	want := []auditedRule{
		{Pattern: "main", Creator: world.Owner, Bypassers: []string{"bob", "platform"}, Refs: []string{"main"}},
		{
			Pattern: "re*", Creator: world.Owner, Admins: true,
			Refs:      []string{"readme-badges", "release", "request-logging", "rework-config", "rework-routes"},
			Conflicts: []string{"release: rel*"},
		},
		{Pattern: "rel*", Creator: world.Owner, Conflicts: []string{"release: re*"}}, // re* is older, and wins
	}
	if got := auditRules(owner); !reflect.DeepEqual(got, want) {
		t.Errorf("the audit:\n got %+v\nwant %+v", got, want)
	}

	if r := alice.do(http.MethodGet, "/repos/acme/api/branches/main/protection", ""); r.status != http.StatusNotFound {
		t.Errorf("REST shows a writer the rule: %d %s", r.status, r.body)
	}
	type update struct {
		Pattern                                      string
		RequiresLinearHistory, AllowsDeletions       bool
		RequiredApprovingReviewCount                 *int
		ViewerCanPush, ViewerAllowedToDismissReviews bool
	}
	type branches struct {
		Repository struct {
			Main, Release, Typo struct{ RefUpdateRule *update }
		}
	}
	one := 1
	for name, viewer := range map[string]struct {
		client  lifecycleClient
		mayPush bool
	}{"alice, who is held": {alice, false}, "bob, who is on the list": {bob, true}} {
		var data branches
		viewer.client.graphql(`{ repository(owner:"acme",name:"api") {
			main: ref(qualifiedName:"main") { ...rule } release: ref(qualifiedName:"release") { ...rule } typo: ref(qualifiedName:"fix-typo") { ...rule } } }
			fragment rule on Ref { refUpdateRule { pattern requiresLinearHistory allowsDeletions requiredApprovingReviewCount viewerCanPush viewerAllowedToDismissReviews } }`, &data)
		main := update{Pattern: "main", RequiresLinearHistory: true, RequiredApprovingReviewCount: &one, ViewerCanPush: viewer.mayPush, ViewerAllowedToDismissReviews: true}
		release := update{Pattern: "re*", ViewerAllowedToDismissReviews: true} // locked
		if got := data.Repository; !reflect.DeepEqual(got.Main.RefUpdateRule, &main) || !reflect.DeepEqual(got.Release.RefUpdateRule, &release) || got.Typo.RefUpdateRule != nil {
			t.Errorf("%s: main %+v, release %+v, fix-typo %+v", name, got.Main.RefUpdateRule, got.Release.RefUpdateRule, got.Typo.RefUpdateRule)
		}
	}
	// What the branch said is what happens to them.
	push := func(c lifecycleClient, status int) {
		t.Helper()
		c.object(c.do(http.MethodPut, "/repos/acme/api/contents/audit.txt", `{"message":"Add audit.txt","content":"YXVkaXQK","branch":"main"}`), status)
	}
	push(alice, http.StatusConflict)
	push(bob, http.StatusCreated)
}

// auditRules reads every rule of acme/api, and every list in each, a page of one
// at a time.
func auditRules(c lifecycleClient) []auditedRule {
	c.t.Helper()
	type page struct {
		PageInfo struct {
			HasNextPage bool
			EndCursor   string
		}
	}
	var out []auditedRule
	for after, more := "null", true; more; {
		var data struct {
			Repository struct {
				BranchProtectionRules struct {
					page
					Nodes []struct {
						ID, Pattern     string
						IsAdminEnforced bool
						Creator         struct{ Login string }
					}
				}
			}
		}
		c.graphql(`{ repository(owner:"acme",name:"api") { branchProtectionRules(first:1,after:`+after+`) {
			pageInfo { hasNextPage endCursor } nodes { id pattern isAdminEnforced creator { login } } } } }`, &data)
		rules := data.Repository.BranchProtectionRules
		for _, r := range rules.Nodes {
			// Each list of the rule by its node ID, from what one item says.
			list := func(field, selection string, name func(item map[string]any) string) []string {
				c.t.Helper()
				var names []string
				for after, more := "null", true; more; {
					var data struct {
						Node struct {
							List struct {
								page
								Nodes []map[string]any
							}
						}
					}
					c.graphql(fmt.Sprintf(`{ node(id:%q) { ... on BranchProtectionRule { list: %s(first:1,after:%s) { pageInfo { hasNextPage endCursor } nodes { %s } } } } }`,
						r.ID, field, after, selection), &data)
					for _, item := range data.Node.List.Nodes {
						names = append(names, name(item))
					}
					after, more = fmt.Sprintf("%q", data.Node.List.PageInfo.EndCursor), data.Node.List.PageInfo.HasNextPage
				}
				return names
			}
			out = append(out, auditedRule{
				Pattern: r.Pattern, Creator: r.Creator.Login, Admins: r.IsAdminEnforced,
				Bypassers: list("bypassPullRequestAllowances", "actor { ... on User { name: login } ... on Team { name: slug } }", func(item map[string]any) string {
					return fmt.Sprint(asObject(item["actor"])["name"])
				}),
				Refs: list("matchingRefs", "name", func(item map[string]any) string { return fmt.Sprint(item["name"]) }),
				Conflicts: list("branchProtectionRuleConflicts", "ref { name } conflictingBranchProtectionRule { pattern }", func(item map[string]any) string {
					return fmt.Sprintf("%v: %v", asObject(item["ref"])["name"], asObject(item["conflictingBranchProtectionRule"])["pattern"])
				}),
			})
		}
		after, more = fmt.Sprintf("%q", rules.PageInfo.EndCursor), rules.PageInfo.HasNextPage
	}
	return out
}
