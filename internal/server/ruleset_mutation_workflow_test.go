package server

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestConsumerWritesRulesetsOverGraphQL follows a GraphQL-first tool that keeps
// a repository's rulesets as its configuration says: it makes one with a rule
// about pull requests, reads it and sends back what it read with one rule more,
// disables it, and deletes it. REST has each change, and the branch's rules
// follow. A second of the name is refused, and an organisation's by name.
//
// Source: https://docs.github.com/en/graphql/reference/mutations#createrepositoryruleset.
// Believed: no recording has a ruleset.
func TestConsumerWritesRulesetsOverGraphQL(t *testing.T) { //nolint:funlen // one workflow, step by step
	t.Parallel()
	admin := newLifecycleClient(t)
	admin.token = world.Token(world.Owner)
	var found struct {
		Repository, Organization struct{ ID string }
	}
	admin.graphql(`{ repository(owner: "acme", name: "api") { id } organization(login: "acme") { id } }`, &found)
	send := func(mutation string, input map[string]any, into any) {
		t.Helper()
		data, errs := admin.graphqlVars(mutation, map[string]any{"input": input})
		if len(errs) != 0 {
			t.Fatalf("%s: %v", mutation, errs)
		}
		decodeJSON(t, data, into)
	}
	const create = `mutation($input: CreateRepositoryRulesetInput!) { createRepositoryRuleset(input: $input) { clientMutationId ruleset {
		id databaseId rules(first: 10) { nodes { id type parameters { ... on PullRequestParameters {
			allowedMergeMethods dismissStaleReviewsOnPush requireCodeOwnerReview requireLastPushApproval requiredApprovingReviewCount requiredReviewThreadResolution } ... on MergeQueueParameters {
			checkResponseTimeoutMinutes groupingStrategy maxEntriesToBuild maxEntriesToMerge mergeMethod minEntriesToMerge minEntriesToMergeWaitMinutes } } } } } } }`
	const update = `mutation($input: UpdateRepositoryRulesetInput!) { updateRepositoryRuleset(input: $input) { ruleset { id enforcement } } }`
	pull := map[string]any{
		"allowedMergeMethods": []any{"SQUASH"}, "dismissStaleReviewsOnPush": true, "requireCodeOwnerReview": false,
		"requireLastPushApproval": false, "requiredApprovingReviewCount": 1, "requiredReviewThreadResolution": true,
	}
	input := map[string]any{
		"clientMutationId": "keep", "sourceId": found.Repository.ID, "name": "trunk", "target": "BRANCH", "enforcement": "ACTIVE",
		"conditions": map[string]any{"refName": map[string]any{"include": []any{"~DEFAULT_BRANCH"}, "exclude": []any{}}},
		"rules":      []any{map[string]any{"type": "PULL_REQUEST", "parameters": map[string]any{"pullRequest": pull}}, map[string]any{"type": "DELETION"}},
	}
	type rule struct {
		ID, Type   string
		Parameters map[string]any
	}
	var made struct {
		CreateRepositoryRuleset struct {
			ClientMutationID string
			Ruleset          struct {
				ID         string
				DatabaseID int64
				Rules      struct{ Nodes []rule }
			}
		}
	}
	send(create, input, &made)
	rs := made.CreateRepositoryRuleset.Ruleset
	if made.CreateRepositoryRuleset.ClientMutationID != "keep" || len(rs.Rules.Nodes) != 2 {
		t.Fatalf("made %+v", made)
	}
	self := fmt.Sprintf("/repos/acme/api/rulesets/%d", rs.DatabaseID)
	if read := admin.object(admin.do(http.MethodGet, self, ""), http.StatusOK); read["node_id"] != rs.ID || read["name"] != "trunk" || read["enforcement"] != "active" {
		t.Errorf("REST has %v, want %s", read, rs.ID)
	}
	held := func() string {
		t.Helper()
		rules := admin.list(admin.do(http.MethodGet, "/repos/acme/api/rules/branches/main", ""))
		out := make([]string, 0, len(rules))
		for _, r := range rules {
			out = append(out, fmt.Sprint(r["type"]))
		}
		return strings.Join(out, " ")
	}
	if got := held(); got != "pull_request deletion" {
		t.Errorf("main is held by %q", got)
	}

	// What it read, sent back with a rule more.
	back := append(make([]any, 0, 1+len(rs.Rules.Nodes)), map[string]any{"type": "NON_FAST_FORWARD"})
	for _, r := range rs.Rules.Nodes {
		sent := map[string]any{"id": r.ID, "type": r.Type}
		if r.Type == "PULL_REQUEST" {
			sent["parameters"] = map[string]any{"pullRequest": r.Parameters}
		}
		back = append(back, sent)
	}
	var changed struct {
		UpdateRepositoryRuleset struct {
			Ruleset struct{ ID, Enforcement string }
		}
	}
	send(update, map[string]any{"repositoryRulesetId": rs.ID, "rules": back}, &changed)
	if got := held(); got != "pull_request deletion non_fast_forward" || changed.UpdateRepositoryRuleset.Ruleset.ID != rs.ID {
		t.Errorf("main is held by %q, of %+v", got, changed)
	}
	send(update, map[string]any{"repositoryRulesetId": rs.ID, "enforcement": "DISABLED"}, &changed)
	if got := held(); got != "" || changed.UpdateRepositoryRuleset.Ruleset.Enforcement != "DISABLED" {
		t.Errorf("disabled, main is held by %q, of %+v", got, changed)
	}

	for source, says := range map[string]string{found.Repository.ID: "Name must be unique", found.Organization.ID: "an organisation as its sourceId"} {
		input["sourceId"] = source
		if _, errs := admin.graphqlVars(create, map[string]any{"input": input}); len(errs) != 1 || !strings.Contains(errs[0], says) {
			t.Errorf("%v, want a refusal saying %q", errs, says)
		}
	}
	var gone map[string]any
	send(`mutation($input: DeleteRepositoryRulesetInput!) { deleteRepositoryRuleset(input: $input) { clientMutationId } }`, map[string]any{"repositoryRulesetId": rs.ID}, &gone)
	admin.object(admin.do(http.MethodGet, self, ""), http.StatusNotFound)
}

// rulesetReads is all that either API reads of acme/api's rulesets as someone,
// without the server's own address.
func rulesetReads(c lifecycleClient, id int64) string {
	c.t.Helper()
	const at = "/repos/acme/api/rulesets"
	var out strings.Builder
	for _, path := range []string{at, fmt.Sprintf("%s/%d", at, id), fmt.Sprintf("%s/%d/history", at, id), "/repos/acme/api/rules/branches/main"} {
		r := c.do(http.MethodGet, path, "")
		fmt.Fprintf(&out, "%s: %d %s\n", path, r.status, strings.ReplaceAll(r.body, c.srv.URL, ""))
	}
	data, errs := c.graphqlVars(`query($id: Int!) { repository(owner: "acme", name: "api") { ruleset(databaseId: $id) {
		id name target enforcement createdAt updatedAt conditions { refName { include exclude } }
		bypassActors(first: 10) { nodes { id bypassMode organizationAdmin repositoryRoleDatabaseId actor { ... on Team { slug } ... on App { slug } ... on User { login } } } }
		rules(first: 10) { nodes { id type parameters { ... on UpdateParameters { updateAllowsFetchAndMerge } ... on PullRequestParameters {
			allowedMergeMethods dismissStaleReviewsOnPush dismissalRestriction { enabled allowedActors } requireCodeOwnerReview requireLastPushApproval
			requiredApprovingReviewCount requiredReviewThreadResolution } } } } } } }`, map[string]any{"id": id})
	fmt.Fprintf(&out, "GraphQL: %s %v\n", data, errs)
	return out.String()
}

// TestRulesetWritesAreTheSameEvent: each ruleset write, sent over REST to one
// twin and as its mutation to another from the same seed and clock, appends the
// same event and reads back the same over both APIs, and what one API refuses
// the other does.
func TestRulesetWritesAreTheSameEvent(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	rest, restTwin := newLifecycleTwin(t)
	gql, gqlTwin := newLifecycleTwin(t)
	before := restTwin.Status().Seq
	owner := world.Token(world.Owner)
	rest.token, gql.token = owner, owner
	var who struct {
		Repository   struct{ ID string }
		User         struct{ DatabaseID int64 }
		Organization struct {
			ID   string
			Team struct{ DatabaseID int64 }
		}
	}
	gql.graphql(`{ repository(owner: "acme", name: "api") { id } user(login: "bob") { databaseId } organization(login: "acme") { id team(slug: "platform") { databaseId } } }`, &who)
	var app struct{ ID int64 }
	readerDecode(t, rest.do(http.MethodGet, "/apps/"+world.CIApp, ""), http.StatusOK, &app)
	org := asObject(rest.object(rest.do(http.MethodGet, "/repos/acme/api", ""), http.StatusOK)["owner"])["id"]
	orgID, ok := org.(float64)
	if !ok {
		t.Fatalf("no owner: %v", org)
	}
	bob, team, ci := ids.Node(ids.User, who.User.DatabaseID), ids.TeamNode(int64(orgID), who.Organization.Team.DatabaseID), ids.Node(ids.App, app.ID)
	// The first event made is the ruleset the later writes are about.
	id := before + 1
	const path = "/repos/acme/api/rulesets"
	var node string

	const cond, gqlCond = `"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":["refs/heads/old/*"]}}`, `conditions: {refName: {include: ["~DEFAULT_BRANCH"], exclude: ["refs/heads/old/*"]}}`
	const queue = `{"type":"merge_queue","parameters":{"check_response_timeout_minutes":60,"grouping_strategy":"ALLGREEN","max_entries_to_build":5,"max_entries_to_merge":4,"merge_method":"SQUASH","min_entries_to_merge":1,"min_entries_to_merge_wait_minutes":3}}`
	const queueQL = `{type: MERGE_QUEUE, parameters: {mergeQueue: {checkResponseTimeoutMinutes: 60, groupingStrategy: ALLGREEN, maxEntriesToBuild: 5, maxEntriesToMerge: 4, mergeMethod: SQUASH, minEntriesToMerge: 1, minEntriesToMergeWaitMinutes: 3}}}`
	const five, gqlFive = `"dismiss_stale_reviews_on_push":true,"require_code_owner_review":false,"require_last_push_approval":true,"required_approving_review_count":2,"required_review_thread_resolution":true`,
		`dismissStaleReviewsOnPush: true, requireCodeOwnerReview: false, requireLastPushApproval: true, requiredApprovingReviewCount: 2, requiredReviewThreadResolution: true`
	made := func(name, more string) string {
		return fmt.Sprintf(`{"name":%q,"enforcement":"active",%s%s}`, name, cond, more)
	}
	madeQL := func(name, more string) string {
		return fmt.Sprintf(`sourceId: %q, name: %q, enforcement: ACTIVE, %s%s`, who.Repository.ID, name, gqlCond, more)
	}
	const refusedNI, refusedState = "NOT_IMPLEMENTED", "UNPROCESSABLE"
	events := 0
	for _, step := range []struct {
		name, method, body, input string
		as                        string // owen unless said
		typ, says                 string // the refusal's GraphQL type and what both say; none for a write
		silent                    bool   // a write that changes nothing
	}{
		{name: "made", method: http.MethodPost,
			body: made("trunk", fmt.Sprintf(`,"target":"branch","rules":[{"type":"deletion"},{"type":"update","parameters":{"update_allows_fetch_and_merge":true}},{"type":"creation"},
				{"type":"pull_request","parameters":{%s,"allowed_merge_methods":["squash","merge"],"dismissal_restriction":{"enabled":true,"allowed_actors":[{"id":%d,"type":"User"},{"id":%d,"type":"Team"}]}}}]`,
				five, who.User.DatabaseID, who.Organization.Team.DatabaseID)),
			input: madeQL("trunk", fmt.Sprintf(`, target: BRANCH, rules: [{type: DELETION}, {type: UPDATE, parameters: {update: {updateAllowsFetchAndMerge: true}}}, {type: CREATION},
				{type: PULL_REQUEST, parameters: {pullRequest: {%s, allowedMergeMethods: [SQUASH, MERGE], dismissalRestriction: {enabled: true, allowedActors: [%q, %q]}}}}]`, gqlFive, bob, team))},
		{name: "renamed", method: http.MethodPut, body: `{"name":"main line"}`, input: `name: "main line"`},
		{name: "nothing sent", method: http.MethodPut, body: `{}`, silent: true},
		{name: "nothing new", method: http.MethodPut, body: `{"name":"main line","enforcement":"active",` + cond + `}`, input: `name: "main line", enforcement: ACTIVE, ` + gqlCond, silent: true},
		{name: "other rules", method: http.MethodPut, body: `{"rules":[{"type":"non_fast_forward"},{"type":"update"}]}`, input: `rules: [{type: NON_FAST_FORWARD}, {type: UPDATE}]`},
		{name: "other branches", method: http.MethodPut, body: `{"conditions":{"ref_name":{"include":["refs/heads/ma*"],"exclude":[]}}}`, input: `conditions: {refName: {include: ["refs/heads/ma*"], exclude: []}}`},
		{name: "disabled", method: http.MethodPut, body: `{"enforcement":"disabled"}`, input: `enforcement: DISABLED`},
		{name: "no rules, and who gets past", method: http.MethodPut,
			body: fmt.Sprintf(`{"rules":[],"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"always"},{"actor_id":null,"actor_type":"OrganizationAdmin","bypass_mode":"pull_request"},
				{"actor_id":%d,"actor_type":"Team","bypass_mode":"always"},{"actor_id":%d,"actor_type":"Integration","bypass_mode":"always"},{"actor_id":%d,"actor_type":"User","bypass_mode":"pull_request"}]}`,
				who.Organization.Team.DatabaseID, app.ID, who.User.DatabaseID),
			input: fmt.Sprintf(`rules: [], bypassActors: [{repositoryRoleDatabaseId: 5, bypassMode: ALWAYS}, {organizationAdmin: true, bypassMode: PULL_REQUEST},
				{actorId: %q, bypassMode: ALWAYS}, {actorId: %q, bypassMode: ALWAYS}, {actorId: %q, bypassMode: PULL_REQUEST}]`, team, ci, bob)},
		{name: "nobody gets past", method: http.MethodPut, body: `{"bypass_actors":[]}`, input: `bypassActors: []`},
		{name: "about tags", method: http.MethodPut, body: `{"target":"tag","conditions":{"ref_name":{"include":["refs/tags/v*"],"exclude":[]}},"rules":[{"type":"update"},{"type":"required_signatures"}]}`,
			input: `target: TAG, conditions: {refName: {include: ["refs/tags/v*"], exclude: []}}, rules: [{type: UPDATE}, {type: REQUIRED_SIGNATURES}]`},
		{name: "about branches again", method: http.MethodPut, body: `{"target":"branch","conditions":{"ref_name":{"include":["refs/heads/ma*"],"exclude":[]}},"rules":[]}`,
			input: `target: BRANCH, conditions: {refName: {include: ["refs/heads/ma*"], exclude: []}}, rules: []`},
		{name: "a merge queue", method: http.MethodPut, body: `{"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[` + queue + `]}`,
			input: `conditions: {refName: {include: ["~DEFAULT_BRANCH"], exclude: []}}, rules: [` + queueQL + `]`},
		{name: "no merge queue", method: http.MethodPut, body: `{"conditions":{"ref_name":{"include":["refs/heads/ma*"],"exclude":[]}},"rules":[]}`,
			input: `conditions: {refName: {include: ["refs/heads/ma*"], exclude: []}}, rules: []`},

		{name: "a second of the name", method: http.MethodPost, body: made("main line", ""), input: madeQL("main line", ""), typ: refusedState, says: "Name must be unique"},
		{name: "by a writer", method: http.MethodPut, as: world.Bob, body: `{"name":"x"}`, input: `name: "x"`, typ: "FORBIDDEN"},
		{name: "deleted by a writer", method: http.MethodDelete, as: world.Bob, typ: "FORBIDDEN"},
		{name: "in another case", method: http.MethodPost, body: made("Main Line", ""), input: madeQL("Main Line", ""), typ: refusedNI, says: "(R21)"},
		{name: "no ref_name", method: http.MethodPut, body: `{"conditions":{}}`, input: `conditions: {}`, typ: refusedNI, says: "(R1)"},
		{name: "a bare branch", method: http.MethodPut, body: `{"conditions":{"ref_name":{"include":["main"],"exclude":[]}}}`, input: `conditions: {refName: {include: ["main"], exclude: []}}`, typ: refusedNI, says: "(R1)"},
		{name: "no name", method: http.MethodPut, body: `{"name":""}`, input: `name: ""`, typ: refusedNI, says: "a ruleset needs a name"},
		{name: "about tags, with branches' names", method: http.MethodPut, body: `{"target":"tag"}`, input: `target: TAG`, typ: refusedNI, says: "(R1)"},
		{name: "about pushes", method: http.MethodPut, body: `{"target":"push"}`, input: `target: PUSH`, typ: refusedNI, says: "the target push"},
		{name: "evaluated", method: http.MethodPut, body: `{"enforcement":"evaluate"}`, input: `enforcement: EVALUATE`, typ: refusedNI, says: "the enforcement evaluate"},
		{name: "a rule without a model", method: http.MethodPut, body: `{"rules":[{"type":"lock_branch"}]}`, input: `rules: [{type: LOCK_BRANCH}]`, typ: refusedNI, says: "the rule lock_branch"},
		{name: "a merge queue on a pattern", method: http.MethodPut, body: `{"rules":[` + queue + `]}`, input: `rules: [` + queueQL + `]`, typ: refusedState, says: "Invalid rule 'merge_queue': Wildcard ref names are not supported when merge queue is enabled"},
		{name: "a merge queue that needs only its head green", method: http.MethodPut, body: `{"conditions":{"ref_name":{"include":["~DEFAULT_BRANCH"],"exclude":[]}},"rules":[` + strings.Replace(queue, "ALLGREEN", "HEADGREEN", 1) + `]}`,
			input: `conditions: {refName: {include: ["~DEFAULT_BRANCH"], exclude: []}}, rules: [` + strings.Replace(queueQL, "ALLGREEN", "HEADGREEN", 1) + `]`, typ: refusedNI, says: "HEADGREEN"},
		{name: "two of one type", method: http.MethodPut, body: `{"rules":[{"type":"deletion"},{"type":"deletion"}]}`, input: `rules: [{type: DELETION}, {type: DELETION}]`, typ: refusedNI, says: "(R12)"},
		{name: "too many approvals", method: http.MethodPut,
			body:  `{"rules":[{"type":"pull_request","parameters":{` + strings.Replace(five, `count":2`, `count":11`, 1) + `}}]}`,
			input: `rules: [{type: PULL_REQUEST, parameters: {pullRequest: {` + strings.Replace(gqlFive, `Count: 2`, `Count: 11`, 1) + `}}}]`, typ: refusedNI, says: "want 0 to 10"},
		{name: "an exempt actor", method: http.MethodPut, body: `{"bypass_actors":[{"actor_id":5,"actor_type":"RepositoryRole","bypass_mode":"exempt"}]}`,
			input: `bypassActors: [{repositoryRoleDatabaseId: 5, bypassMode: EXEMPT}]`},
		{name: "deploy keys", method: http.MethodPut, body: `{"bypass_actors":[{"actor_id":null,"actor_type":"DeployKey","bypass_mode":"always"}]}`,
			input: `bypassActors: [{deployKey: true, bypassMode: ALWAYS}]`, typ: refusedNI, says: "a deploy key as a bypass actor"},
		{name: "a role that isn't there", method: http.MethodPut, body: `{"bypass_actors":[{"actor_id":1,"actor_type":"RepositoryRole","bypass_mode":"always"}]}`,
			input: `bypassActors: [{repositoryRoleDatabaseId: 1, bypassMode: ALWAYS}]`, typ: refusedNI, says: "(R5)"},

		{name: "deleted", method: http.MethodDelete},
		{name: "deleted again", method: http.MethodDelete, typ: "NOT_FOUND"},
		{name: "changed when gone", method: http.MethodPut, body: `{"name":"x"}`, input: `name: "x"`, typ: "NOT_FOUND"},
	} {
		if step.as != "" {
			rest.token, gql.token = world.Token(step.as), world.Token(step.as)
		}
		to, mutation, input := fmt.Sprintf("%s/%d", path, id), "updateRepositoryRuleset", fmt.Sprintf(`repositoryRulesetId: %q, %s`, node, step.input)
		wantStatus := http.StatusOK
		switch step.method {
		case http.MethodPost:
			to, mutation, input, wantStatus = path, "createRepositoryRuleset", step.input, http.StatusCreated
		case http.MethodDelete:
			mutation, wantStatus = "deleteRepositoryRuleset", http.StatusNoContent
		}
		if step.typ != "" {
			wantStatus = map[string]int{refusedNI: http.StatusNotImplemented, refusedState: http.StatusUnprocessableEntity, "FORBIDDEN": http.StatusForbidden, "NOT_FOUND": http.StatusNotFound}[step.typ]
		}
		var r reply
		var errs []string
		restAppended := twintest.Appended(t, restTwin, func() { r = rest.do(step.method, to, step.body) })
		appended := twintest.Appended(t, gqlTwin, func() {
			_, errs = gql.graphqlVars(`mutation { `+mutation+`(input: {`+input+`}) { clientMutationId } }`, nil)
		})
		want := 1
		if step.silent || step.typ != "" {
			want = 0
		}
		events += want
		if r.status != wantStatus || !strings.Contains(r.body, step.says) || len(restAppended) != want {
			t.Fatalf("%s, REST: %d %s, and %d events", step.name, r.status, r.body, len(restAppended))
		}
		if len(appended) != want || (len(errs) == 0) != (step.typ == "") {
			t.Fatalf("%s, GraphQL: %v, and %d events", step.name, errs, len(appended))
		}
		if step.typ != "" && (len(errs) != 1 || !strings.Contains(errs[0], `"`+step.typ+`"`) || !strings.Contains(errs[0], step.says)) {
			t.Errorf("%s, GraphQL: %v, want %s saying %q", step.name, errs, step.typ, step.says)
		}
		rest.token, gql.token = owner, owner
		a, b := rulesetReads(rest, id), rulesetReads(gql, id)
		if a != b {
			t.Errorf("%s reads as\n%s\nover REST, and over GraphQL as\n%s", step.name, a, b)
		}
		if node == "" {
			node = fmt.Sprint(rest.object(rest.do(http.MethodGet, to+fmt.Sprintf("/%d", id), ""), http.StatusOK)["node_id"])
		}
	}
	assertSameEvents(t, restTwin, gqlTwin, before, events)
}
