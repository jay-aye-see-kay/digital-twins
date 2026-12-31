package graphql

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// TestCreateRepository: createRepository writes one RepoCreated and
// answers with the repository as Query.repository shows it.
func TestCreateRepository(t *testing.T) {
	f := newBase(t)
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	const repoFields = `nameWithOwner visibility isPrivate description homepageUrl hasIssuesEnabled hasWikiEnabled isTemplate viewerPermission`
	const fields = `clientMutationId repository { ` + repoFields + ` }`
	var r reply
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask(world.Owner, fmt.Sprintf(`mutation { createRepository(input: {name: "web", ownerId: %q, visibility: PRIVATE, description: "The website", homepageUrl: "https://acme.example", hasIssuesEnabled: false, template: true, clientMutationId: "m1"}) { %s } }`, acme, fields))
	}, twintest.Want{Actor: world.Owner, Payload: orgdomain.RepoCreated{
		Owner: "acme", Name: "web", Visibility: orgdomain.Private, Description: "The website", Homepage: "https://acme.example",
		HasIssues: new(false), HasWiki: new(false), IsTemplate: true,
	}})
	r.want(t, `{"createRepository":{"clientMutationId":"m1","repository":{"nameWithOwner":"acme/web","visibility":"PRIVATE","isPrivate":true,
		"description":"The website","homepageUrl":"https://acme.example","hasIssuesEnabled":false,"hasWikiEnabled":false,"isTemplate":true,"viewerPermission":"ADMIN"}}}`)
	read := f.ask(world.Owner, `{ repository(owner: "acme", name: "web") { `+repoFields+` } }`)
	if jsonString(t, obj(read.Data)["repository"]) != jsonString(t, obj(obj(r.Data)["createRepository"])["repository"]) {
		t.Errorf("the payload isn't the read: %s against %s", r.Raw, read.Raw)
	}

	// Without ownerId, in the viewer's own account.
	twintest.WantWrites(t, f.tw, func() {
		r = f.ask("frank", `mutation { createRepository(input: {name: "blog", visibility: PUBLIC}) { repository { nameWithOwner } } }`)
	}, twintest.Want{Actor: "frank", Payload: orgdomain.RepoCreated{Owner: "frank", Name: "blog", Visibility: orgdomain.Public, HasWiki: new(false)}})
	r.want(t, `{"createRepository":{"repository":{"nameWithOwner":"frank/blog"}}}`)

	// A member who creates one is its admin, even with no base permission.
	f.tell(write.By("owen", orgdomain.OrgSettingChanged{Org: "acme", DefaultRepositoryPermission: new(orgdomain.None), MembersCanCreatePrivateRepositories: new(true)}))
	r = f.ask("dana", fmt.Sprintf(`mutation { createRepository(input: {name: "site", ownerId: %q, visibility: PRIVATE}) { repository { nameWithOwner viewerPermission } } }`, acme))
	r.want(t, `{"createRepository":{"repository":{"nameWithOwner":"acme/site","viewerPermission":"ADMIN"}}}`)
	f.ask("dana", `{ repository(owner: "acme", name: "site") { viewerPermission } }`).want(t, `{"repository":{"viewerPermission":"ADMIN"}}`)
}

// TestCreateRepositoryRefusals: each is an error at the mutation's path,
// with a null payload, and writes nothing.
func TestCreateRepositoryRefusals(t *testing.T) {
	f := newBase(t)
	acme := str(obj(obj(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data)["organization"])["id"])
	f.tell(write.By("alice", orgdomain.TokenIssued{Token: "alice-gist", Login: "alice", Scopes: []string{"gist"}}),
		write.By("owen", orgdomain.TokenIssued{Token: "owen-public", Login: "owen", Scopes: []string{"public_repo"}}))
	nobody := ids.Node(ids.Organization, 999999)
	cases := []struct {
		name, login, input, typ, message string
	}{
		{"a name taken", "frank", `{name: "dotfiles", visibility: PUBLIC}`, typeUnprocessable, "Name already exists on this account"},
		{"a member, when members can't create", "alice", fmt.Sprintf(`{name: "x", ownerId: %q, visibility: PUBLIC}`, acme), typeForbidden,
			"alice does not have the correct permissions to execute `CreateRepository`"},
		{"an owner that isn't there", world.Owner, fmt.Sprintf(`{name: "x", ownerId: %q, visibility: PUBLIC}`, nobody), typeNotFound,
			"Could not resolve to a node with the global id of '" + nobody + "'."},
		{"internal visibility", world.Owner, `{name: "x", visibility: INTERNAL}`, typeNotImplemented, ""},
		{"an empty name", world.Owner, `{name: "", visibility: PUBLIC}`, typeUnprocessable, "Name is too short (minimum is 1 character)"},
		{"a name GitHub rewrites", world.Owner, `{name: "my repo", visibility: PUBLIC}`, typeNotImplemented, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var r reply
			twintest.WantNoWrite(t, f.tw, func() {
				r = f.ask(c.login, `mutation { createRepository(input: `+c.input+`) { repository { id } } }`)
			})
			if c.message == "" {
				if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != c.typ {
					t.Errorf("want one %s error: %s", c.typ, r.Raw)
				}
				return
			}
			r.wantError(t, c.typ, `["createRepository"]`, c.message)
			r.wantData(t, `{"createRepository":null}`)
		})
	}
	// A token without repo or public_repo is refused before the mutation
	// runs, and so is a public_repo token asking for a private repository
	// (as REST's create, believed), whether the visibility is written in the
	// document or passed as a variable.
	for _, c := range []struct {
		name, login, query string
		vars               map[string]any
		need               string
	}{
		{"no repo or public_repo", "token:alice-gist", `mutation { createRepository(input: {name: "x", visibility: PUBLIC}) { repository { id } } }`, nil, "'public_repo', 'repo'"},
		{"public_repo, for a private one", "token:owen-public", `mutation { createRepository(input: {name: "x", visibility: PRIVATE}) { repository { id } } }`, nil, "'repo'"},
		{"public_repo, for a private one in a variable", "token:owen-public",
			`mutation($v: RepositoryVisibility!) { createRepository(input: {name: "x", visibility: $v}) { repository { id } } }`, map[string]any{"v": "PRIVATE"}, "'repo'"},
	} {
		t.Run(c.name, func(t *testing.T) {
			twintest.WantNoWrite(t, f.tw, func() {
				r := f.askVars(c.login, c.query, c.vars)
				if len(r.Errors) != 1 || str(r.Errors[0]["type"]) != typeInsufficientScopes || r.Data != nil ||
					!strings.Contains(str(r.Errors[0]["message"]), "The 'createRepository' field requires one of the following scopes: ["+c.need+"]") {
					t.Errorf("want INSUFFICIENT_SCOPES needing %s and no data: %s", c.need, r.Raw)
				}
			})
		})
	}
	// public_repo is enough for a public one.
	if r := f.ask("token:owen-public", `mutation { createRepository(input: {name: "pub", visibility: PUBLIC}) { repository { nameWithOwner } } }`); len(r.Errors) != 0 {
		t.Errorf("a public create with public_repo: %s", r.Raw)
	}
}

// A resolver built without a writer (a read-only use of the package) says
// so, rather than claiming the check refused the mutation.
func TestMutationWithoutWriter(t *testing.T) {
	t.Parallel()

	ctx := gqlgen.WithFieldContext(t.Context(), &gqlgen.FieldContext{Field: gqlgen.CollectedField{Field: &ast.Field{Name: "createRepository"}}})
	err := (&Resolver{}).command(ctx, orgdomain.RepoCreated{Owner: "acme", Name: "x"}, refusals{})
	if !errors.Is(err, errNoWriter) || errors.Is(err, orgdomain.ErrUnmapped) {
		t.Errorf("error = %v, want errNoWriter", err)
	}
}
