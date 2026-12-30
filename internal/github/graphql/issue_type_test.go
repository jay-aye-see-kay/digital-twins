package graphql

import (
	"fmt"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestIssueTypesGraphQL (card 090): the defaults through the organisation
// and a repository, an owner's create, update and delete as single events,
// node(id:), and the refusals.
func TestIssueTypesGraphQL(t *testing.T) {
	f := newBase(t)
	f.ask(world.Alice, `{ organization(login: "acme") { issueTypes(first: 10) { totalCount nodes { name color isEnabled description } } } }`).
		want(t, `{"organization":{"issueTypes":{"totalCount":3,"nodes":[{"name":"Task","color":"YELLOW","isEnabled":true,"description":"A specific piece of work"},{"name":"Bug","color":"RED","isEnabled":true,"description":"An unexpected problem or behavior"},{"name":"Feature","color":"BLUE","isEnabled":true,"description":"A request, idea, or new functionality"}]}}}`)
	f.ask(world.Alice, `{ organization(login: "acme") { issueTypes(first: 2, orderBy: {field: NAME, direction: ASC}) { nodes { name } pageInfo { hasNextPage } } } }`).
		want(t, `{"organization":{"issueTypes":{"nodes":[{"name":"Bug"},{"name":"Feature"}],"pageInfo":{"hasNextPage":true}}}}`)
	orgID := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])

	var r reply
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { createIssueType(input: {ownerId: %q, name: "Epic", color: GREEN, isEnabled: true, clientMutationId: "c"}) { clientMutationId issueType { id name color description isEnabled } } }`, orgID))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeCreated{Org: "acme", Name: "Epic", Color: orgdomain.IssueTypeGreen, Enabled: true}})
	created := obj(obj(r.Data)["createIssueType"])
	epic := str(obj(created["issueType"])["id"])
	_, _, epicID, err := ids.ParseRepoNode(epic)
	if err != nil {
		t.Fatal(err)
	}
	r.want(t, fmt.Sprintf(`{"createIssueType":{"clientMutationId":"c","issueType":{"id":%q,"name":"Epic","color":"GREEN","description":null,"isEnabled":true}}}`, epic))
	f.ask(world.Alice, fmt.Sprintf(`{ node(id: %q) { __typename ... on IssueType { name } } }`, epic)).
		want(t, `{"node":{"__typename":"IssueType","name":"Epic"}}`)

	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { updateIssueType(input: {issueTypeId: %q, description: "Big", isEnabled: false}) { issueType { name description isEnabled } } }`, epic))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeUpdated{Org: "acme", ID: epicID, Description: new("Big"), Enabled: new(false)}})
	r.want(t, `{"updateIssueType":{"issueType":{"name":"Epic","description":"Big","isEnabled":false}}}`)
	// A repository shows only the enabled ones; a user's has none.
	f.ask(world.Dave, `{ repository(owner: "acme", name: "billing") { issueTypes(first: 10) { totalCount } epic: issueType(name: "epic") { name } bug: issueType(name: "BUG") { name } } }`).
		want(t, `{"repository":{"issueTypes":{"totalCount":3},"epic":null,"bug":{"name":"Bug"}}}`)
	f.ask(world.Frank, `{ repository(owner: "frank", name: "dotfiles") { issueTypes(first: 10) { totalCount nodes { name } } } }`).
		want(t, `{"repository":{"issueTypes":{"totalCount":0,"nodes":[]}}}`)

	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { deleteIssueType(input: {issueTypeId: %q}) { clientMutationId } }`, epic))
	})
	r.wantError(t, typeForbidden, `["deleteIssueType"]`, "alice does not have the correct permissions to execute `DeleteIssueType`")
	twintest.WantAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { deleteIssueType(input: {issueTypeId: %q}) { clientMutationId deletedIssueTypeId } }`, epic))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.IssueTypeDeleted{Org: "acme", ID: epicID}})
	r.want(t, fmt.Sprintf(`{"deleteIssueType":{"clientMutationId":null,"deletedIssueTypeId":%q}}`, epic))
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { deleteIssueType(input: {issueTypeId: %q}) { clientMutationId } }`, epic))
	})
	r.wantError(t, typeNotFound, `["deleteIssueType"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", epic))
	// A member who isn't an owner can't create one; an outsider can't see them.
	twintest.WantNothingAppended(t, f.tw, func() {
		r = f.ask(world.Alice, fmt.Sprintf(`mutation { createIssueType(input: {ownerId: %q, name: "x", isEnabled: true}) { clientMutationId } }`, orgID))
	})
	r.wantError(t, typeForbidden, `["createIssueType"]`, "alice does not have the correct permissions to execute `CreateIssueType`")
	bug := str(obj(obj(obj(f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { issueType(name: "Bug") { id } } }`).Data)["repository"])["issueType"])["id"])
	f.ask(world.Erin, fmt.Sprintf(`{ node(id: %q) { id } }`, bug)).wantError(t, typeNotFound, `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", bug))
}

// TestIssueTypesScopes (card 090's review): Organization.issueTypes takes
// what REST's list accepts (admin:org, read:org or write:org, believed), so
// a repo-only token is refused the query; read:org reaches it.
func TestIssueTypesScopes(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("alice", orgdomain.TokenIssued{Token: "alice-repo", Login: "alice", Scopes: []string{"repo"}}))
	const q = `{ organization(login: "acme") { issueTypes(first: 1) { totalCount } } }`
	r := f.ask("token:alice-repo", q)
	r.wantData(t, `null`)
	r.wantError(t, "INSUFFICIENT_SCOPES", `null`, scopeMessage("issueTypes", "['admin:org', 'read:org', 'write:org']", "['repo']"))
	f.ask(narrow(f), q).want(t, `{"organization":{"issueTypes":{"totalCount":3}}}`)
}
