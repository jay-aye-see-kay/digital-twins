package graphql

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rulewrite"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 231: rulesets over GraphQL. All believed.

const (
	apiRepo = `repository(owner: "acme", name: "api") { `
	onMain  = `"include":["~DEFAULT_BRANCH"]`
	acmeOn  = `{"actor":"twin","type":"org_plan_set","payload":{"org":"acme","name":%q,"space":976562499,"private_repos":10000,"seats":10}}`
)

// ruleset makes one of a repository, and returns its database ID.
func (f *fixture) ruleset(repo, name, says string) int64 {
	f.t.Helper()
	f.append(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: repo, Ruleset: twintest.JSON[prdomain.Ruleset](f.t, `{"name":"`+name+`",`+says+`}`)}))
	r, err := f.tw.Reader().Repo(f.t.Context(), auth.Viewer(world.Owner), repo)
	if err != nil {
		f.t.Fatal(err)
	}
	all, err := f.tw.Pulls().Rulesets(f.t.Context(), auth.Viewer(world.Owner), r.ID)
	if err != nil || len(all) == 0 {
		f.t.Fatalf("no ruleset made: %v", err)
	}
	return all[len(all)-1].ID
}

// editRuleset sets all that one of acme/api's says.
func (f *fixture) editRuleset(id int64, says string) {
	f.t.Helper()
	f.append(eventlog.By("owen", prdomain.RepositoryRulesetEdited{Repo: "acme/api", ID: id, Ruleset: twintest.JSON[prdomain.Ruleset](f.t, "{"+says+"}")}))
}

// wantUnder wants one error of a type that says what is in message.
func wantUnder(t *testing.T, r reply, typ, message string) {
	t.Helper()
	if len(r.Errors) != 1 || r.Errors[0]["type"] != typ || !strings.Contains(str(r.Errors[0]["message"]), message) {
		t.Errorf("%s, want %s saying %q", r.Raw, typ, message)
	}
}

// TestRulesetReads: one, all of it, and the list, with what their arguments do.
func TestRulesetReads(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	id := f.ruleset("acme/api", "trunk", `"enforcement":"active",`+onMain+`,"exclude":["refs/heads/old/*"],"rules":{"creation":true,"deletion":true,"non_fast_forward":true}`)
	f.editRuleset(id, `"name":"main line","enforcement":"active",`+onMain+`,"exclude":["refs/heads/old/*"],"rules":{"creation":true,"deletion":true,"non_fast_forward":true}`)
	two := f.ruleset("acme/api", "two", `"enforcement":"active","include":[],"rules":{}`)
	const whole = `{ __typename databaseId name target enforcement conditions { refName { include exclude } }
		source { __typename ... on Repository { nameWithOwner } } rules(first: 10) { totalCount nodes { type parameters { __typename } repositoryRuleset { name } } } }`
	r := f.ask("erin", fmt.Sprintf(`{ %s ruleset(databaseId: %d, includeParents: false) %s } }`, apiRepo, id, whole))
	r.want(t, fmt.Sprintf(`{"repository":{"ruleset":{"__typename":"RepositoryRuleset","databaseId":%d,"name":"main line","target":"BRANCH","enforcement":"ACTIVE",
		"conditions":{"refName":{"include":["~DEFAULT_BRANCH"],"exclude":["refs/heads/old/*"]}},"source":{"__typename":"Repository","nameWithOwner":"acme/api"},
		"rules":{"totalCount":3,"nodes":[{"type":"DELETION","parameters":null,"repositoryRuleset":{"name":"main line"}},
			{"type":"NON_FAST_FORWARD","parameters":null,"repositoryRuleset":{"name":"main line"}},{"type":"CREATION","parameters":null,"repositoryRuleset":{"name":"main line"}}]}}}}`, id))
	times := obj(lookup(f.ask("erin", fmt.Sprintf(`{ %s ruleset(databaseId: %d) { createdAt updatedAt } } }`, apiRepo, id)).Data, "repository", "ruleset"))
	if a, b := str(times["createdAt"]), str(times["updatedAt"]); a == "" || a >= b {
		t.Errorf("made at %q and edited at %q", a, b)
	}
	for args, want := range map[string]string{
		`first: 10`:                               `{"totalCount":2,"nodes":[{"name":"main line"},{"name":"two"}]}`,
		`last: 1, includeParents: false`:          `{"totalCount":2,"nodes":[{"name":"two"}]}`,
		`first: 10, targets: [TAG, BRANCH]`:       `{"totalCount":2,"nodes":[{"name":"main line"},{"name":"two"}]}`,
		`first: 10, targets: [TAG], after: null`:  `{"totalCount":0,"nodes":[]}`,
		`first: 1, targets: null, before: null  `: `{"totalCount":2,"nodes":[{"name":"main line"}]}`,
	} {
		f.ask("erin", `{ `+apiRepo+`rulesets(`+args+`) { totalCount nodes { name } } } }`).want(t, `{"repository":{"rulesets":`+want+`}}`)
	}
	wantUnder(t, f.ask("erin", `{ `+apiRepo+`rulesets(first: 1, targets: []) { totalCount } } }`), typeNotImplemented, "targets")
	for typ, want := range map[string]string{"CREATION": `[{"type":"CREATION"}]`, "PULL_REQUEST": `[]`, "LOCK_BRANCH": `[]`} {
		f.ask("erin", fmt.Sprintf(`{ %s ruleset(databaseId: %d) { rules(first: 5, type: %s) { nodes { type } } } } }`, apiRepo, id, typ)).
			want(t, `{"repository":{"ruleset":{"rules":{"nodes":`+want+`}}}}`)
	}
	f.ask("erin", fmt.Sprintf(`{ %s ruleset(databaseId: %d) { conditions { refName { include } } rules(first: 5) { totalCount } } } }`, apiRepo, two)).
		want(t, `{"repository":{"ruleset":{"conditions":{"refName":{"include":[]}},"rules":{"totalCount":0}}}}`)
	f.ask("erin", `{ `+apiRepo+`ruleset(databaseId: 999999) { name } } }`).want(t, `{"repository":{"ruleset":null}}`)
	wantUnder(t, f.ask("erin", fmt.Sprintf(`{ %s ruleset(databaseId: %d) { conditions { repositoryName { include } } } } }`, apiRepo, id)), typeNotImplemented, "RepositoryRuleConditions.repositoryName")
}

const past = `bypassActors(first: 10) { totalCount nodes { bypassMode organizationAdmin deployKey repositoryRoleDatabaseId repositoryRoleName
	repositoryRuleset { name } actor { __typename ... on Team { slug } ... on App { slug } ... on User { login } } } }`

// TestRulesetBypassActors: each kind of entry, for who may write the ruleset,
// and null for the rest.
func TestRulesetBypassActors(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	keeper := f.ruleReader("keeper", `,"administration":"write","members":"read"`)
	teamless := f.ruleReader("teamless", `,"administration":"write"`)
	looker := f.ruleReader("looker", `,"administration":"read"`)
	f.append(eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-gist", Login: "owen", Scopes: []string{"gist"}}))
	id := f.ruleset("acme/api", "trunk", `"enforcement":"active",`+onMain+`,"rules":{},"bypass":[{"role":"admin","mode":"always"},{"role":"maintain","mode":"always"},{"role":"write","mode":"pull_request"},`+
		`{"org_admins":true,"mode":"always"},{"team":"platform","mode":"pull_request"},{"app":"acme-ci","mode":"always"},{"user":"bob","mode":"always"}]`)
	one := fmt.Sprintf(`{ %s ruleset(databaseId: %d) { %s } } }`, apiRepo, id, past)
	entry := func(mode, role, owners, actor string) string {
		return fmt.Sprintf(`{"bypassMode":%q,"organizationAdmin":%s,"deployKey":false,%s,"repositoryRuleset":{"name":"trunk"},"actor":%s}`, mode, owners, role, actor)
	}
	role := func(id int, name string) string {
		return fmt.Sprintf(`"repositoryRoleDatabaseId":%d,"repositoryRoleName":%q`, id, name)
	}
	const none = `"repositoryRoleDatabaseId":null,"repositoryRoleName":null`
	all := []string{
		entry("ALWAYS", role(5, "admin"), "false", "null"), entry("ALWAYS", role(2, "maintain"), "false", "null"), entry("PULL_REQUEST", role(4, "write"), "false", "null"),
		entry("ALWAYS", none, "true", "null"), entry("PULL_REQUEST", none, "false", `{"__typename":"Team","slug":"platform"}`),
		entry("ALWAYS", none, "false", `{"__typename":"App","slug":"acme-ci"}`), entry("ALWAYS", none, "false", `{"__typename":"User","login":"bob"}`),
	}
	for _, viewer := range []string{"owen", keeper} {
		f.ask(viewer, one).want(t, `{"repository":{"ruleset":{"bypassActors":{"totalCount":7,"nodes":[`+strings.Join(all, ",")+`]}}}}`)
	}
	for _, viewer := range []string{"mia", "bob", "erin", looker, "token:owen-gist"} {
		f.ask(viewer, one).want(t, `{"repository":{"ruleset":{"bypassActors":null}}}`)
	}
	wantUnder(t, f.ask(teamless, one), typeNotImplemented, "a team the viewer can't see") // without members:read
	wantUnder(t, f.ask("owen", fmt.Sprintf(`{ %s ruleset(databaseId: %d) { bypassActors(first: 1) { nodes { enterpriseOwner } } } } }`, apiRepo, id)), typeNotImplemented, "enterpriseOwner")

	// A node keeps its ID while the list keeps who it names, and is for who
	// reads the list.
	nodes := `{ ` + apiRepo + fmt.Sprintf(`ruleset(databaseId: %d) { bypassActors(first: 10) { nodes { id } } } } }`, id)
	idOf := func(i int) string {
		return str(obj(arr(lookup(f.ask("owen", nodes).Data, "repository", "ruleset", "bypassActors", "nodes"))[i])["id"])
	}
	bob, seen := idOf(6), map[string]bool{}
	for i := range all {
		seen[idOf(i)] = true
		wantNode := fmt.Sprintf(`{ node(id: %q) { id ... on RepositoryRulesetBypassActor { repositoryRuleset { databaseId } } } }`, idOf(i))
		f.ask("owen", wantNode).want(t, fmt.Sprintf(`{"node":{"id":%q,"repositoryRuleset":{"databaseId":%d}}}`, idOf(i), id))
		wantUnder(t, f.ask("bob", wantNode), typeNotFound, idOf(i))
	}
	if len(seen) != len(all) {
		t.Errorf("%d IDs for %d entries", len(seen), len(all))
	}
	f.editRuleset(id, `"name":"trunk","enforcement":"active",`+onMain+`,"rules":{},"bypass":[{"user":"bob","mode":"pull_request"}]`)
	if got := idOf(0); got != bob {
		t.Errorf("bob's entry was %s, and is %s after an edit that keeps him", bob, got)
	}
	f.editRuleset(id, `"name":"trunk","enforcement":"active",`+onMain+`,"rules":{}`)
	wantUnder(t, f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } }`, bob)), typeNotFound, bob)
}

// TestRulesetViewers: who reads an active ruleset, a disabled one, and one in a
// repository they can't see, by its number, in the list and as a node.
func TestRulesetViewers(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	keeper, looker := f.ruleReader("keeper", `,"administration":"write"`), f.ruleReader("looker", `,"administration":"read"`)
	const (
		off    = `"enforcement":"disabled",` + onMain + `,"rules":{"deletion":true}`
		active = `"enforcement":"active",` + onMain + `,"rules":{"deletion":true}`
	)
	reads := func(repo string, id int64) []string {
		r, err := f.tw.Reader().Repo(t.Context(), auth.Viewer(world.Owner), repo)
		if err != nil {
			t.Fatal(err)
		}
		name := strings.TrimPrefix(repo, "acme/")
		rule := ids.InRuleset{Kind: ids.RepositoryRule, RepoID: r.ID, RulesetID: id, Key: rulewrite.RuleDeletion}
		return []string{
			fmt.Sprintf(`{ repository(owner: "acme", name: %q) { ruleset(databaseId: %d) { name } } }`, name, id),
			fmt.Sprintf(`{ repository(owner: "acme", name: %q) { rulesets(first: 5) { totalCount } } }`, name),
			fmt.Sprintf(`{ node(id: %q) { id } }`, ids.NodeRuleset(r.ID, id)),
			fmt.Sprintf(`{ node(id: %q) { id } }`, rule.Node()),
		}
	}
	api, ops := f.ruleset("acme/api", "trunk", active), f.ruleset("acme/ops", "trunk", active)
	type told struct{ typ, message string }
	ok := told{}
	check := func(what string, queries []string, want map[string]told) {
		t.Helper()
		for viewer, w := range want {
			for _, q := range queries {
				r := f.ask(viewer, q)
				if w == ok {
					if len(r.Errors) != 0 || strings.Contains(r.Raw, "null") {
						t.Errorf("%s, %s: %s: %s", what, viewer, q, r.Raw)
					}
					continue
				}
				wantUnder(t, r, w.typ, w.message)
			}
		}
	}
	lacks, unseen, hidden := told{typeNotImplemented, "R13"}, told{typeNotFound, "Could not resolve"}, told{typeNotImplemented, "R14"}
	check("active", reads("acme/api", api), map[string]told{"owen": ok, "mia": ok, "bob": ok, "erin": ok, keeper: ok, looker: ok, world.AppBot: lacks, ciTok: lacks})
	check("active, private", reads("acme/ops", ops), map[string]told{"owen": ok, "bob": ok, "erin": unseen, looker: ok})
	f.editRuleset(api, `"name":"trunk",`+off)
	check("disabled", reads("acme/api", api), map[string]told{"owen": ok, "mia": hidden, "bob": hidden, "erin": hidden, keeper: ok, looker: hidden, world.AppBot: lacks})
	// A list without it doesn't turn on it.
	f.ask("erin", `{ `+apiRepo+`rulesets(first: 5, targets: [TAG]) { totalCount } } }`).want(t, `{"repository":{"rulesets":{"totalCount":0}}}`)
	// Nor does a branch, of which a disabled one asks nothing of anybody.
	f.ask("erin", `{ `+mainRef+`rules(first: 5) { totalCount } } } }`).want(t, `{"repository":{"ref":{"rules":{"totalCount":0}}}}`)

	for _, id := range []string{"RRS_!", "RRU_!", "RRBA_!"} {
		wantUnder(t, f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } }`, id)), typeNotFound, id+"'")
	}
	for _, id := range []string{
		"RRS_lACkVXNlcgQB", // a user's, in GitHub's description
		ids.NodeRuleset(1, 1), ids.InRuleset{Kind: ids.RepositoryRule, RepoID: 1, RulesetID: 1, Key: "x"}.Node(),
	} {
		wantUnder(t, f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } }`, id)), typeNotFound, id+"'.")
	}
	wantUnder(t, f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } }`, ids.NodeInRepo(ids.RulesetBypassActor, 1, 1))), typeNotFound, "Invalid global ID template")
}

// TestRulesetPlan: a private repository whose plan has no rulesets, as REST.
func TestRulesetPlan(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const ops = `{ repository(owner: "acme", name: "ops") { %s } }`
	for _, c := range []struct{ plan, typ, message string }{{"", typeForbidden, msgProtectionPlan}, {"bronze", typeNotImplemented, `plan is "bronze"`}} {
		if c.plan != "" { // the base world has it on Free
			f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: c.plan, Space: 976562499, PrivateRepos: 10000, Seats: 10}))
		}
		for _, field := range []string{`ruleset(databaseId: 1) { id }`, `rulesets(first: 1) { totalCount }`, `ref(qualifiedName: "main") { rules(first: 1) { totalCount } }`} {
			wantUnder(t, f.ask("owen", fmt.Sprintf(ops, field)), c.typ, c.message)
		}
	}
}

// TestRefRules: a branch's rules, uncombined, in the order asked for, for
// everyone who sees the branch.
func TestRefRules(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	const both = `"enforcement":"active",` + onMain + `,"rules":{"deletion":true,"non_fast_forward":true}`
	one := f.ruleset("acme/api", "one", both)
	f.ruleset("acme/api", "two", `"enforcement":"active","include":["refs/heads/ma*"],"rules":{"deletion":true}`)
	f.ruleset("acme/api", "elsewhere", `"enforcement":"active","include":["refs/heads/rework-*"],"rules":{"creation":true}`)
	f.editRuleset(one, `"name":"one again",`+both)
	read := func(viewer, args string) string {
		t.Helper()
		r := f.ask(viewer, `{ `+mainRef+`rules(first: 10`+args+`) { nodes { type repositoryRuleset { name } } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("%s: %s", args, r.Raw)
		}
		nodes := arr(lookup(r.Data, "repository", "ref", "rules", "nodes"))
		out := make([]string, 0, len(nodes))
		for _, n := range nodes {
			out = append(out, str(obj(obj(n)["repositoryRuleset"])["name"])+" "+str(obj(n)["type"]))
		}
		return strings.Join(out, ", ")
	}
	const oneFirst, twoFirst = "one again DELETION, one again NON_FAST_FORWARD, two DELETION", "two DELETION, one again DELETION, one again NON_FAST_FORWARD"
	for args, want := range map[string]string{
		"":                oneFirst, // the schema's default: the latest updated first
		", orderBy: null": oneFirst,
		", orderBy: {field: UPDATED_AT, direction: ASC}":  twoFirst,
		", orderBy: {field: CREATED_AT, direction: ASC}":  oneFirst,
		", orderBy: {field: CREATED_AT, direction: DESC}": twoFirst,
	} {
		for _, viewer := range []string{"owen", "erin"} {
			if got := read(viewer, args); got != want {
				t.Errorf("%s of%q: %s, want %s", viewer, args, got, want)
			}
		}
	}
	wantUnder(t, f.ask("erin", `{ `+mainRef+`rules(first: 1, orderBy: {field: TYPE, direction: ASC}) { totalCount } } } }`), typeNotImplemented, "R93")
	// An App needs only to see the branch, but administration:read for the ruleset.
	f.ask(world.AppBot, `{ `+mainRef+`rules(first: 1) { totalCount nodes { type parameters { __typename } } } } } }`).
		want(t, `{"repository":{"ref":{"rules":{"totalCount":3,"nodes":[{"type":"DELETION","parameters":null}]}}}}`)
	wantUnder(t, f.ask(world.AppBot, `{ `+mainRef+`rules(first: 1) { nodes { repositoryRuleset { name } } } } } }`), typeNotImplemented, "R13")

	f.append(eventlog.By("owen", prdomain.RefCreated{Repo: "acme/api", Ref: "refs/tags/v9", SHA: f.mainOf()}))
	f.ask("erin", `{ `+apiRepo+`tag: ref(qualifiedName: "refs/tags/v9") { rules(first: 5) { totalCount } } rework: ref(qualifiedName: "rework-config") { rules(first: 5) { nodes { type } } } } }`).
		want(t, `{"repository":{"tag":{"rules":{"totalCount":0}},"rework":{"rules":{"nodes":[{"type":"CREATION"}]}}}}`)
	// Until a ruleset is about it.
	rule := `{ ` + apiRepo + `tag: ref(qualifiedName: "refs/tags/v9") { refUpdateRule { pattern } } } }`
	f.ask("erin", rule).want(t, `{"repository":{"tag":{"refUpdateRule":null}}}`)
	f.append(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "tags", Target: prdomain.TargetTag, Enforcement: prdomain.EnforcementActive, Include: []string{"refs/tags/v*"}, Rules: prdomain.RulesetRules{Update: &prdomain.UpdateRule{}}}}))
	f.ask("erin", `{ `+apiRepo+`tag: ref(qualifiedName: "refs/tags/v9") { rules(first: 5) { nodes { type repositoryRuleset { target } } } } } }`).
		want(t, `{"repository":{"tag":{"rules":{"nodes":[{"type":"UPDATE","repositoryRuleset":{"target":"TAG"}}]}}}}`)
	wantUnder(t, f.ask("erin", rule), typeNotImplemented, "R18")

	// The rule is a node, by its type.
	id := str(obj(arr(lookup(f.ask("erin", `{ `+mainRef+`rules(first: 1) { nodes { id } } } } }`).Data, "repository", "ref", "rules", "nodes"))[0])["id"])
	node := fmt.Sprintf(`{ node(id: %q) { id ... on RepositoryRule { type repositoryRuleset { databaseId } } } }`, id)
	f.ask("erin", node).want(t, fmt.Sprintf(`{"node":{"id":%q,"type":"DELETION","repositoryRuleset":{"databaseId":%d}}}`, id, one))
	f.editRuleset(one, `"name":"one","enforcement":"active",`+onMain+`,"rules":{"non_fast_forward":true}`)
	wantUnder(t, f.ask("erin", node), typeNotFound, id)
}

// mainOf is the tip of acme/api's main.
func (f *fixture) mainOf() string {
	f.t.Helper()
	return str(lookup(f.ask("owen", `{ `+mainRef+`target { oid } } } }`).Data, "repository", "ref", "target", "oid"))
}

// TestRuleParameters shows each type's parameters beneath the domain's refusal
// of those no card has built yet, with REST's (TestRulesetRulesBothWays in
// internal/github/rest) as the model.
func TestRuleParameters(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := newBase(t)
	r := &Resolver{reader: f.tw.Reader(), pulls: f.tw.Pulls()}
	repo, err := r.reader.Repo(t.Context(), auth.Viewer(world.Owner), "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	at := func(viewer string) context.Context {
		return gqlgen.WithFieldContext(auth.WithViewer(t.Context(), auth.Viewer(viewer)),
			&gqlgen.FieldContext{Object: "RepositoryRule", Field: gqlgen.CollectedField{Field: &ast.Field{Name: "parameters"}}})
	}
	people := obj(f.ask("owen", `{ user(login: "bob") { id } organization(login: "acme") { team(slug: "engineering") { id } } }`).Data)
	bob, eng := str(lookup(people, "user", "id")), str(lookup(people, "organization", "team", "id"))
	yes, no, app := true, false, int64(7)
	for _, c := range []struct {
		name  string
		rules prdomain.RulesetRules
		want  model.RuleParameters
	}{
		{name: "none", rules: prdomain.RulesetRules{Creation: true, Deletion: true, NonFastForward: true, LinearHistory: true, Signatures: true}},
		{name: "an update that says nothing", rules: prdomain.RulesetRules{Update: &prdomain.UpdateRule{}}},
		{name: "an update", rules: prdomain.RulesetRules{Update: &prdomain.UpdateRule{FetchAndMerge: &no}}, want: &model.UpdateParameters{}},
		{name: "an update that lets a fork sync", rules: prdomain.RulesetRules{Update: &prdomain.UpdateRule{FetchAndMerge: &yes}}, want: &model.UpdateParameters{UpdateAllowsFetchAndMerge: true}},
		{
			name:  "a merge queue",
			rules: prdomain.RulesetRules{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.MergeCommit, Grouping: prdomain.AllGreen, MaxBuild: 2, MinMerge: 4, MinMergeWait: 5, MaxMerge: 3, CheckTimeout: 1}},
			want: &model.MergeQueueParameters{
				CheckResponseTimeoutMinutes: 1, GroupingStrategy: model.MergeQueueGroupingStrategyAllgreen, MaxEntriesToBuild: 2, MaxEntriesToMerge: 3,
				MergeMethod: model.MergeQueueMergeMethodMerge, MinEntriesToMerge: 4, MinEntriesToMergeWaitMinutes: 5,
			},
		},
		{name: "no checks", rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{}}, want: &model.RequiredStatusChecksParameters{RequiredStatusChecks: []*model.StatusCheckConfiguration{}}},
		{
			name: "checks",
			rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: true, NotOnCreate: &yes,
				Required: []prdomain.RequiredCheck{{Context: "ci", AppID: &app}, {Context: "lint"}}}},
			want: &model.RequiredStatusChecksParameters{StrictRequiredStatusChecksPolicy: true, NotOnCreate: &yes,
				RequiredStatusChecks: []*model.StatusCheckConfiguration{{Context: "ci", IntegrationID: intp(7)}, {Context: "lint"}}},
		},
		{name: "a plain pull request", rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{}}, want: &model.PullRequestParameters{}},
		{
			name: "a pull request",
			rules: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{
				Reviews: prdomain.ReviewRule{Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true,
					Dismissers: &prdomain.ActorList{Users: []string{"bob"}, Teams: []string{"engineering"}}},
				Conversations: true, Methods: []gitmodel.MergeMethod{gitmodel.Squash, gitmodel.MergeCommit, gitmodel.Rebase}, ExtraApproval: &no,
			}},
			want: &model.PullRequestParameters{
				RequiredApprovingReviewCount: 2, DismissStaleReviewsOnPush: true, RequireCodeOwnerReview: true, RequireLastPushApproval: true, RequiredReviewThreadResolution: true,
				AllowedMergeMethods: []model.PullRequestAllowedMergeMethods{model.PullRequestAllowedMergeMethodsSquash, model.PullRequestAllowedMergeMethodsMerge, model.PullRequestAllowedMergeMethodsRebase},
				ExtraApproval:       &no, DismissalRestriction: &model.DismissalRestriction{Enabled: true, AllowedActors: []string{bob, eng}},
			},
		},
	} {
		for _, x := range rulesIn(prproj.Ruleset{Says: prdomain.Ruleset{Rules: c.rules, Target: prdomain.TargetBranch, Enforcement: prdomain.EnforcementActive}}) {
			m, err := ruleModel(x)
			if err != nil || string(m.Type) != strings.ToUpper(x.rule.Type) {
				t.Errorf("%s: %v as %v, %v", c.name, x.rule.Type, m, err)
			}
			got, err := r.ruleParameters(at("owen"), repo, x.rule)
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
			a, b := asJSON(t, got), asJSON(t, c.want)
			if a != b {
				t.Errorf("%s: %s, want %s", c.name, a, b)
			}
		}
	}

	// What a write left out has no default anyone has written down (R16).
	if got, err := r.PullRequestParameters().RequireExtraApprovalForUnattributedChanges(at("owen"), &model.PullRequestParameters{ExtraApproval: &yes}); err != nil || !got {
		t.Errorf("sent: %v, %v", got, err)
	}
	if got, err := r.RequiredStatusChecksParameters().DoNotEnforceOnCreate(at("owen"), &model.RequiredStatusChecksParameters{NotOnCreate: &yes}); err != nil || !got {
		t.Errorf("sent: %v, %v", got, err)
	}
	_, extra := r.PullRequestParameters().RequireExtraApprovalForUnattributedChanges(at("owen"), &model.PullRequestParameters{})
	_, create := r.RequiredStatusChecksParameters().DoNotEnforceOnCreate(at("owen"), &model.RequiredStatusChecksParameters{})
	dismissed := func(viewer string, who prdomain.ActorList) error {
		_, err := r.ruleParameters(at(viewer), repo, rulewrite.Rule{Type: rulewrite.RulePullRequest, PullRequest: &prdomain.PullRequestRule{Reviews: prdomain.ReviewRule{Dismissers: &who}}})
		return err
	}
	for named, err := range map[string]error{
		"R16) ": extra, "R16)": create, "R42": dismissed("owen", prdomain.ActorList{Apps: []string{"acme-ci"}}),
		"a team the viewer can't see": dismissed("erin", prdomain.ActorList{Teams: []string{"engineering"}}),
	} {
		if !errors.Is(err, ErrNotImplemented) || !strings.Contains(err.Error(), strings.TrimSpace(named)) {
			t.Errorf("%v, want a refusal naming %s", err, named)
		}
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestPullRequestParametersIsNoPullRequest: an App that sees a branch reads what
// its rules ask of a pull request without pull_requests:read.
func TestPullRequestParametersIsNoPullRequest(t *testing.T) {
	t.Parallel()
	if need := typePermissions("PullRequestParameters"); need != nil {
		t.Errorf("PullRequestParameters needs %v", need)
	}
	if typePermissions("PullRequest") == nil {
		t.Error("a pull request needs nothing")
	}
}
