package agreement

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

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
	en.appendEvents(made(world.Owner, world.RepoAPI, `"name":"trunk","enforcement":"active","include":["~DEFAULT_BRANCH"],"exclude":["refs/heads/old/*"],"rules":{`+
		`"pull_request":{"reviews":{"approvals":2,"dismiss_stale":true,"code_owners":true,"last_push":true,"dismissers":{"users":["bob"]}},"conversations":true,"methods":["squash","rebase"],"extra_approval":true},`+
		`"checks":{"strict":true,"required":[{"context":"ci/docs"},{"context":"gate","app_id":`+fmt.Sprintf("%.0f", en.checks.appID)+`}],"not_on_create":true},`+
		`"creation":true,"deletion":true,"non_fast_forward":true,"linear_history":true,"signatures":true,"update":{"fetch_and_merge":true}}`) +
		made(world.Owner, world.RepoAPI, `"name":"Keep main","enforcement":"active","include":["refs/heads/ma*","refs/heads/release"],"rules":{`+
			`"pull_request":{"reviews":{},"extra_approval":false},"checks":{"required":[{"context":"ci/build"}],"not_on_create":false},"deletion":true,"update":{"fetch_and_merge":false}}`) +
		made(world.Owner, world.RepoAPI, `"name":"next","enforcement":"active","include":["refs/heads/next"],"rules":{"pull_request":{"reviews":{"approvals":1,"dismissers":{"teams":["`+world.TeamEng+`"]}},"methods":["merge"],"extra_approval":false},"update":{"fetch_and_merge":false}}`) +
		made(world.Owner, world.RepoAPI, `"name":"open","enforcement":"active","include":["~ALL"],"rules":{},"bypass":[{"role":"admin","mode":"always"},{"team":"platform","mode":"pull_request"},{"app":"`+world.CIApp+`","mode":"always"},{"user":"bob","mode":"pull_request"}]`) +
		made(world.Frank, world.RepoDotfiles, `"name":"off","enforcement":"disabled","include":["~ALL"],"rules":{"deletion":true}`))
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
