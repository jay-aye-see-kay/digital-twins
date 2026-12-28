package orgproj_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// actionsValueSteps are story's variables and secrets of Actions, and whether it is on (cards
// 379, 381 and 382): a repository's, and an
// organisation's of each visibility, selected for one repository and then another, renamed,
// and deleted.
func actionsValueSteps() []step {
	return []step{
		{"alice", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "region", Value: "eu"}},
		{"alice", orgdomain.ActionsVariableCreated{Repo: "acme/api", Name: "LEVEL", Value: "the repository's"}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "EVERYWHERE", Value: "1", Visibility: orgdomain.ActionsVisibilityAll}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "INSIDE", Value: "2", Visibility: orgdomain.ActionsVisibilityPrivate}},
		{"alice", orgdomain.ActionsVariableCreated{Org: "acme", Name: "TIER", Value: "one", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsVariableRepositoryAdded{Org: "acme", Name: "tier", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsVariableRepositoryRemoved{Org: "acme", Name: "TIER", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", SelectedRepositories: []string{"acme/api", "acme/web"}}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "TIER", NewName: new("LEVEL"), Value: new("two"), Visibility: new(orgdomain.ActionsVisibilityAll)}},
		{"alice", orgdomain.ActionsVariableUpdated{Org: "acme", Name: "INSIDE", Visibility: new(orgdomain.ActionsVisibilitySelected)}},
		{orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: "team", Space: 1, PrivateRepos: 1, Seats: 5}},
		{orgdomain.HarnessActor, orgdomain.OrgPlanSet{Org: "acme", Name: orgdomain.PlanFree, Space: 976562499, PrivateRepos: 10000, Seats: 5}},
		{"alice", orgdomain.ActionsVariableUpdated{Repo: "acme/api", Name: "REGION", Value: new("us")}},
		{"alice", orgdomain.ActionsVariableDeleted{Repo: "acme/api", Name: "REGION"}},
		{"alice", orgdomain.ActionsVariableDeleted{Org: "acme", Name: "everywhere"}},
		{"alice", orgdomain.ActionsSecretSet{Repo: "acme/api", Name: "deploy_key", Value: "hunter2"}},
		{"alice", orgdomain.ActionsSecretSet{Repo: "acme/api", Name: "DEPLOY_KEY", Sealed: true}},
		{"alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_1", Visibility: orgdomain.ActionsVisibilitySelected, SelectedRepositories: []string{"acme/api"}}},
		{"alice", orgdomain.ActionsSecretRepositoryAdded{Org: "acme", Name: "npm_token", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsSecretRepositoryRemoved{Org: "acme", Name: "NPM_TOKEN", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsSecretRepositoriesSet{Org: "acme", Name: "NPM_TOKEN", Repositories: []string{"acme/api", "acme/web"}}},
		{"alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_2", Visibility: orgdomain.ActionsVisibilitySelected}},
		{"alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "DEPLOY_KEY", Value: "the organisation's", Visibility: orgdomain.ActionsVisibilityAll}},
		{"alice", orgdomain.ActionsSecretSet{Org: "acme", Name: "NPM_TOKEN", Value: "npm_3", Visibility: orgdomain.ActionsVisibilityPrivate}},
		{"alice", orgdomain.ActionsSecretDeleted{Repo: "acme/api", Name: "deploy_key"}},
		{"alice", orgdomain.ActionsSecretDeleted{Org: "acme", Name: "NPM_TOKEN"}},
		{"alice", orgdomain.ActionsPermissionsSet{Repo: "acme/api", Enabled: new(false)}},
		{"alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposSelected, SelectedRepositories: []string{"acme/web"}}},
		{"alice", orgdomain.ActionsRepositoryEnabled{Org: "acme", Repo: "acme/api"}},
		{"alice", orgdomain.ActionsPermissionsSet{Repo: "acme/api", Enabled: new(true)}},
		{"alice", orgdomain.ActionsRepositoryDisabled{Org: "acme", Repo: "acme/web"}},
		{"alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposNone}},
		{"alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposSelected}},
		{"alice", orgdomain.ActionsPermissionsSet{Org: "acme", EnabledRepositories: orgdomain.ActionsReposAll}},
		{"alice", orgdomain.ActionsSettingsChanged{Repo: "acme/api", RetentionDays: new(200)}},
		{"alice", orgdomain.ActionsSettingsChanged{Org: "acme", RetentionDays: new(60), ForkApproval: new(orgdomain.ApproveAllExternal)}},
		{"alice", orgdomain.ActionsSettingsChanged{Repo: "acme/api", ForkApproval: new(orgdomain.ApproveFirstTime)}},
		{"alice", orgdomain.ActionsSettingsChanged{Repo: "acme/web", RetentionDays: new(7)}},
	}
}

// TestActionsValuesAgreeWithOrgdomain: what a repository's workflows have of variables and of secrets is
// the same by the domain's index and by the projection, after every event of the story:
// the visibilities, the Free plan, a repository's own before its organisation's, and
// repositories that come and go.
func TestActionsValuesAgreeWithOrgdomain(t *testing.T) { //nolint:gocognit,funlen // four things of each repository after each event
	t.Parallel()
	ctx := context.Background()
	w := newWorld(t, time.Second)
	rd := orgproj.NewReader(w.proj)
	seen, off, chosen := 0, 0, 0
	for i, s := range slices.Concat(baseSteps(), story()) {
		w.do(s.actor, s.p)
		repos, err := projection.QueryAll(ctx, w.db(ctx), str, `SELECT o.login || '/' || r.name FROM repos r JOIN actors o ON o.id = r.owner_id`)
		if err != nil {
			t.Fatal(err)
		}
		for _, repo := range repos {
			id, err := rd.RepoID(ctx, repo)
			if err != nil {
				t.Fatal(err)
			}
			got, err := rd.ActionsFor(ctx, orgproj.ActionsVariables, id)
			if err != nil {
				t.Fatal(err)
			}
			want := w.org.ActionsVariables(repo)
			if !slices.EqualFunc(got, want, func(g orgproj.ActionsEntry, w orgdomain.ActionsValue) bool {
				return g.Name == w.Name && g.Value == w.Value && g.Sealed == w.Sealed
			}) {
				t.Fatalf("step %d (%T): %s has %v by the projection, %v by the domain", i+1, s.p, repo, got, want)
			}
			seen += len(got)
			secrets, err := rd.ActionsFor(ctx, orgproj.ActionsSecrets, id)
			if err != nil {
				t.Fatal(err)
			}
			if want := w.org.ActionsSecrets(repo); !slices.EqualFunc(secrets, want, func(g orgproj.ActionsEntry, w orgdomain.ActionsValue) bool {
				return g.Name == w.Name && g.Value == w.Value && g.Sealed == w.Sealed
			}) {
				t.Fatalf("step %d (%T): %s has the secrets %v by the projection, %v by the domain", i+1, s.p, repo, secrets, want)
			}
			seen += len(secrets)
			on, err := rd.ActionsPermissions(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if want := w.org.ActionsEnabled(repo); on.Enabled != want {
				t.Fatalf("step %d (%T): Actions is on in %s: %t by the projection, %t by the domain", i+1, s.p, repo, on.Enabled, want)
			}
			if !on.Enabled {
				off++
			}
			settings, err := rd.ActionsSettings(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			days, most := w.org.Retention(repo)
			if settings.RetentionDays != days || settings.MaxRetentionDays != most || settings.ForkApproval != w.org.ForkApproval(repo) {
				t.Fatalf("step %d (%T): the settings of %s are %+v by the projection, %d of %d days and %s by the domain", i+1, s.p, repo, settings, days, most, w.org.ForkApproval(repo))
			}
			if days != orgdomain.DefaultRetentionDays {
				chosen++
			}
		}
	}
	if chosen < 8 {
		t.Errorf("a repository kept other than 90 days %d times in the story: too few to tell the two apart", chosen)
	}
	if off < 8 {
		t.Errorf("Actions was off %d times in the story: too few to tell the two apart", off)
	}
	if seen < 40 {
		t.Errorf("the story gave its repositories %d variables in all: too few to tell the two apart", seen)
	}
}
