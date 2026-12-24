package agreement

import (
	"fmt"
	"maps"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// A rule's parameters (card 230): GraphQL's are behind a union, which a column's
// path can't hold, so they are read beside the columns and put in REST's shape.

const parametersSel = `parameters {
	... on PullRequestParameters { allowedMergeMethods dismissStaleReviewsOnPush dismissalRestriction { enabled allowedActors } requireCodeOwnerReview
		requireExtraApprovalForUnattributedChanges requireLastPushApproval requiredApprovingReviewCount requiredReviewThreadResolution }
	... on RequiredStatusChecksParameters { doNotEnforceOnCreate requiredStatusChecks { context integrationId } strictRequiredStatusChecksPolicy }
	... on MergeQueueParameters { checkResponseTimeoutMinutes groupingStrategy maxEntriesToBuild maxEntriesToMerge mergeMethod minEntriesToMerge minEntriesToMergeWaitMinutes }
	... on UpdateParameters { updateAllowsFetchAndMerge } }`

// parameterFields are what parametersSel selects.
var parameterFields = []string{
	"PullRequestParameters.allowedMergeMethods", "PullRequestParameters.dismissStaleReviewsOnPush", "PullRequestParameters.dismissalRestriction",
	"DismissalRestriction.enabled", "DismissalRestriction.allowedActors",
	"PullRequestParameters.requireCodeOwnerReview", "PullRequestParameters.requireExtraApprovalForUnattributedChanges", "PullRequestParameters.requireLastPushApproval",
	"PullRequestParameters.requiredApprovingReviewCount", "PullRequestParameters.requiredReviewThreadResolution",
	"RequiredStatusChecksParameters.doNotEnforceOnCreate", "RequiredStatusChecksParameters.requiredStatusChecks", "RequiredStatusChecksParameters.strictRequiredStatusChecksPolicy",
	"StatusCheckConfiguration.context", "StatusCheckConfiguration.integrationId",
	"MergeQueueParameters.checkResponseTimeoutMinutes", "MergeQueueParameters.groupingStrategy", "MergeQueueParameters.maxEntriesToBuild", "MergeQueueParameters.maxEntriesToMerge",
	"MergeQueueParameters.mergeMethod", "MergeQueueParameters.minEntriesToMerge", "MergeQueueParameters.minEntriesToMergeWaitMinutes",
	"UpdateParameters.updateAllowsFetchAndMerge",
}

// parametersREST is parameterREST of each of a ruleset's rules.
func parametersREST(v any, present bool) (any, bool) {
	rules := list(v)
	out := make([]any, 0, len(rules))
	for _, r := range rules {
		out = append(out, parameterREST(obj(r)["parameters"]))
	}
	return out, present
}

// parameterREST is REST's parameters with whoever may dismiss a review by kind
// and ID, as parameterGQL has them.
func parameterREST(v any) any {
	p := obj(v)
	if p == nil {
		return nil
	}
	out := map[string]any{}
	maps.Copy(out, p)
	if d := obj(p["dismissal_restriction"]); d != nil {
		who := []any{}
		for _, a := range list(d["allowed_actors"]) {
			who = append(who, fmt.Sprintf("%v %.0f", obj(a)["type"], num(obj(a)["id"])))
		}
		out["dismissal_restriction"] = map[string]any{"enabled": d["enabled"], "allowed_actors": who}
	}
	return out
}

// parameterGQL is GraphQL's parameters as REST has them: its keys, its values in
// lower case, and nothing for a null, which REST leaves out.
func parameterGQL(c *client, v any) any {
	c.t.Helper()
	p := obj(v)
	if p == nil {
		return nil
	}
	out := inREST(p)
	if methods := list(p["allowedMergeMethods"]); methods != nil {
		out["allowed_merge_methods"] = lowerEach(p["allowedMergeMethods"])
	}
	if d := obj(p["dismissalRestriction"]); d != nil {
		who := []any{}
		for _, id := range list(d["allowedActors"]) {
			who = append(who, dismisserOf(c, str(id)))
		}
		out["dismissal_restriction"] = map[string]any{"enabled": d["enabled"], "allowed_actors": who}
	}
	return out
}

// inREST is a GraphQL object with REST's keys, the objects in its lists too, and
// without its nulls.
func inREST(o map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range o {
		if v == nil {
			continue
		}
		if all, ok := v.([]any); ok {
			items := make([]any, len(all))
			for i, x := range all {
				items[i] = x
				if m := obj(x); m != nil {
					items[i] = inREST(m)
				}
			}
			v = items
		}
		out[snake(k)] = v
	}
	return out
}

func snake(camel string) string {
	var b strings.Builder
	for _, r := range camel {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
		}
		b.WriteString(strings.ToLower(string(r)))
	}
	return b.String()
}

// dismisserOf is who a node ID names, as parameterREST has them.
func dismisserOf(c *client, id string) string {
	c.t.Helper()
	if kind, n, err := ids.ParseNode(id); err == nil && kind == ids.User {
		return fmt.Sprintf("User %d", n)
	}
	kind, _, n, err := ids.ParseRepoNode(id) // a team's is over its organisation's ID and its own
	if err != nil || kind != ids.Team {
		c.t.Fatalf("who may dismiss a review: %q: %v", id, err)
	}
	return fmt.Sprintf("Team %d", n)
}

// rulesByNode gives each branch rule its parameters, read from the node its ID
// names, so an ID that named another rule would show.
func rulesByNode(c *client, v world.Viewer, r result) result {
	c.t.Helper()
	if r.outcome != answered || len(r.rows) == 0 {
		return r
	}
	var q strings.Builder
	for i, row := range r.rows {
		fmt.Fprintf(&q, "r%d: node(id: %q) { ... on RepositoryRule { type repositoryRuleset { databaseId } %s } } ", i, str(row[ruleNode]), parametersSel)
	}
	got := c.graphql(v, "{ "+q.String()+"}")
	if out := gqlOutcome(c.t, got); out != answered {
		return result{outcome: out, detail: got.raw}
	}
	for i, row := range r.rows {
		n := obj(got.data[fmt.Sprintf("r%d", i)])
		if lower(n["type"]) != row["type"] || obj(n["repositoryRuleset"])["databaseId"] != row["ruleset"] {
			c.t.Errorf("the node of the rule %v of ruleset %v is another's: %s", row["type"], row["ruleset"], got.raw)
		}
		row[ruleParameters] = parameterGQL(c, n["parameters"])
		delete(row, ruleNode)
	}
	return r
}
