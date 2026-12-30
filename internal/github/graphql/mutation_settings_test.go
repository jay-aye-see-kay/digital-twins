package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestSettingsMutations (card 073): each settings mutation appends its one
// event and answers with what a read shows a moment later.
func TestSettingsMutations(t *testing.T) {
	f := newBase(t)
	ops := str(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "ops") { id } }`).Data)["repository"])["id"])
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	var r reply

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateRepository(input: {repositoryId: %q, name: "ops", description: "Ops", hasWikiEnabled: false,
			pullRequestCreationPolicy: COLLABORATORS_ONLY, clientMutationId: "m1"}) { clientMutationId repository { description hasWikiEnabled pullRequestCreationPolicy } } }`, ops))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoSettingsChanged{
		Repo: "acme/ops", Description: new("Ops"), HasWiki: new(false),
		RepoSettingsChange: orgdomain.RepoSettingsChange{PullRequestCreationPolicy: new(orgdomain.PullRequestsByCollaborators)},
	}})
	r.want(t, `{"updateRepository":{"clientMutationId":"m1","repository":{"description":"Ops","hasWikiEnabled":false,"pullRequestCreationPolicy":"COLLABORATORS_ONLY"}}}`)

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateRepositoryWebCommitSignoffSetting(input: {repositoryId: %q, webCommitSignoffRequired: true}) { repository { webCommitSignoffRequired } } }`, ops))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoSettingsChanged{Repo: "acme/ops", RepoSettingsChange: orgdomain.RepoSettingsChange{WebCommitSignoffRequired: new(true)}}})
	r.want(t, `{"updateRepositoryWebCommitSignoffSetting":{"repository":{"webCommitSignoffRequired":true}}}`)

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { archiveRepository(input: {repositoryId: %q}) { repository { isArchived } } }`, ops))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoArchived{Repo: "acme/ops"}})
	r.want(t, `{"archiveRepository":{"repository":{"isArchived":true}}}`)
	// Archiving it again changes nothing; updating it is refused.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { archiveRepository(input: {repositoryId: %q}) { repository { isArchived } } }`, ops))
	})
	r.want(t, `{"archiveRepository":{"repository":{"isArchived":true}}}`)
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateRepository(input: {repositoryId: %q, description: "later"}) { repository { id } } }`, ops))
	})
	r.wantError(t, typeForbidden, `["updateRepository"]`, msgArchived)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { unarchiveRepository(input: {repositoryId: %q}) { repository { isArchived } } }`, ops))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoUnarchived{Repo: "acme/ops"}})
	r.want(t, `{"unarchiveRepository":{"repository":{"isArchived":false}}}`)

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateOrganizationWebCommitSignoffSetting(input: {organizationId: %q, webCommitSignoffRequired: true}) { organization { webCommitSignoffRequired } } }`, acme))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.OrgSettingChanged{Org: "acme", WebCommitSignoffRequired: new(true)}})
	r.want(t, `{"updateOrganizationWebCommitSignoffSetting":{"organization":{"webCommitSignoffRequired":true}}}`)
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateOrganizationAllowPrivateRepositoryForkingSetting(input: {organizationId: %q, forkingEnabled: true}) { organization { membersCanForkPrivateRepositories } } }`, acme))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.OrgSettingChanged{Org: "acme", MembersCanForkPrivateRepos: new(true)}})
	r.want(t, `{"updateOrganizationAllowPrivateRepositoryForkingSetting":{"organization":{"membersCanForkPrivateRepositories":true}}}`)
}

// TestSettingsMutationRefusals: each is an error at the mutation's path and
// appends nothing.
func TestSettingsMutationRefusals(t *testing.T) {
	f := newBase(t)
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-admin-org", Login: "alice", Scopes: []string{"repo", "admin:org"}}))
	api := str(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { id } }`).Data)["repository"])["id"])
	ops := str(obj(obj(f.ask(world.Owner, `{ repository(owner: "acme", name: "ops") { id } }`).Data)["repository"])["id"])
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	cases := []struct {
		name, login, mutation, typ, message string
	}{
		{"a writer", "alice", fmt.Sprintf(`updateRepository(input: {repositoryId: %q, description: "x"})`, api), typeForbidden,
			"alice does not have the correct permissions to execute `UpdateRepository`"},
		{"a repository the viewer can't see", "erin", fmt.Sprintf(`archiveRepository(input: {repositoryId: %q})`, ops), typeNotFound,
			"Could not resolve to a node with the global id of '" + ops + "'."},
		{"a member, on the organisation", "token:alice-admin-org", fmt.Sprintf(`updateOrganizationWebCommitSignoffSetting(input: {organizationId: %q, webCommitSignoffRequired: true})`, acme), typeForbidden,
			"alice does not have the correct permissions to execute `UpdateOrganizationWebCommitSignoffSetting`"},
		// A token without admin:org is refused before the mutation runs.
		{"a member without admin:org", "alice", fmt.Sprintf(`updateOrganizationAllowPrivateRepositoryForkingSetting(input: {organizationId: %q, forkingEnabled: true})`, acme), typeInsufficientScopes, ""},
		{"a rename", world.Owner, fmt.Sprintf(`updateRepository(input: {repositoryId: %q, name: "api2"})`, api), typeNotImplemented, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNothingAppended(t, f.tw, func() { r = f.ask(c.login, `mutation { `+c.mutation+` { clientMutationId } }`) })
			if c.message == "" {
				if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != c.typ {
					t.Errorf("want one %s error: %s", c.typ, r.Raw)
				}
				return
			}
			r.wantError(t, c.typ, fmt.Sprintf("[%q]", firstField(c.mutation)), c.message)
		})
	}
}

// firstField is the field name a mutation selection starts with.
func firstField(sel string) string {
	for i, c := range sel {
		if c == '(' {
			return sel[:i]
		}
	}
	return sel
}
