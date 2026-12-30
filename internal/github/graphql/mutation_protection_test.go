package graphql

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/graphql/model"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Card 177: the branch protection mutations. Every answer is believed: no
// capture sends one.

const (
	createRule = "createBranchProtectionRule"
	updateRule = "updateBranchProtectionRule"
	deleteRule = "deleteBranchProtectionRule"
)

// ruleFixture is acme/api with the node IDs its rules may name.
type ruleFixture struct {
	*fixture
	repo, bob, alice, platform, engineering, ci string
	ciID                                        int64
}

func newRuleFixture(t *testing.T) ruleFixture {
	t.Helper()
	f := newBase(t)
	r := f.ask("owen", `{ bob: user(login: "bob") { id } alice: user(login: "alice") { id } organization(login: "acme") { team(slug: "platform") { id } engineering: team(slug: "engineering") { id } } }`)
	x := ruleFixture{fixture: f, repo: repoNodeID(f, "api"), ciID: appDatabaseID(f, world.CIApp)}
	x.bob, x.alice = str(lookup(r.Data, "bob", "id")), str(lookup(r.Data, "alice", "id"))
	x.platform, x.ci = str(lookup(r.Data, "organization", "team", "id")), ids.Node(ids.App, x.ciID)
	x.engineering = str(lookup(r.Data, "organization", "engineering", "id"))
	if x.bob == "" || x.alice == "" || x.platform == "" {
		t.Fatalf("the actors: %s", r.Raw)
	}
	return x
}

// make creates a rule as the owner, and is its node ID.
func (f ruleFixture) make(pattern, settings string) string {
	f.t.Helper()
	made := mutate(f.fixture, "owen", createRule, fmt.Sprintf(`repositoryId: %q, pattern: %q, %s`, f.repo, pattern, settings), `branchProtectionRule { id }`)
	return str(obj(made["branchProtectionRule"])["id"])
}

func idList(ids ...string) string { return `["` + strings.Join(ids, `", "`) + `"]` }

// TestCreateRuleInputs: each input is the setting it names in the one event,
// and the payload is the rule as it reads afterwards.
func TestCreateRuleInputs(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	f := newRuleFixture(t)
	mutate(f.fixture, ciTok, "createCheckRun", fmt.Sprintf(`repositoryId: %q, headSha: %q, name: "compile", conclusion: SUCCESS`, f.repo, shaOf(f.fixture, "head")), `clientMutationId`)
	reviews := func(r prdomain.ReviewRule) prdomain.ProtectionRule { return prdomain.ProtectionRule{Reviews: &r} }
	checks := func(c prdomain.ChecksRule) prdomain.ProtectionRule { return prdomain.ProtectionRule{Checks: &c} }
	everyone := prdomain.ActorList{Users: []string{"bob", "alice"}, Teams: []string{"platform"}, Apps: []string{"acme-ci"}}
	const review = `requiresApprovingReviews: true, requiredApprovingReviewCount: 2`
	for i, tc := range []struct {
		input string
		want  prdomain.ProtectionRule
	}{
		{``, prdomain.ProtectionRule{}},
		{`allowsDeletions: true`, prdomain.ProtectionRule{Deletions: true}},
		{`allowsForcePushes: true`, prdomain.ProtectionRule{ForcePushes: true}},
		{`isAdminEnforced: true`, prdomain.ProtectionRule{EnforceAdmins: true}},
		{`lockBranch: true`, prdomain.ProtectionRule{Lock: true}},
		{`lockAllowsFetchAndMerge: true`, prdomain.ProtectionRule{ForkSyncing: true}},
		{`requiresCommitSignatures: true`, prdomain.ProtectionRule{Signatures: true}},
		{`requiresConversationResolution: true`, prdomain.ProtectionRule{Conversations: true}},
		{`requiresLinearHistory: true`, prdomain.ProtectionRule{LinearHistory: true}},
		{review, reviews(prdomain.ReviewRule{Approvals: 2})},
		{`requiresApprovingReviews: true, requiredApprovingReviewCount: 0`, reviews(prdomain.ReviewRule{})},
		{review + `, dismissesStaleReviews: true`, reviews(prdomain.ReviewRule{Approvals: 2, DismissStale: true})},
		{
			review + `, bypassPullRequestActorIds: ` + idList(f.platform, f.bob, f.ci, f.alice),
			reviews(prdomain.ReviewRule{Approvals: 2, Bypassers: &everyone}),
		},
		// Card 179's.
		{review + `, requiresCodeOwnerReviews: true`, reviews(prdomain.ReviewRule{Approvals: 2, CodeOwners: true})},
		{review + `, requireLastPushApproval: true`, reviews(prdomain.ReviewRule{Approvals: 2, LastPush: true})},
		{review + `, restrictsReviewDismissals: true`, reviews(prdomain.ReviewRule{Approvals: 2, Dismissers: &prdomain.ActorList{}})},
		{
			review + `, restrictsReviewDismissals: true, reviewDismissalActorIds: ` + idList(f.bob, f.engineering, f.alice),
			reviews(prdomain.ReviewRule{Approvals: 2, Dismissers: &prdomain.ActorList{Users: []string{"bob", "alice"}, Teams: []string{"engineering"}}}),
		},
		{`bypassForcePushActorIds: ` + idList(f.ci, f.bob, f.alice, f.platform), prdomain.ProtectionRule{ForcePushers: &everyone}},
		// Who may push (card 175). blocksCreations is what a restriction has: it
		// goes without one (TestBlocksCreationsReverts).
		{`restrictsPushes: true`, prdomain.ProtectionRule{Pushers: &prdomain.ActorList{}}},
		{`restrictsPushes: true, pushActorIds: ` + idList(f.bob, f.engineering, f.alice), prdomain.ProtectionRule{Pushers: &prdomain.ActorList{Users: []string{"bob", "alice"}, Teams: []string{"engineering"}}}},
		{`restrictsPushes: true, blocksCreations: true`, prdomain.ProtectionRule{Pushers: &prdomain.ActorList{}, BlockCreations: true}},
		{`blocksCreations: true`, prdomain.ProtectionRule{BlockCreations: true}},
		{`requiresStatusChecks: true`, checks(prdomain.ChecksRule{})},
		{
			`requiresStatusChecks: true, requiresStrictStatusChecks: true, requiredStatusCheckContexts: ["compile", "vet"]`,
			checks(prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "compile", AppID: &f.ciID}, {Context: "vet"}}}),
		},
		{
			fmt.Sprintf(`requiresStatusChecks: true, requiredStatusChecks: [{context: "vet", appId: %q}, {context: "compile"}, {context: "unit", appId: "any"}]`, f.ci),
			checks(prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "vet", AppID: &f.ciID}, {Context: "compile", AppID: &f.ciID}, {Context: "unit"}}}),
		},
		{
			`requiresStatusChecks: true, requiredStatusCheckContexts: ["b", "a"], requiredStatusChecks: [{context: "a"}, {context: "b"}]`,
			checks(prdomain.ChecksRule{Required: []prdomain.RequiredCheck{{Context: "a"}, {Context: "b"}}}),
		},
		// A client that sends every input, as Terraform's provider does, says
		// of a part that is off that what hangs off it is off too.
		{`allowsDeletions: false, allowsForcePushes: false, blocksCreations: false, bypassForcePushActorIds: [], bypassPullRequestActorIds: [],
			dismissesStaleReviews: false, isAdminEnforced: true, lockAllowsFetchAndMerge: false, lockBranch: false, pushActorIds: [],
			requireLastPushApproval: false, requiredApprovingReviewCount: 0, requiredDeploymentEnvironments: [], requiredStatusCheckContexts: [],
			requiredStatusChecks: [], requiresApprovingReviews: false, requiresCodeOwnerReviews: false, requiresCommitSignatures: false,
			requiresConversationResolution: false, requiresDeployments: false, requiresLinearHistory: false, requiresStatusChecks: false,
			requiresStrictStatusChecks: false, restrictsPushes: false, restrictsReviewDismissals: false, reviewDismissalActorIds: []`, prdomain.ProtectionRule{EnforceAdmins: true}},
		{`requiresApprovingReviews: null, requiredStatusChecks: null, bypassForcePushActorIds: null, lockBranch: null`, prdomain.ProtectionRule{}},
	} {
		pattern := fmt.Sprintf("p%d/*", i)
		var made map[string]any
		twintest.WantAppended(t, f.tw, func() {
			made = mutate(f.fixture, "owen", createRule, fmt.Sprintf(`repositoryId: %q, pattern: %q, clientMutationId: "c", %s`, f.repo, pattern, tc.input),
				`clientMutationId branchProtectionRule { id databaseId pattern creator { login } requiresApprovingReviews requiresStatusChecks `+ruleSwitches+` }`)
		}, twintest.Want{Actor: "owen", Payload: prdomain.BranchProtectionRuleCreated{Repo: world.RepoAPI, Pattern: pattern, Rule: tc.want}})
		rule := obj(made["branchProtectionRule"])
		if made["clientMutationId"] != "c" || rule["databaseId"] != float64(f.tw.Status().Seq) || rule["pattern"] != pattern || obj(rule["creator"])["login"] != "owen" ||
			rule["requiresApprovingReviews"] != (tc.want.Reviews != nil) || rule["requiresStatusChecks"] != (tc.want.Checks != nil) {
			t.Errorf("%s: the payload %v", tc.input, made)
		}
		f.ask("owen", fmt.Sprintf(`{ node(id: %q) { ... on BranchProtectionRule { id databaseId pattern creator { login } requiresApprovingReviews requiresStatusChecks `+ruleSwitches+` } } }`, rule["id"])).
			want(t, `{"node":`+jsonString(t, rule)+`}`)
	}
}

// TestBlocksCreationsReverts: blocksCreations is taken and reads false without a
// restriction (T), and goes when the restriction is turned off, its list too.
func TestBlocksCreationsReverts(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	id := f.make("release/*", `blocksCreations: true`)
	const fields = `restrictsPushes blocksCreations pushAllowances(first: 5) { totalCount }`
	for _, step := range []struct {
		input              string
		restricts, creates bool
		listed             float64
	}{
		{`blocksCreations: true`, false, false, 0},
		{`restrictsPushes: true, blocksCreations: true, pushActorIds: ` + idList(f.bob, f.engineering), true, true, 2},
		{`isAdminEnforced: true`, true, true, 2},
		{`pushActorIds: ` + idList(f.alice), true, true, 1},
		{`restrictsPushes: false`, false, false, 0},
		{`restrictsPushes: true`, true, false, 0},
	} {
		made := mutate(f.fixture, "owen", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, %s`, id, step.input), `branchProtectionRule { `+fields+` }`)
		rule := obj(made["branchProtectionRule"])
		if rule["restrictsPushes"] != step.restricts || rule["blocksCreations"] != step.creates || obj(rule["pushAllowances"])["totalCount"] != step.listed {
			t.Errorf("%s: %v", step.input, rule)
		}
	}
}

// TestUpdateRule: an update keeps what it isn't sent, takes a part's settings
// along with the part, moves the pattern under the same ID, and records nothing
// when nothing changes.
func TestUpdateRule(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	id := f.make("release/*", fmt.Sprintf(`requiresApprovingReviews: true, requiredApprovingReviewCount: 1, dismissesStaleReviews: true, bypassPullRequestActorIds: %s,
		requiresStatusChecks: true, requiresStrictStatusChecks: true, requiredStatusChecks: [{context: "lint", appId: %q}], bypassForcePushActorIds: %s, isAdminEnforced: true`,
		idList(f.bob), f.ci, idList(f.alice)))
	bob, alice := &prdomain.ActorList{Users: []string{"bob"}}, &prdomain.ActorList{Users: []string{"alice"}}
	pattern := "release/*"
	rule := prdomain.ProtectionRule{
		Reviews: &prdomain.ReviewRule{Approvals: 1, DismissStale: true, Bypassers: bob}, EnforceAdmins: true, ForcePushers: alice,
		Checks: &prdomain.ChecksRule{Strict: true, Required: []prdomain.RequiredCheck{{Context: "lint", AppID: &f.ciID}}},
	}
	for _, step := range []struct {
		input, newPattern string
		change            func(*prdomain.ProtectionRule) // nil when nothing changes
	}{
		{``, "", nil},
		{`pattern: "release/*", isAdminEnforced: true, requiresApprovingReviews: true, requiredApprovingReviewCount: 1, requiresStatusChecks: true, lockBranch: false`, "", nil},
		{fmt.Sprintf(`bypassPullRequestActorIds: %s, bypassForcePushActorIds: %s, requiredStatusChecks: [{context: "lint", appId: %q}]`, idList(f.bob), idList(f.alice), f.ci), "", nil},
		{`pattern: null, requiresApprovingReviews: null, bypassPullRequestActorIds: null`, "", nil},
		{`requiredApprovingReviewCount: 3`, "", func(r *prdomain.ProtectionRule) { r.Reviews.Approvals = 3 }},
		{`dismissesStaleReviews: false, isAdminEnforced: false, requiresLinearHistory: true`, "", func(r *prdomain.ProtectionRule) {
			r.Reviews.DismissStale, r.EnforceAdmins, r.LinearHistory = false, false, true
		}},
		{`requiresStrictStatusChecks: false`, "", func(r *prdomain.ProtectionRule) { r.Checks.Strict = false }},
		{`requiredStatusCheckContexts: ["unit"]`, "", func(r *prdomain.ProtectionRule) { r.Checks.Required = []prdomain.RequiredCheck{{Context: "unit"}} }},
		{`pattern: "rel/*"`, "rel/*", func(*prdomain.ProtectionRule) {}},
		{`pattern: "release/*", lockBranch: true`, "release/*", func(r *prdomain.ProtectionRule) { r.Lock = true }},
		{`bypassForcePushActorIds: []`, "", func(r *prdomain.ProtectionRule) { r.ForcePushers = nil }},
		{`requiredStatusChecks: []`, "", func(r *prdomain.ProtectionRule) { r.Checks.Required = []prdomain.RequiredCheck{} }},
		{`requiresStatusChecks: false`, "", func(r *prdomain.ProtectionRule) { r.Checks = nil }},
		{`requiresApprovingReviews: false`, "", func(r *prdomain.ProtectionRule) { r.Reviews = nil }},
		// What hung off a part doesn't come back with it.
		{`requiresApprovingReviews: true, requiredApprovingReviewCount: 1`, "", func(r *prdomain.ProtectionRule) { r.Reviews = &prdomain.ReviewRule{Approvals: 1} }},
	} {
		var made map[string]any
		send := func() {
			made = mutate(f.fixture, "owen", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, clientMutationId: "u", %s`, id, step.input), `clientMutationId branchProtectionRule { id pattern }`)
		}
		if step.change == nil {
			twintest.WantNothingAppended(t, f.tw, send)
		} else {
			step.change(&rule)
			want := prdomain.BranchProtectionRuleEdited{Repo: world.RepoAPI, Pattern: pattern, NewPattern: step.newPattern, Rule: rule}
			twintest.WantAppended(t, f.tw, send, twintest.Want{Actor: "owen", Payload: want})
			if step.newPattern != "" {
				pattern = step.newPattern
			}
		}
		if got := obj(made["branchProtectionRule"]); made["clientMutationId"] != "u" || got["id"] != id || got["pattern"] != pattern {
			t.Errorf("%s: %v, want the rule %s on %s", step.input, made, id, pattern)
		}
	}
	twintest.WantAppended(t, f.tw, func() {
		if gone := mutate(f.fixture, "owen", deleteRule, fmt.Sprintf(`branchProtectionRuleId: %q, clientMutationId: "d"`, id), `clientMutationId`); gone["clientMutationId"] != "d" {
			t.Errorf("the deletion: %v", gone)
		}
	}, twintest.Want{Actor: "owen", Payload: prdomain.BranchProtectionRuleDeleted{Repo: world.RepoAPI, Pattern: pattern}})
	for _, field := range []string{updateRule, deleteRule} {
		wantRefused(t, f.fixture, "owen", field, fmt.Sprintf(`branchProtectionRuleId: %q`, id), typeNotFound, "Could not resolve to a node with the global id of '"+id+"'")
	}
}

// TestMovedRuleKeepsItsPlace: of two wildcards the older wins a branch, also
// once an update has given it another pattern.
func TestMovedRuleKeepsItsPlace(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	first, second := f.make("nowhere/*", ""), f.make("rework-*", "")
	winner := func() any {
		t.Helper()
		return lookup(f.ask("owen", `{ repository(owner: "acme", name: "api") { ref(qualifiedName: "rework-config") { branchProtectionRule { id } } } }`).Data, "repository", "ref", "branchProtectionRule", "id")
	}
	if winner() != second {
		t.Fatalf("rework-config has %v, want the one rule that matches it, %s", winner(), second)
	}
	mutate(f.fixture, "owen", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, pattern: "re*"`, first), `clientMutationId`)
	if winner() != first {
		t.Errorf("rework-config has %v, want the older rule, %s", winner(), first)
	}
	mutate(f.fixture, "owen", deleteRule, fmt.Sprintf(`branchProtectionRuleId: %q`, first), `clientMutationId`)
	if winner() != second {
		t.Errorf("rework-config has %v once the older is gone, want %s", winner(), second)
	}
}

// TestRuleRefusals: what a rule can't be, over both mutations, with nothing
// appended.
func TestRuleRefusals(t *testing.T) { //nolint:funlen // one table
	t.Parallel()
	f := newRuleFixture(t)
	// acme-ci posted a status and ran nothing, so who provides "posted" isn't known (B22).
	f.append(eventlog.By("acme-ci[bot]", prdomain.StatusPosted{Repo: "acme/api", SHA: shaOf(f.fixture, "head"), State: prdomain.StatusSuccess, Context: "posted"}),
		eventlog.By("frank", orgdomain.AppRegistered{Slug: "frank-private", Name: "Private App", Owner: "frank", URL: "https://example.test"}),
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "blank", Name: "Blank", Owner: "acme"}),
		eventlog.By("owen", orgdomain.OrgCreated{Login: "initech", Name: "Initech"}),
		eventlog.By("owen", orgdomain.TeamCreated{Org: "initech", Name: "Movers", Privacy: orgdomain.TeamClosed}))
	blank := ids.Node(ids.App, appDatabaseID(f.fixture, "blank"))
	security := str(lookup(f.ask("owen", `{ organization(login: "acme") { team(slug: "security") { id } } }`).Data, "organization", "team", "id"))
	movers := str(lookup(f.ask("owen", `{ organization(login: "initech") { team(slug: "movers") { id } } }`).Data, "organization", "team", "id"))
	id := f.make("bare/*", "")
	hidden, nobody := ids.Node(ids.App, appDatabaseID(f.fixture, "frank-private")), ids.Node(ids.User, 999999)
	const reviewed = `requiresApprovingReviews: true, requiredApprovingReviewCount: 1`
	missing := func(id string) string { return "Could not resolve to a node with the global id of '" + id + "'" }
	for _, tc := range []struct{ input, typ, message string }{
		// Deployments, which aren't modelled.
		{`requiresDeployments: true`, typeNotImplemented, " with requiresDeployments"},
		{`requiredDeploymentEnvironments: ["production"]`, typeNotImplemented, " with requiresDeployments"},
		// Asked of a part that is off.
		{`requiresApprovingReviews: true`, typeNotImplemented, " with requiresApprovingReviews but no requiredApprovingReviewCount"},
		{`requiredApprovingReviewCount: 2`, typeNotImplemented, " with requiredApprovingReviewCount but requiresApprovingReviews off"},
		{`requiresApprovingReviews: false, dismissesStaleReviews: true`, typeNotImplemented, " with dismissesStaleReviews but requiresApprovingReviews off"},
		{`requiresCodeOwnerReviews: true`, typeNotImplemented, " with requiresCodeOwnerReviews but requiresApprovingReviews off"},
		{`requireLastPushApproval: true`, typeNotImplemented, " with requireLastPushApproval but requiresApprovingReviews off"},
		{`restrictsReviewDismissals: true`, typeNotImplemented, " with restrictsReviewDismissals but requiresApprovingReviews off"},
		{`reviewDismissalActorIds: ` + idList(f.bob), typeNotImplemented, " with reviewDismissalActorIds but requiresApprovingReviews off"},
		{reviewed + `, reviewDismissalActorIds: ` + idList(f.bob), typeNotImplemented, " with reviewDismissalActorIds but restrictsReviewDismissals off"},
		{`bypassPullRequestActorIds: ` + idList(f.bob), typeNotImplemented, " with bypassPullRequestActorIds but requiresApprovingReviews off"},
		{`requiresStrictStatusChecks: true`, typeNotImplemented, " with requiresStrictStatusChecks but requiresStatusChecks off"},
		{`requiredStatusCheckContexts: ["a"]`, typeNotImplemented, " with requiredStatusCheckContexts but requiresStatusChecks off"},
		{`requiredStatusChecks: [{context: "a"}]`, typeNotImplemented, " with requiredStatusChecks but requiresStatusChecks off"},
		{`pushActorIds: ` + idList(f.bob), typeNotImplemented, " with pushActorIds but restrictsPushes off"},
		// Values no document says GitHub's answer to.
		{`requiresApprovingReviews: true, requiredApprovingReviewCount: 7`, typeNotImplemented, " with this rule: "},
		{`requiresApprovingReviews: true, requiredApprovingReviewCount: -1`, typeNotImplemented, " with this rule: "},
		{`requiresStatusChecks: true, requiredStatusChecks: [{context: " "}]`, typeNotImplemented, " with this rule: "},
		{`requiresStatusChecks: true, requiredStatusCheckContexts: ["a", "a"]`, typeNotImplemented, `: branch protection: context "a" required twice`},
		{`requiresStatusChecks: true, requiredStatusCheckContexts: ["a"], requiredStatusChecks: [{context: "b"}]`, typeNotImplemented, " whose requiredStatusCheckContexts and requiredStatusChecks name different checks"},
		{`requiresStatusChecks: true, requiredStatusCheckContexts: ["posted"]`, typeNotImplemented, ` without knowing which App GitHub pins the required check "posted" to`},
		{`requiresStatusChecks: true, requiredStatusChecks: [{context: "posted"}]`, typeNotImplemented, ` without knowing which App GitHub pins the required check "posted" to`},
		{`bypassForcePushActorIds: ` + idList(f.bob, f.bob), typeNotImplemented, `: branch protection: user "bob" listed twice`},
		{`bypassForcePushActorIds: ` + idList(blank), typeNotImplemented, " with an App registered without its homepage or permissions"},
		{`restrictsPushes: true, pushActorIds: ` + idList(security), typeNotImplemented, `: branch protection: pushers naming team "security"`},
		{`restrictsPushes: true, pushActorIds: ` + idList(f.ci), typeNotImplemented, `: branch protection: pushers naming App "acme-ci"`},
		{`restrictsPushes: true, pushActorIds: ` + idList(nobody), typeNotFound, missing(nobody)},
		{reviewed + `, restrictsReviewDismissals: true, reviewDismissalActorIds: ` + idList(security), typeNotImplemented, `: branch protection: reviews.dismissers naming team "security"`},
		{reviewed + `, restrictsReviewDismissals: true, reviewDismissalActorIds: ` + idList(nobody), typeNotFound, missing(nobody)},
		{`bypassForcePushActorIds: ` + idList(movers), typeNotImplemented, " naming a team of another organisation"},
		// Nobody there, or nobody the viewer sees.
		{`bypassForcePushActorIds: ` + idList(nobody), typeNotFound, missing(nobody)},
		{`bypassForcePushActorIds: ` + idList(f.repo), typeNotFound, missing(f.repo)},
		{`bypassForcePushActorIds: ["nope"]`, typeNotFound, missing("nope")},
		{`bypassForcePushActorIds: ` + idList(hidden), typeNotFound, missing(hidden)},
		{fmt.Sprintf(`requiresStatusChecks: true, requiredStatusChecks: [{context: "a", appId: %q}]`, hidden), typeNotFound, missing(hidden)},
		{fmt.Sprintf(`requiresStatusChecks: true, requiredStatusChecks: [{context: "a", appId: %q}]`, f.bob), typeNotFound, missing(f.bob)},
	} {
		for field, target := range map[string]string{createRule: fmt.Sprintf(`repositoryId: %q, pattern: "new/*"`, f.repo), updateRule: fmt.Sprintf(`branchProtectionRuleId: %q`, id)} {
			message := tc.message
			if tc.typ == typeNotImplemented {
				message = "not implemented: Mutation." + field + message
			}
			wantRefused(t, f.fixture, "owen", field, target+", "+tc.input, tc.typ, message)
		}
	}
	for pattern, message := range map[string]string{"": "", "a..b": "", "main": "Name already protected: main", "bare/*": "Name already protected: bare/*"} {
		typ := typeUnprocessable
		if message == "" {
			typ, message = typeNotImplemented, "not implemented: Mutation."
		}
		wantRefused(t, f.fixture, "owen", createRule, fmt.Sprintf(`repositoryId: %q, pattern: %q`, f.repo, pattern), typ, message)
		if pattern != "bare/*" { // its own
			wantRefused(t, f.fixture, "owen", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, pattern: %q`, id, pattern), typ, message)
		}
	}
}

// TestWhoWritesRules: an admin, or an App with administration:write where its
// token reaches; and where GitHub has no protected branches, nobody.
func TestWhoWritesRules(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	id, ops := f.make("bare/*", ""), repoNodeID(f.fixture, "ops")
	all := func(repo, rule string) map[string]string {
		return map[string]string{
			createRule: fmt.Sprintf(`repositoryId: %q, pattern: "new/*"`, repo),
			updateRule: fmt.Sprintf(`branchProtectionRuleId: %q, lockBranch: true`, rule),
			deleteRule: fmt.Sprintf(`branchProtectionRuleId: %q`, rule),
		}
	}
	const grant = `{"metadata":"read","administration":"write"}`
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "keeper", Name: "Keeper", Owner: "acme", URL: "https://acme.test/keeper", Permissions: map[string]string{"administration": "write", "metadata": "read"}}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "keeper", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}))
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "keeper", Login: "keeper[bot]", Installation: f.installationOn("keeper")}))
	const keeper = "token:keeper"
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "elsewhere", Login: "keeper[bot]", Installation: f.installationOn("keeper"), Repositories: []string{"ops"}}))
	for field, input := range all(f.repo, id) {
		wantRefused(t, f.fixture, "alice", field, input, typeForbidden, "alice does not have the correct permissions to execute `"+capitalise(field)+"`")
		wantRefused(t, f.fixture, f.ruleReader("reads-"+strings.ToLower(field[:6]), `,"administration":"read"`), field, input, typeForbidden, integrationError)
		wantRefused(t, f.fixture, "token:elsewhere", field, input, typeForbidden, integrationError)
	}
	// An admin of the repository alone doesn't see acme's secret team, and so
	// can't name it.
	f.append(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.CreatorGrant}))
	security := str(lookup(f.ask("owen", `{ organization(login: "acme") { team(slug: "security") { id } } }`).Data, "organization", "team", "id"))
	wantRefused(t, f.fixture, "dave", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, bypassForcePushActorIds: [%q]`, id, security), typeNotFound, "Could not resolve to a node with the global id of '"+security+"'")
	// erin doesn't see acme/ops.
	wantRefused(t, f.fixture, "erin", createRule, all(ops, id)[createRule], typeNotFound, "Could not resolve to a node with the global id of '"+ops+"'")
	for _, not := range []string{"nope", f.repo, ids.NodeInRepo(ids.BranchProtectionRule, repoDatabaseID(f.fixture, "ops"), 1)} {
		wantRefused(t, f.fixture, "owen", updateRule, fmt.Sprintf(`branchProtectionRuleId: %q`, not), typeNotFound, "Could not resolve to a node with the global id of '"+not+"'")
	}

	// The App does all three, as its bot, and may name itself.
	self := ids.Node(ids.App, appDatabaseID(f.fixture, "keeper"))
	var made map[string]any
	twintest.WantAppended(t, f.tw, func() {
		made = mutate(f.fixture, keeper, createRule, fmt.Sprintf(`repositoryId: %q, pattern: "kept/*", bypassForcePushActorIds: [%q]`, f.repo, self),
			`branchProtectionRule { id creator { login } bypassForcePushAllowances(first: 1) { nodes { actor { ... on App { slug } } } } }`)
	}, twintest.Want{Actor: "keeper[bot]", Payload: prdomain.BranchProtectionRuleCreated{
		Repo: world.RepoAPI, Pattern: "kept/*", Rule: prdomain.ProtectionRule{ForcePushers: &prdomain.ActorList{Apps: []string{"keeper"}}},
	}})
	rule := obj(made["branchProtectionRule"])
	if obj(rule["creator"])["login"] != "keeper" || jsonString(t, obj(rule["bypassForcePushAllowances"])["nodes"]) != `[{"actor":{"slug":"keeper"}}]` {
		t.Errorf("an App's rule: %v", rule)
	}
	twintest.Appended(t, f.tw, func() {
		mutate(f.fixture, keeper, updateRule, fmt.Sprintf(`branchProtectionRuleId: %q, bypassForcePushActorIds: []`, rule["id"]), `clientMutationId`)
		mutate(f.fixture, keeper, deleteRule, fmt.Sprintf(`branchProtectionRuleId: %q`, rule["id"]), `clientMutationId`)
	})

	// A private repository needs a plan (acme is on Free), and an archived one
	// takes no writes.
	f.append(eventlog.By("twin", orgdomain.OrgPlanSet{Org: "acme", Name: "free", Space: 976562499, PrivateRepos: 10000, Seats: 10}))
	wantRefused(t, f.fixture, "owen", createRule, all(ops, id)[createRule], typeForbidden, msgProtectionPlan)
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	for field, input := range all(f.repo, id) {
		wantRefused(t, f.fixture, "owen", field, input, typeNotImplemented, "not implemented: Mutation."+field+" in an archived repository")
	}
}

// TestSettingsOfACreation: every setting createBranchProtectionRule takes is
// one an update takes, and none is dropped on the way.
func TestSettingsOfACreation(t *testing.T) {
	t.Parallel()
	in := reflect.New(reflect.TypeFor[model.CreateBranchProtectionRuleInput]()).Elem()
	settings := func(typ reflect.Type) []string {
		var out []string
		for field := range typ.Fields() {
			switch field.Name {
			case "ClientMutationID", "Pattern", "RepositoryID", "BranchProtectionRuleID":
			default:
				out = append(out, field.Name)
			}
		}
		return out
	}
	names := settings(in.Type())
	for _, name := range names {
		switch v := in.FieldByName(name); v.Kind() { //nolint:exhaustive // an input's fields are pointers and slices
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
		default:
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		}
	}
	out := reflect.ValueOf(settingsOf(in.Interface().(model.CreateBranchProtectionRuleInput))) //nolint:forcetypeassert // made as one above
	if !slices.Equal(names, settings(out.Type())) {
		t.Fatalf("a creation takes %v, an update %v", names, settings(out.Type()))
	}
	for _, name := range names {
		if out.FieldByName(name).IsNil() {
			t.Errorf("%s is dropped", name)
		}
	}
}
