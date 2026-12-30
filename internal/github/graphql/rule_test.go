package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
)

// Card 144's reads: a branch's rule (the base world's review rule on
// acme/api's main, joined by a seeded checks rule) as BranchProtectionRule,
// and isRequired on acme/api#3's statuses and runs.

// ciAppID is acme-ci's database ID, read through a run's suite.
func ciAppID(f *fixture) int64 {
	f.t.Helper()
	checkRun(f, "acme/api", shaOf(f, "main"), "probe", `,"conclusion":"success"`)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { target { ... on Commit {
		checkSuites(first: 1) { nodes { app { databaseId } } } } } } } }`)
	nodes := arr(obj(obj(obj(obj(obj(r.Data)["repository"])["ref"])["target"])["checkSuites"])["nodes"])
	if len(nodes) != 1 {
		f.t.Fatalf("acme-ci's suite: %s", r.Raw)
	}
	return int64(num(obj(obj(nodes[0])["app"])["databaseId"]))
}

const ruleFields = `id databaseId pattern requiresApprovingReviews requiredApprovingReviewCount dismissesStaleReviews
	requiresStatusChecks requiresStrictStatusChecks requiredStatusCheckContexts requiredStatusChecks { context app { slug } }
	matchingRefs(first: 10) { totalCount nodes { name prefix } } repository { nameWithOwner }`

// TestBranchProtectionRule: the review rule alone, then with required
// checks (one any source's, one acme-ci's), by the ref, the repository's
// list and node(id:); cleared again it keeps its ID.
func TestBranchProtectionRule(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	app := ciAppID(f)
	ask := func() map[string]any {
		r := f.ask("alice", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { branchProtectionRule { `+ruleFields+` } }
			branchProtectionRules(first: 10) { totalCount nodes { id pattern } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		return obj(obj(r.Data)["repository"])
	}
	before := ask()
	rule := obj(obj(before["ref"])["branchProtectionRule"])
	id := str(rule["id"])
	if !strings.HasPrefix(id, "BPR_") || rule["pattern"] != "main" || !flag(rule["requiresApprovingReviews"]) ||
		rule["requiredApprovingReviewCount"] != float64(1) || !flag(rule["dismissesStaleReviews"]) ||
		flag(rule["requiresStatusChecks"]) || flag(rule["requiresStrictStatusChecks"]) ||
		len(arr(rule["requiredStatusCheckContexts"])) != 0 || len(arr(rule["requiredStatusChecks"])) != 0 {
		t.Errorf("the review rule alone: %v", rule)
	}
	if refs := obj(rule["matchingRefs"]); refs["totalCount"] != float64(1) || jsonString(t, refs["nodes"]) != `[{"name":"main","prefix":"refs/heads/"}]` {
		t.Errorf("matchingRefs %v", refs)
	}
	if obj(rule["repository"])["nameWithOwner"] != "acme/api" {
		t.Errorf("repository %v", rule["repository"])
	}
	if list := obj(before["branchProtectionRules"]); list["totalCount"] != float64(1) || str(obj(arr(list["nodes"])[0])["id"]) != id {
		t.Errorf("branchProtectionRules %v", list)
	}

	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "build", AppID: new(app)}}}}}))
	rule = obj(obj(ask()["ref"])["branchProtectionRule"])
	if str(rule["id"]) != id || !flag(rule["requiresStatusChecks"]) || !flag(rule["requiresStrictStatusChecks"]) ||
		jsonString(t, rule["requiredStatusCheckContexts"]) != `["ci/build","build"]` ||
		jsonString(t, rule["requiredStatusChecks"]) != `[{"app":null,"context":"ci/build"},{"app":{"slug":"acme-ci"},"context":"build"}]` {
		t.Errorf("with checks: %v", rule)
	}
	n := f.ask("alice", `{ node(id: "`+id+`") { ... on BranchProtectionRule { pattern requiredStatusCheckContexts } } }`)
	n.want(t, `{"node":{"pattern":"main","requiredStatusCheckContexts":["ci/build","build"]}}`)

	_, repoID, _, err := ids.ParseRepoNode(id)
	if err != nil {
		t.Fatal(err)
	}
	zeroID := ids.NodeInRepo(ids.BranchProtectionRule, repoID, 0)
	r := f.ask("alice", fmt.Sprintf(`{ node(id: %q) { id } }`, zeroID))
	r.wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", zeroID))
	r.wantData(t, `{"node":null}`)

	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}}}))
	rule = obj(obj(ask()["ref"])["branchProtectionRule"])
	if str(rule["id"]) != id || flag(rule["requiresStatusChecks"]) || len(arr(rule["requiredStatusChecks"])) != 0 {
		t.Errorf("cleared: %v", rule)
	}
}

func TestBranchProtectionRuleUnprotectedAndUnsupported(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("alice", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "rework-config") { branchProtectionRule { id } } } }`)
	r.want(t, `{"repository":{"ref":{"branchProtectionRule":null}}}`)
	r = f.ask("alice", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { branchProtectionRule { requiredDeploymentEnvironments } } } }`)
	if !strings.Contains(r.Raw, `"not implemented: BranchProtectionRule.requiredDeploymentEnvironments"`) {
		t.Errorf("requiredDeploymentEnvironments: %s", r.Raw)
	}
	r = f.ask("alice", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { branchProtectionRule { matchingRefs(first: 1, query: "m") { totalCount } } } } }`)
	if !strings.Contains(r.Raw, `"not implemented: BranchProtectionRule.matchingRefs(query:)"`) {
		t.Errorf("matchingRefs(query:): %s", r.Raw)
	}
}

func TestBranchProtectionRuleInstallationPermissions(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// The CI installation may see the refs but not their protection, even
	// when the resolver would have returned null or an empty connection.
	for _, tc := range []struct{ query, path, want string }{
		{`{ repository(owner: "acme", name: "api") { ref(qualifiedName: "main") { branchProtectionRule { pattern } } } }`,
			`["repository","ref","branchProtectionRule"]`, `{"repository":{"ref":{"branchProtectionRule":{"pattern":"main"}}}}`},
		{`{ repository(owner: "acme", name: "api") { ref(qualifiedName: "rework-config") { branchProtectionRule { pattern } } } }`,
			`["repository","ref","branchProtectionRule"]`, `{"repository":{"ref":{"branchProtectionRule":null}}}`},
		{`{ repository(owner: "acme", name: "api") { branchProtectionRules(first: 1) { totalCount } } }`,
			`["repository","branchProtectionRules"]`, `{"repository":{"branchProtectionRules":{"totalCount":1}}}`},
		{`{ repository(owner: "acme", name: "ops") { branchProtectionRules(first: 1) { totalCount } } }`,
			`["repository","branchProtectionRules"]`, `{"repository":{"branchProtectionRules":{"totalCount":0}}}`},
	} {
		f.ask("alice", tc.query).want(t, tc.want)
		f.ask(ciTok, tc.query).wantError(t, "FORBIDDEN", tc.path, integrationError)
	}
}

// TestIsRequired: gh pr checks' isRequired on acme/api#3's statuses and
// runs, by number and by ID, against main's rule: ci/build from anyone,
// build from acme-ci, ci/lint only from acme-ci (Bob's status isn't); false
// without a pull request; and against a ruleset's checks, beside the rule and
// alone.
func TestIsRequired(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	app := ciAppID(f)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	checkRun(f, "acme/api", head, "test", `,"status":"in_progress"`)
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "build", AppID: new(app)}, {Context: "ci/lint", AppID: new(app)}}}}}))
	pr := f.ask("alice", `{ `+rollupOf3+`id } } }`)
	prID := str(obj(obj(obj(pr.Data)["repository"])["pullRequest"])["id"])

	required := func(when, want string) {
		t.Helper()
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 100) { nodes {
		... on StatusContext { context byNumber: isRequired(pullRequestNumber: 3) byID: isRequired(pullRequestId: "`+prID+`") none: isRequired }
		... on CheckRun { name byNumber: isRequired(pullRequestNumber: 3) byID: isRequired(pullRequestId: "`+prID+`") none: isRequired } } } } } } }`)
		if len(r.Errors) != 0 {
			t.Fatalf("errors: %s", r.Raw)
		}
		nodes := arr(obj(obj(obj(obj(obj(r.Data)["repository"])["pullRequest"])["statusCheckRollup"])["contexts"])["nodes"])
		got := make([]string, 0, len(nodes))
		for _, n := range nodes {
			n := obj(n)
			name := str(n["context"]) + str(n["name"])
			got = append(got, fmt.Sprintf("%s=%v/%v/%v", name, n["byNumber"], n["byID"], n["none"]))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("isRequired by %s\n got %s\nwant %s", when, strings.Join(got, " "), want)
		}
	}
	required("the rule", "ci/build=true/true/false ci/lint=false/false/false test=false/false/false build=true/true/false")
	f.append(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: "checks", Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"}, Rules: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{{Context: "CI/lint"}, {Context: "test", AppID: new(app)}}}}}}))
	required("both", "ci/build=true/true/false ci/lint=true/true/false test=true/true/false build=true/true/false")
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleDeleted{Repo: "acme/api", Pattern: "main"}))
	required("the ruleset", "ci/build=false/false/false ci/lint=true/true/false test=true/true/false build=false/false/false")

	for _, tc := range []struct{ name, args, want string }{
		{"a missing pull request", "pullRequestNumber: 999", `"Could not resolve to a PullRequest with the number of 999."`},
		{"both arguments", `pullRequestNumber: 3, pullRequestId: "` + prID + `"`, `"not implemented: StatusContext.isRequired with both pullRequestId and pullRequestNumber"`},
	} {
		r := f.ask("dana", `{ `+rollupOf3+`statusCheckRollup { contexts(first: 1) { nodes { ... on StatusContext { isRequired(`+tc.args+`) } } } } } } }`)
		if !strings.Contains(r.Raw, tc.want) {
			t.Errorf("%s: %s", tc.name, r.Raw)
		}
	}
}

func TestIsRequiredPullRequestAccess(t *testing.T) {
	t.Parallel()
	f := rollupPermissionsFixture(t)
	head := shaOf(f, "head")
	checkRun(f, "acme/api", head, "build", `,"conclusion":"success"`)
	// Both repositories have matching requirements, so reading the wrong
	// branch would disclose a positive result. acme/ops is private, which
	// needs a paid plan.
	f.append(eventlog.By("owen", prdomain.BranchProtectionRuleEdited{Repo: "acme/api", Pattern: "main", Rule: prdomain.ProtectionRule{Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true}, Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "build"}}}}}),
		eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 976562499, PrivateRepos: 10000, Seats: 10}),
		eventlog.By("owen", prdomain.BranchProtectionRuleCreated{Repo: "acme/ops", Pattern: "main", Rule: prdomain.ProtectionRule{Checks: &prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "ci/build"}, {Context: "build"}}}}}))
	pr := f.ask("alice", `{ `+rollupOf3+`id } } other: repository(owner: "acme", name: "ops") { pullRequest(number: 2) { id } } }`)
	prID := str(lookup(pr.Data, "repository", "pullRequest", "id"))
	otherID := str(lookup(pr.Data, "other", "pullRequest", "id"))
	_, repoID, _, err := ids.ParseRepoNode(prID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, otherDBID, err := ids.ParseRepoNode(otherID)
	if err != nil {
		t.Fatal(err)
	}
	wrongRepoID := ids.NodeInRepo(ids.PullRequest, repoID, otherDBID)

	checks := f.ask("alice", commitPermissionQuery(head, `statusCheckRollup { contexts(first: 10) { nodes { ... on StatusContext { id context } ... on CheckRun { id name } } } }`))
	nodes := arr(lookup(checks.Data, "repository", "object", "statusCheckRollup", "contexts", "nodes"))
	status, run := "", ""
	for _, n := range nodes {
		switch {
		case lookup(n, "context") == "ci/build":
			status = str(lookup(n, "id"))
		case lookup(n, "name") == "build":
			run = str(lookup(n, "id"))
		}
	}
	if status == "" || run == "" {
		t.Fatalf("expected build status and run: %s", checks.Raw)
	}
	for _, tc := range []struct{ kind, id string }{{"StatusContext", status}, {"CheckRun", run}} {
		q := func(args string) string {
			return fmt.Sprintf(`{ node(id: %q) { ... on %s { isRequired%s } } }`, tc.id, tc.kind, args)
		}
		const path = `["node","isRequired"]`
		f.ask(ciTok, q("")).want(t, `{"node":{"isRequired":false}}`)
		for _, args := range []string{`(pullRequestNumber: 3)`, `(pullRequestNumber: 999)`, fmt.Sprintf(`(pullRequestId: %q)`, prID), fmt.Sprintf(`(pullRequestId: %q)`, wrongRepoID)} {
			f.ask(ciTok, q(args)).wantError(t, "FORBIDDEN", path, integrationError)
		}
		f.ask(bothCheckReads, q(`(pullRequestNumber: 3)`)).want(t, `{"node":{"isRequired":true}}`)
		f.ask(bothCheckReads, q(fmt.Sprintf(`(pullRequestId: %q)`, prID))).want(t, `{"node":{"isRequired":true}}`)
		f.ask("alice", q(fmt.Sprintf(`(pullRequestId: %q)`, otherID))).wantError(t, "NOT_IMPLEMENTED", path,
			"not implemented: "+tc.kind+".isRequired for a pull request of another repository")
		f.ask("alice", q(fmt.Sprintf(`(pullRequestId: %q)`, wrongRepoID))).wantError(t, "NOT_FOUND", path,
			fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", wrongRepoID))
	}
}
