package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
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

// Card 233: the ruleset mutations. That each does what REST does to the same
// world is TestRulesetWritesAreTheSameEvent in internal/server; here is what
// GraphQL alone can say. All believed.

const (
	createSet = "createRepositoryRuleset"
	updateSet = "updateRepositoryRuleset"
	deleteSet = "deleteRepositoryRuleset"
	onMainQL  = `conditions: {refName: {include: ["~DEFAULT_BRANCH"], exclude: []}}`
)

// TestRulesetRulesRead: each rule from an input into an event, beneath the
// domain's refusal of those no card has built yet, as REST's
// TestRulesetRulesBothWays; and an update that names it as the ruleset has it.
func TestRulesetRulesRead(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := newRuleFixture(t)
	r := &Resolver{reader: f.tw.Reader(), pulls: f.tw.Pulls()}
	repo, err := r.reader.Repo(t.Context(), auth.Viewer(world.Owner), "acme/api")
	if err != nil {
		t.Fatal(err)
	}
	ctx := gqlgen.WithFieldContext(auth.WithViewer(t.Context(), auth.Viewer(world.Owner)),
		&gqlgen.FieldContext{Object: "Mutation", Field: gqlgen.CollectedField{Field: &ast.Field{Name: updateSet}}})
	w := rulesetWrite{r: r, field: updateSet, repo: repo}
	w.was = prproj.Ruleset{ID: 9, RepoID: repo.ID, Says: prdomain.Ruleset{Rules: prdomain.RulesetRules{Deletion: true}}}
	ruleID := func(ruleset int64, typ string) *string {
		return new(ids.InRuleset{Kind: ids.RepositoryRule, RepoID: repo.ID, RulesetID: ruleset, Key: typ}.Node())
	}
	read := func(ctx context.Context, in ...*model.RepositoryRuleInput) (prdomain.RulesetRules, error) {
		c, err := w.change(ctx, rulesetInput{Rules: in})
		if err != nil {
			return prdomain.RulesetRules{}, err
		}
		return *c.Rules, nil
	}
	pull := func(p model.PullRequestParametersInput) *model.RepositoryRuleInput {
		return &model.RepositoryRuleInput{Type: model.RepositoryRuleTypePullRequest, Parameters: &model.RuleParametersInput{PullRequest: &p}}
	}
	plain := func(typ model.RepositoryRuleType) *model.RepositoryRuleInput {
		return &model.RepositoryRuleInput{Type: typ}
	}
	required := func(c model.RequiredStatusChecksParametersInput) *model.RepositoryRuleInput {
		return &model.RepositoryRuleInput{Type: model.RepositoryRuleTypeRequiredStatusChecks, Parameters: &model.RuleParametersInput{RequiredStatusChecks: &c}}
	}
	yes, no, app := true, false, int64(7)
	for i, c := range []struct {
		sent []*model.RepositoryRuleInput
		want prdomain.RulesetRules
	}{
		{sent: []*model.RepositoryRuleInput{}},
		{
			sent: []*model.RepositoryRuleInput{
				plain(model.RepositoryRuleTypeCreation), plain(model.RepositoryRuleTypeUpdate), plain(model.RepositoryRuleTypeRequiredSignatures),
				plain(model.RepositoryRuleTypeRequiredLinearHistory), {Type: model.RepositoryRuleTypeNonFastForward, Parameters: &model.RuleParametersInput{}},
				{Type: model.RepositoryRuleTypeDeletion, ID: ruleID(9, rulewrite.RuleDeletion)},
			},
			want: prdomain.RulesetRules{Creation: true, Update: &prdomain.UpdateRule{}, Signatures: true, LinearHistory: true, NonFastForward: true, Deletion: true},
		},
		{
			sent: []*model.RepositoryRuleInput{{Type: model.RepositoryRuleTypeUpdate, Parameters: &model.RuleParametersInput{Update: &model.UpdateParametersInput{}}}},
			want: prdomain.RulesetRules{Update: &prdomain.UpdateRule{FetchAndMerge: &no}},
		},
		{
			sent: []*model.RepositoryRuleInput{required(model.RequiredStatusChecksParametersInput{
				DoNotEnforceOnCreate: &yes, StrictRequiredStatusChecksPolicy: true, RequiredStatusChecks: []*model.StatusCheckConfigurationInput{{Context: "ci", IntegrationID: new(7)}, {Context: "lint"}},
			})},
			want: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Strict: true, NotOnCreate: &yes, Required: []prdomain.RequiredCheck{{Context: "ci", AppID: &app}, {Context: "lint"}}}},
		},
		{
			sent: []*model.RepositoryRuleInput{required(model.RequiredStatusChecksParametersInput{})},
			want: prdomain.RulesetRules{Checks: &prdomain.RulesetChecks{Required: []prdomain.RequiredCheck{}}},
		},
		// An empty list asks for nobody (R44), and a restriction that is off restricts nobody.
		{
			sent: []*model.RepositoryRuleInput{pull(model.PullRequestParametersInput{RequiredReviewers: []*model.RequiredReviewerConfigurationInput{}, DismissalRestriction: &model.DismissalRestrictionInput{}})},
			want: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{}},
		},
		{
			sent: []*model.RepositoryRuleInput{pull(model.PullRequestParametersInput{
				AllowedMergeMethods:       []model.PullRequestAllowedMergeMethods{model.PullRequestAllowedMergeMethodsSquash, model.PullRequestAllowedMergeMethodsMerge, model.PullRequestAllowedMergeMethodsRebase},
				DismissStaleReviewsOnPush: true, RequireCodeOwnerReview: true, RequireLastPushApproval: true, RequiredApprovingReviewCount: 2, RequiredReviewThreadResolution: true,
				RequireExtraApprovalForUnattributedChanges: &no,
				DismissalRestriction:                       &model.DismissalRestrictionInput{Enabled: true, AllowedActors: []string{f.engineering, f.bob, f.alice}},
			})},
			want: prdomain.RulesetRules{PullRequest: &prdomain.PullRequestRule{
				Reviews: prdomain.ReviewRule{Approvals: 2, DismissStale: true, CodeOwners: true, LastPush: true,
					Dismissers: &prdomain.ActorList{Users: []string{"bob", "alice"}, Teams: []string{"engineering"}}},
				Conversations: true, Methods: []gitmodel.MergeMethod{gitmodel.Squash, gitmodel.MergeCommit, gitmodel.Rebase}, ExtraApproval: &no,
			}},
		},
		// What the twin has no model of reaches the domain by REST's name for it.
		{sent: []*model.RepositoryRuleInput{plain(model.RepositoryRuleTypeWorkflows), plain(model.RepositoryRuleTypeLockBranch)}, want: prdomain.RulesetRules{Unmodelled: []string{"workflows", "lock_branch"}}},
		{
			sent: []*model.RepositoryRuleInput{{Type: model.RepositoryRuleTypeMergeQueue, Parameters: &model.RuleParametersInput{MergeQueue: &model.MergeQueueParametersInput{
				CheckResponseTimeoutMinutes: 1, GroupingStrategy: model.MergeQueueGroupingStrategyHeadgreen, MaxEntriesToBuild: 2, MaxEntriesToMerge: 3,
				MergeMethod: model.MergeQueueMergeMethodRebase, MinEntriesToMerge: 4, MinEntriesToMergeWaitMinutes: 5,
			}}}},
			want: prdomain.RulesetRules{MergeQueue: &prdomain.MergeQueueRule{Method: gitmodel.Rebase, Grouping: prdomain.HeadGreen, MaxBuild: 2, MinMerge: 4, MinMergeWait: 5, MaxMerge: 3, CheckTimeout: 1}},
		},
	} {
		got, err := read(ctx, c.sent...)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%d: read as %+v, %v\nwant %+v", i, got, err, c.want)
		}
	}

	restricted := func(on bool, who ...string) *model.RepositoryRuleInput {
		return pull(model.PullRequestParametersInput{DismissalRestriction: &model.DismissalRestrictionInput{Enabled: on, AllowedActors: who}})
	}
	for named, sent := range map[string]*model.RepositoryRuleInput{
		"MERGE_QUEUE without parameters.mergeQueue (R43)":                      plain(model.RepositoryRuleTypeMergeQueue),
		"PULL_REQUEST without parameters.pullRequest (R43)":                    plain(model.RepositoryRuleTypePullRequest),
		"REQUIRED_STATUS_CHECKS without parameters.requiredStatusChecks (R43)": {Type: model.RepositoryRuleTypeRequiredStatusChecks, Parameters: &model.RuleParametersInput{}},
		"UPDATE without parameters.update (R43)":                               {Type: model.RepositoryRuleTypeUpdate, Parameters: &model.RuleParametersInput{}},
		"another type for the rule DELETION (R111)":                            {Type: model.RepositoryRuleTypeDeletion, Parameters: &model.RuleParametersInput{Update: &model.UpdateParametersInput{}}},
		"another type for the rule UPDATE (R111)":                              {Type: model.RepositoryRuleTypeUpdate, Parameters: &model.RuleParametersInput{Update: &model.UpdateParametersInput{}, Workflows: &model.WorkflowsParametersInput{}}},
		"requiredReviewers":                    pull(model.PullRequestParametersInput{RequiredReviewers: []*model.RequiredReviewerConfigurationInput{{}}}),
		"(R45)":                                restricted(false, f.bob),
		"(R42)":                                restricted(true, f.ci),
		"own rule of the type CREATION (R111)": {Type: model.RepositoryRuleTypeCreation, ID: ruleID(9, rulewrite.RuleCreation)}, // the ruleset hasn't one
		"own rule of the type UPDATE (R111)":   {Type: model.RepositoryRuleTypeUpdate, ID: ruleID(9, rulewrite.RuleDeletion)},   // another's
		"own rule of the type DELETION (R111)": {Type: model.RepositoryRuleTypeDeletion, ID: ruleID(8, rulewrite.RuleDeletion)}, // another ruleset's
	} {
		if _, err := read(ctx, sent); !errors.Is(err, ErrNotImplemented) || !strings.Contains(err.Error(), named) {
			t.Errorf("%v, want a refusal naming %s", err, named)
		}
	}
	if _, err := read(ctx, plain(model.RepositoryRuleTypeCreation), plain(model.RepositoryRuleTypeCreation)); !errors.Is(err, ErrNotImplemented) || !strings.Contains(err.Error(), "R12") {
		t.Errorf("one type twice: %v", err)
	}
}

// makeSet makes a ruleset of acme/api as the owner, and is its node ID.
func (f ruleFixture) makeSet(name, more string) string {
	f.t.Helper()
	made := mutate(f.fixture, "owen", createSet, fmt.Sprintf(`sourceId: %q, name: %q, enforcement: ACTIVE, %s, %s`, f.repo, name, onMainQL, more), `ruleset { id }`)
	return str(obj(made["ruleset"])["id"])
}

// TestRulesetPayloads: each payload has the ruleset as it reads afterwards, and
// an update keeps what it isn't sent, a null included (R15, R110).
func TestRulesetPayloads(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	const whole = `ruleset { id databaseId name target enforcement createdAt updatedAt conditions { refName { include exclude } } source { ... on Repository { nameWithOwner } }
		rules(first: 5) { nodes { id type } } bypassActors(first: 5) { nodes { bypassMode actor { ... on User { login } } } } }`
	made := mutate(f.fixture, "owen", createSet, fmt.Sprintf(`sourceId: %q, clientMutationId: "c", name: "open", target: BRANCH, enforcement: ACTIVE, %s, rules: null, bypassActors: [{actorId: %q, bypassMode: PULL_REQUEST, deployKey: false, organizationAdmin: false}]`,
		f.repo, onMainQL, f.bob), `clientMutationId `+whole)
	set := obj(made["ruleset"])
	if made["clientMutationId"] != "c" || set["databaseId"] != float64(f.tw.Status().Seq) || jsonString(t, set["bypassActors"]) != `{"nodes":[{"actor":{"login":"bob"},"bypassMode":"PULL_REQUEST"}]}` {
		t.Errorf("made %v", made)
	}
	reads := func(set map[string]any) {
		t.Helper()
		f.ask("owen", fmt.Sprintf(`{ repository(owner: "acme", name: "api") { %s } }`, strings.Replace(whole, "ruleset {", fmt.Sprintf("ruleset(databaseId: %.0f) {", num(set["databaseId"])), 1))).
			want(t, `{"repository":{"ruleset":`+jsonString(t, set)+`}}`)
	}
	reads(set)
	id := str(set["id"])
	twintest.WantNothingAppended(t, f.tw, func() {
		made = mutate(f.fixture, "owen", updateSet, fmt.Sprintf(`repositoryRulesetId: %q, clientMutationId: "n", name: null, target: null, enforcement: null, conditions: null, rules: null, bypassActors: null`, id), `clientMutationId `+whole)
	})
	if made["clientMutationId"] != "n" || jsonString(t, made["ruleset"]) != jsonString(t, set) {
		t.Errorf("an update of nothing: %v, want %v", made, set)
	}
	// An actor on the list stays, by the ID it was listed with.
	twintest.WantAppended(t, f.tw, func() {
		made = mutate(f.fixture, "owen", updateSet, fmt.Sprintf(`repositoryRulesetId: %q, bypassActors: [{actorId: %q, bypassMode: ALWAYS}, {actorId: %q, bypassMode: ALWAYS}]`, id, f.bob, f.platform), whole)
	}, twintest.Want{Actor: "owen", Payload: prdomain.RepositoryRulesetEdited{Repo: world.RepoAPI, ID: int64(num(set["databaseId"])), Ruleset: prdomain.Ruleset{
		Name: "open", Target: prdomain.TargetBranch, Enforcement: prdomain.EnforcementActive, Include: []string{"~DEFAULT_BRANCH"},
		Bypass: []prdomain.BypassActor{{User: "bob", Mode: prdomain.BypassAlways}, {Team: "platform", Mode: prdomain.BypassAlways}},
	}}})
	reads(obj(made["ruleset"]))
	if gone := mutate(f.fixture, "owen", deleteSet, fmt.Sprintf(`repositoryRulesetId: %q, clientMutationId: "d"`, id), `clientMutationId`); gone["clientMutationId"] != "d" {
		t.Errorf("deleted: %v", gone)
	}
}

// TestRulesetMutationRefusals: what only GraphQL can be sent, with nothing
// appended.
func TestRulesetMutationRefusals(t *testing.T) { //nolint:funlen // a table
	t.Parallel()
	f := newRuleFixture(t)
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "stray", Name: "Stray App", Owner: "acme", Permissions: map[string]string{"metadata": "read"}}),
		eventlog.By("frank", orgdomain.AppRegistered{Slug: "frank-private", Name: "Private App", Owner: "frank"}),
		eventlog.By("owen", orgdomain.OrgCreated{Login: "initech", Name: "Initech"}),
		eventlog.By("owen", orgdomain.TeamCreated{Org: "initech", Name: "Movers", Privacy: orgdomain.TeamClosed}))
	read := obj(f.ask("owen", `{ acme: organization(login: "acme") { id team(slug: "security") { id } } initech: organization(login: "initech") { team(slug: "movers") { id } } }`).Data)
	org, security, movers := str(lookup(read, "acme", "id")), str(lookup(read, "acme", "team", "id")), str(lookup(read, "initech", "team", "id"))
	stray, hidden := ids.Node(ids.App, appDatabaseID(f.fixture, "stray")), ids.Node(ids.App, appDatabaseID(f.fixture, "frank-private"))
	id := f.makeSet("trunk", "")
	missing := func(id string) string { return "Could not resolve to a node with the global id of '" + id + "'" }
	nobody := ids.Node(ids.User, 999999)
	past := func(who string) string { return `bypassActors: [{bypassMode: ALWAYS, ` + who + `}]` }
	for input, want := range map[string]struct{ typ, message string }{
		past(``): {typeNotImplemented, " with a bypass actor that is 0 of "},
		past(`organizationAdmin: false, deployKey: false`):                            {typeNotImplemented, " with a bypass actor that is 0 of "},
		past(fmt.Sprintf(`actorId: %q, organizationAdmin: true`, f.bob)):              {typeNotImplemented, " with a bypass actor that is 2 of "},
		past(`enterpriseOwner: true`):                                                 {typeNotImplemented, " with enterpriseOwner"},
		past(`enterpriseRole: true`):                                                  {typeNotImplemented, " with enterpriseRole"},
		past(`enterpriseRoleDatabaseId: 4`):                                           {typeNotImplemented, " with enterpriseRole"},
		past(`repositoryRoleDatabaseId: 3`):                                           {typeNotImplemented, " with the role 3"},
		past(fmt.Sprintf(`actorId: %q`, nobody)):                                      {typeNotFound, missing(nobody)},
		past(fmt.Sprintf(`actorId: %q`, f.repo)):                                      {typeNotFound, missing(f.repo)},
		past(`actorId: "nope"`):                                                       {typeNotFound, missing("nope")},
		past(fmt.Sprintf(`actorId: %q`, hidden)):                                      {typeNotFound, missing(hidden)},
		past(fmt.Sprintf(`actorId: %q`, movers)):                                      {typeNotImplemented, " naming a team of another organisation"},
		past(fmt.Sprintf(`actorId: %q`, security)):                                    {typeNotImplemented, ` with a ruleset: the secret team "security"`},
		past(fmt.Sprintf(`actorId: %q`, stray)):                                       {typeUnprocessable, "Actor Stray App integration must be part of the ruleset source or owner organization"},
		past(fmt.Sprintf(`actorId: %q}, {bypassMode: ALWAYS, actorId: %[1]q`, f.bob)): {typeNotImplemented, " with a ruleset: the same bypass actor twice (R5)"},
		`conditions: {repositoryId: {repositoryIds: []}}`:                             {typeNotImplemented, " with a condition of an organisation's rulesets"},
		`rules: [{type: LOCK_BRANCH}]`:                                                {typeNotImplemented, " with a ruleset: the rule lock_branch"},
		`rules: [{type: UNKNOWN}]`:                                                    {typeNotImplemented, " with a ruleset: the rule unknown"},
		`rules: [{type: DELETION, id: "nope"}]`:                                       {typeNotFound, missing("nope")},
		`rules: [{type: DELETION}, {type: DELETION}]`:                                 {typeNotImplemented, " with two rules of one type in a ruleset: deletion (R12)"},
	} {
		fields := map[string]string{updateSet: fmt.Sprintf(`repositoryRulesetId: %q, `, id) + input}
		if !strings.HasPrefix(input, "conditions") {
			fields[createSet] = fmt.Sprintf(`sourceId: %q, name: "new", enforcement: ACTIVE, %s, `, f.repo, onMainQL) + input
		}
		for field, input := range fields {
			message := want.message
			if want.typ == typeNotImplemented {
				message = "not implemented: Mutation." + field + message
			}
			wantRefused(t, f.fixture, "owen", field, input, want.typ, message)
		}
	}
	for source, want := range map[string]struct{ typ, message string }{
		org:                               {typeNotImplemented, "not implemented: Mutation.createRepositoryRuleset with an organisation as its sourceId"},
		ids.Node(enterpriseKind, 1):       {typeNotImplemented, "not implemented: Mutation.createRepositoryRuleset with an enterprise as its sourceId"},
		ids.Node(ids.Organization, 99999): {typeNotFound, missing(ids.Node(ids.Organization, 99999))},
		f.bob:                             {typeNotFound, missing(f.bob)},
		"nope":                            {typeNotFound, missing("nope")},
	} {
		wantRefused(t, f.fixture, "owen", createSet, fmt.Sprintf(`sourceId: %q, name: "new", enforcement: ACTIVE, %s`, source, onMainQL), want.typ, want.message)
	}
	for _, not := range []string{"nope", f.repo, "RRS_lACkVXNlcgQB", ids.NodeRuleset(repoDatabaseID(f.fixture, "api"), 1)} {
		for _, field := range []string{updateSet, deleteSet} {
			wantRefused(t, f.fixture, "owen", field, fmt.Sprintf(`repositoryRulesetId: %q`, not), typeNotFound, missing(not))
		}
	}
	for i := range prdomain.MaxRulesets - 1 {
		f.append(eventlog.By("owen", prdomain.RepositoryRulesetCreated{Repo: "acme/api", Ruleset: prdomain.Ruleset{Name: fmt.Sprintf("n%d", i), Enforcement: prdomain.EnforcementActive, Include: []string{"~ALL"}}}))
	}
	wantRefused(t, f.fixture, "owen", createSet, fmt.Sprintf(`sourceId: %q, name: "new", enforcement: ACTIVE, %s`, f.repo, onMainQL), typeUnprocessable, rulewrite.MsgTooManyRulesets)
}

// TestWhoWritesRulesets: an admin whose token has the scope, or an App with
// administration:write where its token reaches, and nobody without the plan or
// in an archived repository. A disabled ruleset is no secret to refuse (R14)
// before that.
func TestWhoWritesRulesets(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	id, ops := f.makeSet("trunk", ""), repoNodeID(f.fixture, "ops")
	mutate(f.fixture, "owen", updateSet, fmt.Sprintf(`repositoryRulesetId: %q, enforcement: DISABLED`, id), `clientMutationId`)
	all := func(repo, set string) map[string]string {
		return map[string]string{
			createSet: fmt.Sprintf(`sourceId: %q, name: "new", enforcement: ACTIVE, %s`, repo, onMainQL),
			updateSet: fmt.Sprintf(`repositoryRulesetId: %q, name: "renamed"`, set),
			deleteSet: fmt.Sprintf(`repositoryRulesetId: %q`, set),
		}
	}
	keeper, looker := f.ruleReader("keeper", `,"administration":"write"`), f.ruleReader("looker", `,"administration":"read"`)
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "elsewhere", Login: "keeper[bot]", Installation: f.installationOn("keeper"), Repositories: []string{"ops"}}),
		eventlog.By("owen", orgdomain.TokenIssued{Token: "owen-gist", Login: "owen", Scopes: []string{"gist"}}))
	inOps := ids.NodeRuleset(repoDatabaseID(f.fixture, "ops"), 1)
	for field, input := range all(f.repo, id) {
		for _, viewer := range []string{"mia", "alice", "erin"} {
			wantRefused(t, f.fixture, viewer, field, input, typeForbidden, viewer+" does not have the correct permissions to execute `"+capitalise(field)+"`")
		}
		for _, viewer := range []string{looker, "token:elsewhere", world.AppBot} {
			wantRefused(t, f.fixture, viewer, field, input, typeForbidden, integrationError)
		}
		twintest.WantNothingAppended(t, f.tw, func() {
			if r := f.ask("token:owen-gist", fmt.Sprintf(`mutation { %s(input: {%s}) { clientMutationId } }`, field, input)); len(r.Errors) == 0 {
				t.Errorf("%s without a scope: %s", field, r.Raw)
			}
		})
	}
	for field, input := range all(ops, inOps) {
		wantRefused(t, f.fixture, "erin", field, input, typeNotFound, "Could not resolve to a node") // who doesn't see acme/ops
		wantRefused(t, f.fixture, "bob", field, input, typeForbidden, "bob does not have")
		wantRefused(t, f.fixture, "owen", field, input, typeForbidden, msgProtectionPlan) // acme is on Free
	}

	// The App does all three, as its bot, and may name itself.
	self := ids.Node(ids.App, appDatabaseID(f.fixture, "keeper"))
	evs := twintest.Appended(t, f.tw, func() {
		made := mutate(f.fixture, keeper, createSet, all(f.repo, id)[createSet]+fmt.Sprintf(`, bypassActors: [{actorId: %q, bypassMode: ALWAYS}]`, self), `ruleset { id bypassActors(first: 1) { totalCount } }`)
		set := obj(made["ruleset"])
		if obj(set["bypassActors"])["totalCount"] != 1.0 {
			t.Errorf("an App's ruleset: %v", set)
		}
		named := all(f.repo, str(set["id"]))
		mutate(f.fixture, keeper, updateSet, named[updateSet], `ruleset { name }`)
		mutate(f.fixture, keeper, deleteSet, named[deleteSet], `clientMutationId`)
	})
	if len(evs) != 3 {
		t.Fatalf("an App appended %d events, want 3", len(evs))
	}
	for _, ev := range evs {
		if ev.Actor != "keeper[bot]" {
			t.Errorf("%s by %s", ev.Type(), ev.Actor)
		}
	}
	f.append(eventlog.By("owen", orgdomain.RepoArchived{Repo: "acme/api"}))
	for field, input := range all(f.repo, id) {
		wantRefused(t, f.fixture, "owen", field, input, typeNotImplemented, "not implemented: Mutation."+field+" in an archived repository")
	}
}

// TestRulesetNamesAHiddenTeam: an admin of the repository alone, who can't see a
// team that a ruleset names, may send it back among who gets past, and can't
// write a ruleset whose rules name it, which couldn't be shown.
func TestRulesetNamesAHiddenTeam(t *testing.T) {
	t.Parallel()
	f := newRuleFixture(t)
	f.append(eventlog.By("owen", orgdomain.CollaboratorAdded{Repo: "acme/api", User: "dave", Permission: orgdomain.CreatorGrant}))
	open := f.makeSet("open", fmt.Sprintf(`bypassActors: [{actorId: %q, bypassMode: ALWAYS}]`, f.platform))
	hidden := f.makeSet("held", fmt.Sprintf(`rules: [{type: PULL_REQUEST, parameters: {pullRequest: {dismissStaleReviewsOnPush: false, requireCodeOwnerReview: false, requireLastPushApproval: false,
		requiredApprovingReviewCount: 1, requiredReviewThreadResolution: false, dismissalRestriction: {enabled: true, allowedActors: [%q]}}}}]`, f.platform))
	if sees := f.ask("dave", fmt.Sprintf(`{ node(id: %q) { id } }`, f.platform)); len(sees.Errors) == 0 {
		t.Fatalf("dave sees the team: %s", sees.Raw)
	}
	twintest.Appended(t, f.tw, func() {
		mutate(f.fixture, "dave", updateSet, fmt.Sprintf(`repositoryRulesetId: %q, bypassActors: [{actorId: %q, bypassMode: PULL_REQUEST}]`, open, f.platform), `clientMutationId`)
	})
	wantRefused(t, f.fixture, "dave", updateSet, fmt.Sprintf(`repositoryRulesetId: %q, name: "x"`, hidden), typeNotImplemented, "not implemented: Mutation.updateRepositoryRuleset of a ruleset that names a team the viewer can't see")
	wantRefused(t, f.fixture, "dave", createSet, fmt.Sprintf(`sourceId: %q, name: "new", enforcement: ACTIVE, %s, bypassActors: [{actorId: %q, bypassMode: ALWAYS}]`, f.repo, onMainQL, f.platform), typeNotFound, "Could not resolve")
}
