package orgproj_test

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
