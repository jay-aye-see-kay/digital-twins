package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Rulesets (card 231): REST's repos/get-repo-rulesets and
// repos/get-repo-ruleset against Repository.rulesets and ruleset, and
// repos/get-branch-rules against Ref.rules, each rule with its parameters
// (card 230, ruleParameters).

// tellRulesets gives the checks shard's world its rulesets: two with rules on
// acme/api's main, where a protection rule is too (so R18's refusal doesn't come
// up), which between them have every type the domain takes and every parameter;
// one on a branch that isn't there, which names a team that not everyone sees; one
// without rules that names who gets past it, and on another repository a disabled
// one. Every optional parameter is sent, since what one left out reads back as is
// refused by name over GraphQL (R16).
func tellRulesets(en *env) {
	en.t.Helper()
	made := func(actor, repo, says string) string {
		return `{"actor":"` + actor + `","type":"repository_ruleset_created","payload":{"repo":"` + repo + `","ruleset":{` + says + `}}}` + "\n"
	}
	en.appendEvents(eventlog.By(world.Owner, prdomain.RepositoryRulesetCreated{Repo: world.RepoAPI, Ruleset: prdomain.Ruleset{Name: "trunk", Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"}, Exclude: []string{"refs/heads/old/*"}, Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true, Dismissers: &prdomain.ActorList{Users: []string{"bob"}}}, Conversations: true, Methods: []gitmodel.MergeMethod{gitmodel.Squash, gitmodel.Rebase}, ExtraApproval: new(true)}, Checks: &prdomain.RulesetChecks{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/docs"}, {Context: "gate", AppID: new(int64(en.checks.appID))}}, NotOnCreate: new(true)}, Deletion: true, NonFastForward: true, LinearHistory: true, Signatures: true, Creation: true, Update: &prdomain.UpdateRule{FetchAndMerge: new(true)}}}}),
		eventlog.By(world.Owner, prdomain.RepositoryRulesetCreated{Repo: world.RepoAPI, Ruleset: prdomain.Ruleset{Name: "Keep main", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/ma*", "refs/heads/release"}, Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{ExtraApproval: new(false)}, Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "ci/build"}}, NotOnCreate: new(false)}, Deletion: true, Update: &prdomain.UpdateRule{FetchAndMerge: new(false)}}}}),
		eventlog.By(world.Owner, prdomain.RepositoryRulesetCreated{Repo: world.RepoAPI, Ruleset: prdomain.Ruleset{Name: "next", Enforcement: prdomain.EnforcementActive, Include: []string{"refs/heads/next"}, Rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Approvals: 1, Dismissers: &prdomain.ActorList{Teams: []string{world.TeamEng}}}, Methods: []gitmodel.MergeMethod{gitmodel.MergeCommit}, ExtraApproval: new(false)}, Update: &prdomain.UpdateRule{FetchAndMerge: new(false)}}}}),
		eventlog.By(world.Owner, prdomain.RepositoryRulesetCreated{Repo: world.RepoAPI, Ruleset: prdomain.Ruleset{Name: "open", Enforcement: prdomain.EnforcementActive, Include: []string{"~ALL"}, Bypass: []prdomain.BypassActor{{Role: orgdomain.CreatorGrant, Mode: prdomain.BypassAlways}, {Team: "platform", Mode: prdomain.BypassPullRequest}, {App: world.CIApp, Mode: prdomain.BypassAlways}, {User: "bob", Mode: prdomain.BypassPullRequest}}}}),
		eventlog.By(world.Frank, prdomain.RepositoryRulesetCreated{Repo: world.RepoDotfiles, Ruleset: prdomain.Ruleset{Name: "off", Enforcement: prdomain.EnforcementDisabled, Include: []string{"~ALL"}, Rules: prdomain.RulesetRules{Deletion: true}}}))
}

var rulesetItemCols = []column{
	{name: "id", rest: "id", gql: "databaseId"},
	{name: "node_id", rest: "node_id", gql: "id"},
	{name: "name", rest: "name", gql: "name"},
	{name: "target", rest: "target", gql: "target", gqlMap: lower},
	{name: "enforcement", rest: "enforcement", gql: "enforcement", gqlMap: lower},
	{name: "source type", rest: "source_type", gql: "source.__typename"},
	{name: "created_at", rest: "created_at", gql: "createdAt"},
	{name: "updated_at", rest: "updated_at", gql: "updatedAt"},
}

// rulesetCols are a whole ruleset's. Its source and who gets past it are behind
// unions, which a column's path can't hold: rulesetUnions adds them.
var rulesetCols = append(append([]column{}, rulesetItemCols...),
	column{name: "include", rest: "conditions.ref_name.include", gql: "conditions.refName.include"},
	column{name: "exclude", rest: "conditions.ref_name.exclude", gql: "conditions.refName.exclude"},
	column{name: "rules", rest: "rules.type", gql: "rules(first: 100).nodes.type", gqlMap: lowerEach},
	column{name: ruleParameters, rest: "rules", restMap: parametersREST},
	column{name: rulesetSource, rest: "source"},
	column{name: rulesetBypass, rest: "bypass_actors", restMap: bypassREST, absentIsNull: true},
)

const (
	rulesetSource = "source"
	rulesetBypass = "bypass actors"
	// ruleParameters are a rule's parameters, or each of a ruleset's, in REST's
	// keys and values.
	ruleParameters = "parameters"
	// ruleNode is where a branch rule's node ID is kept until its parameters are
	// read by it.
	ruleNode = "node"
)

var branchRuleCols = []column{
	{name: "type", rest: "type", gql: "type", gqlMap: lower},
	{name: "ruleset", rest: "ruleset_id", gql: "repositoryRuleset.databaseId"},
	{name: "source type", rest: "ruleset_source_type", gql: "repositoryRuleset.source.__typename"},
	{name: ruleParameters, rest: "parameters", absentIsNull: true, restMap: func(v any, present bool) (any, bool) { return parameterREST(v), present }},
}

func lowerEach(v any) any {
	all := list(v)
	out := make([]any, len(all))
	for i, x := range all {
		out[i] = lower(x)
	}
	return out
}

// bypassREST is REST's list of who gets past as rulesetUnions has GraphQL's.
func bypassREST(v any, _ bool) (any, bool) {
	if v == nil {
		return nil, true
	}
	out := []any{}
	for _, a := range list(v) {
		out = append(out, fmt.Sprintf("%v %.0f %v", obj(a)["actor_type"], num(obj(a)["actor_id"]), obj(a)["bypass_mode"]))
	}
	return out, true
}

// bypassSelection asks who gets past a ruleset.
const bypassSelection = `bypassActors(first: 100) { nodes { bypassMode organizationAdmin repositoryRoleDatabaseId
	actor { __typename ... on Team { databaseId } ... on App { databaseId } ... on User { databaseId } } } }`

// rulesetUnions adds what of a ruleset is behind a union to its GraphQL row, or
// is the refusal of it: of who may dismiss a review, by name, to a viewer who
// can't see the team, as REST refuses the whole ruleset.
func rulesetUnions(c *client, v world.Viewer, repo, id string, one result) result {
	c.t.Helper()
	r := c.graphql(v, `{ `+gqlRepoRoot(repo)+` { ruleset(databaseId: `+id+`) { source { ... on Repository { nameWithOwner } }
		`+bypassSelection+`
		rules(first: 100) { nodes { `+parametersSel+` } } } } }`)
	if out := gqlOutcome(c.t, r); out != answered {
		return result{outcome: out, detail: r.raw}
	}
	row := one.rows[0]
	rs := obj(obj(r.data["repository"])["ruleset"])
	row[rulesetSource], row[rulesetBypass] = obj(rs["source"])["nameWithOwner"], nil
	params := []any{}
	for _, n := range list(obj(rs["rules"])["nodes"]) {
		params = append(params, parameterGQL(c, obj(n)["parameters"]))
	}
	row[ruleParameters] = params
	if rs["bypassActors"] == nil {
		return one
	}
	who := []any{}
	for _, n := range list(obj(rs["bypassActors"])["nodes"]) {
		a := obj(n)
		kind, actor := str(obj(a["actor"])["__typename"]), num(obj(a["actor"])["databaseId"])
		switch {
		case a["repositoryRoleDatabaseId"] != nil:
			kind, actor = "RepositoryRole", num(a["repositoryRoleDatabaseId"])
		case a["organizationAdmin"] == true:
			kind = "OrganizationAdmin"
		case kind == "App":
			kind = "Integration"
		}
		who = append(who, fmt.Sprintf("%s %.0f %s", kind, actor, strings.ToLower(str(a["bypassMode"]))))
	}
	row[rulesetBypass] = who
	return one
}

// readsRulesets leaves out the reader installation: it lacks
// administration:read, which both APIs refuse by name (R13), REST before it
// looks for the repository. internal/github/graphql and rest test that.
func readsRulesets(v world.Viewer) bool { return !isBot(v) }

var rulesetLinks = reasoned{"_links", "an API URL and a web URL"}

func rulesetEntities() []entity {
	return []entity{
		{
			name: "repository rulesets", shard: shardChecks, ops: []string{"repos/get-repo-rulesets"}, nodeType: "RepositoryRuleset", gqlCovers: []string{"Repository.rulesets"},
			columns: rulesetItemCols, subjects: repos, viewers: readsRulesets,
			restOnly: []reasoned{rulesetLinks, {"source", "the repository's name, which the ruleset entity compares"}},
			variants: []variant{{}, {name: "branches", rest: "?targets=branch", gql: "targets: [BRANCH]"}, {name: "tags", rest: "?targets=tag", gql: "targets: [TAG]"}},
			rest: func(c *client, v world.Viewer, s string, vr variant) result {
				return restMany(c, v, "/repos/"+s+"/rulesets"+vr.rest, rulesetItemCols)
			},
			graphql: func(c *client, v world.Viewer, s string, vr variant) result {
				return gqlMany(c, v, connection{root: gqlRepoRoot(s), field: "rulesets", args: vr.gql}, rulesetItemCols)
			},
		},
		{
			name: "ruleset", shard: shardChecks, ops: []string{"repos/get-repo-ruleset"}, nodeType: "RepositoryRuleset",
			gqlCovers: slices.Concat([]string{"Repository.ruleset"}, covers("RepositoryRuleset", bypassSelection), parameterFields),
			columns:   rulesetCols, viewers: readsRulesets,
			subjects: func(c cast) []string { return c.rulesets },
			restOnly: []reasoned{rulesetLinks, {"current_user_can_bypass", "GraphQL has no field for it; tested by TestRulesetViewers in internal/github/rest"}},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, id, _ := strings.Cut(s, "#")
				return restOne(c, v, "/repos/"+repo+"/rulesets/"+id, rulesetCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, id, _ := strings.Cut(s, "#")
				r := gqlIn(c, v, gqlRepoRoot(repo), "ruleset(databaseId: "+id+")", rulesetCols)
				if r.outcome == answered && strings.Contains(r.detail, `"ruleset":null`) {
					return result{outcome: notFound, detail: r.detail} // none: REST's 404 (R91)
				}
				if r.outcome == answered {
					return rulesetUnions(c, v, repo, id, r)
				}
				return r
			},
		},
		{
			name: "branch rules", shard: shardChecks, ops: []string{"repos/get-branch-rules"}, nodeType: "RepositoryRule",
			gqlCovers: []string{"Ref.rules", "RepositoryRule.id", "RepositoryRule.parameters"},
			columns:   branchRuleCols, viewers: readsRulesets,
			subjects: func(c cast) []string { return append(append([]string{}, c.repos...), world.RepoAPI+"@"+checkBuildRef) },
			restOnly: []reasoned{{"ruleset_source", "the repository's name, which the ruleset entity compares"}},
			rest: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, branch := repoBranch(s)
				// REST has the rules of a branch that isn't there, for which
				// GraphQL has no Ref to ask.
				if there := c.get(v, "/repos/"+repo+"/branches/"+branch); there.status == http.StatusNotFound {
					return result{outcome: notFound, detail: there.raw}
				}
				return restMany(c, v, "/repos/"+repo+"/rules/branches/"+branch, branchRuleCols)
			},
			graphql: func(c *client, v world.Viewer, s string, _ variant) result {
				repo, branch := repoBranch(s)
				// REST lists them by ruleset, oldest first.
				r := gqlManyIn(c, v, connection{root: gqlRepoRoot(repo), field: "rules", args: "orderBy: {field: CREATED_AT, direction: ASC}"},
					fmt.Sprintf("ref(qualifiedName: %q)", "refs/heads/"+branch), append(slices.Clone(branchRuleCols), column{name: ruleNode, gql: "id"}))
				if r.outcome == answered && strings.Contains(r.detail, `"ref":null`) {
					return result{outcome: notFound, detail: r.detail}
				}
				return rulesByNode(c, v, r)
			},
		},
	}
}

// repoBranch is a repository and a branch of it, main for a subject that names
// none.
func repoBranch(subject string) (repo, branch string) {
	repo, branch, named := strings.Cut(subject, "@")
	if !named {
		branch = "main"
	}
	return repo, branch
}
