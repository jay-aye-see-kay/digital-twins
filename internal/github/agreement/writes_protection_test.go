package agreement

import (
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// protectionCols are a branch's rule as both APIs show the same settings.
// REST leaves a part that is off out, and GraphQL says it is off. Those
// refUpdateRule repeats are compared there too.
var protectionCols = []column{
	{name: "reviews on", rest: "required_pull_request_reviews.url", gql: "branchProtectionRule.requiresApprovingReviews", restMap: func(_ any, present bool) (any, bool) { return present, true }}, // card 177
	{name: "approvals", rest: "required_pull_request_reviews.required_approving_review_count", gql: "branchProtectionRule.requiredApprovingReviewCount", absentIsNull: true},
	{name: "dismiss stale", rest: "required_pull_request_reviews.dismiss_stale_reviews", gql: "branchProtectionRule.dismissesStaleReviews", restMap: offIfAbsent},
	{name: "checks on", rest: "required_status_checks.url", gql: "branchProtectionRule.requiresStatusChecks", restMap: func(_ any, present bool) (any, bool) { return present, true }},
	{name: "strict", rest: "required_status_checks.strict", gql: "branchProtectionRule.requiresStrictStatusChecks", restMap: offIfAbsent},
	{name: "contexts", rest: "required_status_checks.contexts", gql: "branchProtectionRule.requiredStatusCheckContexts", restMap: noneIfAbsent},
	{name: "checks", rest: "required_status_checks.checks.context", gql: "branchProtectionRule.requiredStatusChecks.context", restMap: noneIfAbsent},
	{name: "apps", rest: "required_status_checks.checks.app_id", gql: "branchProtectionRule.requiredStatusChecks.app.databaseId", restMap: noneIfAbsent},
	// Card 176.
	{name: "code owners", rest: "required_pull_request_reviews.require_code_owner_reviews", gql: "branchProtectionRule.requiresCodeOwnerReviews", restMap: offIfAbsent},
	{name: "last push", rest: "required_pull_request_reviews.require_last_push_approval", gql: "branchProtectionRule.requireLastPushApproval", restMap: offIfAbsent},
	{name: "admins", rest: "enforce_admins.enabled", gql: "branchProtectionRule.isAdminEnforced"},
	{name: "signatures", rest: "required_signatures.enabled", gql: "branchProtectionRule.requiresCommitSignatures"},
	{name: "linear history", rest: "required_linear_history.enabled", gql: "branchProtectionRule.requiresLinearHistory"},
	{name: "force pushes", rest: "allow_force_pushes.enabled", gql: "branchProtectionRule.allowsForcePushes"},
	{name: "deletions", rest: "allow_deletions.enabled", gql: "branchProtectionRule.allowsDeletions"},
	{name: "creations", rest: "block_creations.enabled", gql: "branchProtectionRule.blocksCreations"},
	{name: "conversations", rest: "required_conversation_resolution.enabled", gql: "branchProtectionRule.requiresConversationResolution"},
	{name: "lock", rest: "lock_branch.enabled", gql: "branchProtectionRule.lockBranch"},
	{name: "fork syncing", rest: "allow_fork_syncing.enabled", gql: "branchProtectionRule.lockAllowsFetchAndMerge"},
	{name: "update: approvals", rest: "required_pull_request_reviews.required_approving_review_count", gql: "refUpdateRule.requiredApprovingReviewCount", absentIsNull: true},
	{name: "update: code owners", rest: "required_pull_request_reviews.require_code_owner_reviews", gql: "refUpdateRule.requiresCodeOwnerReviews", restMap: offIfAbsent},
	{name: "update: contexts", rest: "required_status_checks.contexts", gql: "refUpdateRule.requiredStatusCheckContexts", restMap: noneIfAbsent},
	{name: "update: signatures", rest: "required_signatures.enabled", gql: "refUpdateRule.requiresSignatures"},
	{name: "update: linear history", rest: "required_linear_history.enabled", gql: "refUpdateRule.requiresLinearHistory"},
	{name: "update: force pushes", rest: "allow_force_pushes.enabled", gql: "refUpdateRule.allowsForcePushes"},
	{name: "update: deletions", rest: "allow_deletions.enabled", gql: "refUpdateRule.allowsDeletions"},
	{name: "update: creations", rest: "block_creations.enabled", gql: "refUpdateRule.blocksCreations"},
	{name: "update: conversations", rest: "required_conversation_resolution.enabled", gql: "refUpdateRule.requiresConversationResolution"},
	// GraphQL has one list of all three kinds, which allowedOf sorts.
	{name: bypassUsers, rest: "required_pull_request_reviews.bypass_pull_request_allowances.users.login", restMap: noneIfAbsent},
	{name: bypassTeams, rest: "required_pull_request_reviews.bypass_pull_request_allowances.teams.slug", restMap: noneIfAbsent},
	{name: bypassApps, rest: "required_pull_request_reviews.bypass_pull_request_allowances.apps.slug", restMap: noneIfAbsent},
	// Card 175, sorted the same way.
	{name: "restricted", rest: "restrictions.url", gql: "branchProtectionRule.restrictsPushes", restMap: func(_ any, present bool) (any, bool) { return present, true }},
	{name: pushUsers, rest: "restrictions.users.login", restMap: noneIfAbsent},
	{name: pushTeams, rest: "restrictions.teams.slug", restMap: noneIfAbsent},
	{name: pushApps, rest: "restrictions.apps.slug", restMap: noneIfAbsent},
	// Card 179, sorted the same way.
	{name: "dismissals restricted", rest: "required_pull_request_reviews.dismissal_restrictions.url", gql: "branchProtectionRule.restrictsReviewDismissals", restMap: func(_ any, present bool) (any, bool) { return present, true }},
	{name: dismissUsers, rest: "required_pull_request_reviews.dismissal_restrictions.users.login", restMap: noneIfAbsent},
	{name: dismissTeams, rest: "required_pull_request_reviews.dismissal_restrictions.teams.slug", restMap: noneIfAbsent},
	{name: dismissApps, rest: "required_pull_request_reviews.dismissal_restrictions.apps.slug", restMap: noneIfAbsent},
}

const (
	bypassUsers = "bypass users"
	bypassTeams = "bypass teams"
	bypassApps  = "bypass apps"
	pushUsers   = "push users"
	pushTeams   = "push teams"
	pushApps    = "push apps"

	dismissUsers = "dismiss users"
	dismissTeams = "dismiss teams"
	dismissApps  = "dismiss apps"
)

// allowedOf adds who may skip a branch's pull request, push to it and dismiss its reviews,
// to a GraphQL row, by kind as REST has them.
func allowedOf(c *client, v world.Viewer, repo, ref string, row fact) {
	c.t.Helper()
	const actors = `(first: 100) { nodes { actor { __typename ... on User { login } ... on Team { slug } ... on App { slug } } } }`
	r := c.graphql(v, "{ "+gqlRepoRoot(repo)+" { ref(qualifiedName: "+strconv.Quote("refs/heads/"+ref)+`) { branchProtectionRule {
		bypassPullRequestAllowances`+actors+` pushAllowances`+actors+` reviewDismissalAllowances`+actors+` } } } }`)
	if out := gqlOutcome(c.t, r); out != answered {
		c.t.Fatalf("the lists of %s@%s: %s %s", repo, ref, out, r.raw)
	}
	for list, columns := range map[string][3]string{
		"bypassPullRequestAllowances": {bypassUsers, bypassTeams, bypassApps}, "pushAllowances": {pushUsers, pushTeams, pushApps},
		"reviewDismissalAllowances": {dismissUsers, dismissTeams, dismissApps},
	} {
		found, _ := lookup(r.data, "repository.ref.branchProtectionRule."+list+".nodes.actor", plainKey)
		who, _ := found.([]any)
		named := map[string][]any{"User": {}, "Team": {}, "App": {}}
		for _, a := range who {
			kind, _ := obj(a)["__typename"].(string)
			name := obj(a)["slug"]
			if kind == "User" {
				name = obj(a)["login"]
			}
			named[kind] = append(named[kind], name)
		}
		row[columns[0]], row[columns[1]], row[columns[2]] = named["User"], named["Team"], named["App"]
	}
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
			{"url", "an API URL"}, {"*.url", "an API URL"}, {"*.contexts_url", "an API URL"}, {"*.users_url", "an API URL"}, {"*.teams_url", "an API URL"},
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
			if r.outcome == answered {
				allowedOf(c, v, repo, ref, r.rows[0])
			}
			return r
		},
	}
}

// TestProtectionRESTWritesReadBackAcrossAPIs (cards 167 to 169, 174 to 176 and 179): each REST write of a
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
		pushing = path + "/restrictions"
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
			{pushing, whole["restrictions"]},
			{pushing + "/users", obj(whole["restrictions"])["users"]},
			{pushing + "/teams", obj(whole["restrictions"])["teams"]},
			{pushing + "/apps", obj(whole["restrictions"])["apps"]},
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
	send("PATCH the bypass list", http.MethodPatch, reviews, `{"bypass_pull_request_allowances":{"users":["bob"],"teams":["platform"],"apps":["`+world.CIApp+`"]}}`, http.StatusOK, true)
	// Card 179.
	send("PATCH the strict settings", http.MethodPatch, reviews, `{"require_code_owner_reviews":true,"require_last_push_approval":true,"dismissal_restrictions":{"users":["bob"],"teams":["platform"]}}`, http.StatusOK, true)
	w.want("PATCH the strict settings", reviews, map[string]any{"require_code_owner_reviews": true, "require_last_push_approval": true})
	send("PATCH dismissals off", http.MethodPatch, reviews, `{"dismissal_restrictions":{}}`, http.StatusOK, true)
	for _, at := range []string{checked, reviews, path} { // the parts, then the rule
		send("DELETE "+at, http.MethodDelete, at, "", http.StatusNoContent, at != path)
	}
	send("PUT every switch on", http.MethodPut, path, `{"required_status_checks":null,"enforce_admins":true,"required_pull_request_reviews":null,"restrictions":null,
		"required_linear_history":true,"allow_force_pushes":true,"allow_deletions":true,"required_conversation_resolution":true,"lock_branch":true,"allow_fork_syncing":true}`, http.StatusOK, true)
	// Card 175.
	send("PUT restrictions", http.MethodPut, path, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":{"users":["bob"],"teams":[]},"block_creations":true}`, http.StatusOK, true)
	w.want("PUT restrictions", path, map[string]any{"block_creations": map[string]any{"enabled": true}})
	send("POST users", http.MethodPost, pushing+"/users", `["owen"]`, http.StatusOK, true)
	send("POST teams", http.MethodPost, pushing+"/teams", `["platform"]`, http.StatusOK, true)
	w.en.appendEvents(eventlog.By("owen", orgdomain.AppRegistered{Slug: "shipper", Name: "Shipper", Owner: "acme", URL: "https://acme.test/shipper", Permissions: map[string]string{"contents": "write", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "shipper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "write", "metadata": "read"}}))
	send("POST apps", http.MethodPost, pushing+"/apps", `["shipper"]`, http.StatusOK, true)
	send("DELETE apps", http.MethodDelete, pushing+"/apps", `["shipper"]`, http.StatusOK, true)
	send("PUT apps", http.MethodPut, pushing+"/apps", `["shipper"]`, http.StatusOK, true)
	send("DELETE users", http.MethodDelete, pushing+"/users", `["bob"]`, http.StatusOK, true)
	send("PUT users", http.MethodPut, pushing+"/users", `["bob","alice"]`, http.StatusOK, true)
	send("DELETE teams", http.MethodDelete, pushing+"/teams", `["platform"]`, http.StatusOK, true)
	send("PUT teams", http.MethodPut, pushing+"/teams", `["platform"]`, http.StatusOK, true)
	send("DELETE restrictions", http.MethodDelete, pushing, "", http.StatusNoContent, true)
	w.want("DELETE restrictions", path, map[string]any{"block_creations": map[string]any{"enabled": false}})
	send("PUT block_creations alone", http.MethodPut, path, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null,"block_creations":true}`, http.StatusOK, true)
	w.want("PUT block_creations alone", path, map[string]any{"block_creations": map[string]any{"enabled": false}})
	send("PUT nothing on", http.MethodPut, path, `{"required_status_checks":null,"enforce_admins":null,"required_pull_request_reviews":null,"restrictions":null}`, http.StatusOK, true)
}

// TestProtectionMutationsReadBackAcrossAPIs (card 177): a rule GraphQL writes on
// a pattern reads back the same through both APIs on every branch it matches,
// as the rule and as the branches' protected flag, and as the write meant.
func TestProtectionMutationsReadBackAcrossAPIs(t *testing.T) {
	t.Parallel()
	w := newSettingsWriter(t)
	const repo = "acme/api"
	read := w.cl.graphql(w.owen, `{ `+gqlRepoRoot(repo)+` { id } user(login: "bob") { id } organization(login: "acme") { team(slug: "platform") { id } } }`).data
	bob, team := str(obj(read["user"])["id"]), str(obj(obj(read["organization"])["team"])["id"])
	branches := branchEntities()[1]
	send := func(step, mutation, input, selection string, protected ...string) map[string]any {
		t.Helper()
		g := w.cl.graphql(w.owen, `mutation { `+mutation+`(input: {`+input+`}) { `+selection+` } }`)
		if len(g.errors) > 0 {
			t.Fatalf("%s: %s", step, g.raw)
		}
		entityAgrees(t, w.en, branches, repo, "owen", "alice", "erin", "")
		for _, branch := range []string{"rework-config", "rework-routes", "readme-badges"} {
			entityAgrees(t, w.en, protectionEntity(), repo+"@"+branch, "owen")
			w.want(step, "/repos/"+repo+"/branches/"+branch, map[string]any{"protected": slices.Contains(protected, branch)})
		}
		return obj(g.data[mutation])
	}
	const rework = "/repos/" + repo + "/branches/rework-config/protection"
	made := send("create", "createBranchProtectionRule", `repositoryId: `+strconv.Quote(str(obj(read["repository"])["id"]))+`, pattern: "rework-*",
		requiresApprovingReviews: true, requiredApprovingReviewCount: 2, dismissesStaleReviews: true, bypassPullRequestActorIds: ["`+bob+`", "`+team+`"],
		requiresStatusChecks: true, requiresStrictStatusChecks: true, requiredStatusChecks: [{context: "unseen"}, {context: "ci/any", appId: "any"}], requiresCommitSignatures: true`,
		`branchProtectionRule { id }`, "rework-config", "rework-routes")
	w.want("create", rework+"/required_pull_request_reviews", map[string]any{"required_approving_review_count": 2, "dismiss_stale_reviews": true})
	w.want("create", rework+"/required_status_checks", map[string]any{"strict": true, "contexts": []any{"unseen", "ci/any"}})
	rule := `branchProtectionRuleId: ` + strconv.Quote(str(obj(made["branchProtectionRule"])["id"]))
	update := func(step, input string, protected ...string) {
		t.Helper()
		send(step, "updateBranchProtectionRule", rule+", "+input, `clientMutationId`, protected...)
	}
	update("parts", `requiredApprovingReviewCount: 0, bypassPullRequestActorIds: [], requiresStatusChecks: false`, "rework-config", "rework-routes")
	w.want("parts", rework+"/required_pull_request_reviews", map[string]any{"required_approving_review_count": 0, "dismiss_stale_reviews": true})
	update("strict reviews", `requiresCodeOwnerReviews: true, requireLastPushApproval: true, restrictsReviewDismissals: true, reviewDismissalActorIds: ["`+bob+`", "`+team+`"]`, "rework-config", "rework-routes") // card 179
	w.want("strict reviews", rework+"/required_pull_request_reviews", map[string]any{"require_code_owner_reviews": true, "require_last_push_approval": true})
	update("switches", `requiresApprovingReviews: false, requiresCommitSignatures: false, isAdminEnforced: true, lockBranch: true, lockAllowsFetchAndMerge: true,
		requiresConversationResolution: true, requiresLinearHistory: true, allowsForcePushes: true, allowsDeletions: true`, "rework-config", "rework-routes")
	w.want("switches", rework, map[string]any{"required_pull_request_reviews": nil, "lock_branch": map[string]any{"enabled": true}})
	update("restriction", `restrictsPushes: true, blocksCreations: true, pushActorIds: ["`+bob+`", "`+team+`"]`, "rework-config", "rework-routes") // card 175
	w.want("restriction", rework, map[string]any{"block_creations": map[string]any{"enabled": true}})
	update("no restriction", `restrictsPushes: false`, "rework-config", "rework-routes")
	w.want("no restriction", rework, map[string]any{"restrictions": nil, "block_creations": map[string]any{"enabled": false}})
	update("pattern", `pattern: "re*-c*"`, "rework-config")
	send("delete", "deleteBranchProtectionRule", rule, `clientMutationId`)
}
