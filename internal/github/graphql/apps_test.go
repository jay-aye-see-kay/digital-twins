package graphql

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	gqlgen "github.com/99designs/gqlgen/graphql"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// readerApp is the base world's App and its installation on acme.
func (f *fixture) readerApp() (orgdb.App, orgdb.Installation) {
	f.t.Helper()
	var a orgdb.App
	var in orgdb.Installation
	err := f.tw.Exclusive(func() error {
		var err error
		if a, err = f.tw.Reader().AppBySlug(f.t.Context(), world.App); err != nil {
			return fmt.Errorf("app: %w", err)
		}
		if in, err = f.tw.Reader().AppInstallationOn(f.t.Context(), world.App, world.Org); err != nil {
			return fmt.Errorf("installation: %w", err)
		}
		return nil
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return a, in
}

// TestAppNode: node(id:) finds an App for its bot and its owner, with the
// fields its registration holds (card 081), and is NOT_FOUND to anyone
// else, as GET /apps/{slug} is a 404 (believed).
func TestAppNode(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	a, _ := f.readerApp()
	id := ids.Node(ids.App, a.ID)
	q := fmt.Sprintf(`{ node(id: %q) { ... on App { id databaseId slug name description url logoBackgroundColor clientId } } }`, id)
	want := fmt.Sprintf(`{"node":{"id":%q,"databaseId":%d,"slug":"acme-reader","name":"Acme Reader","description":"Reads everything in acme",`+
		`"url":"https://acme.test/reader","logoBackgroundColor":"ffffff","clientId":%q}}`, id, a.ID, a.ClientID)
	for _, v := range []string{world.Owner, world.AppBot} {
		f.ask(v, q).want(t, want)
	}
	f.ask(world.Erin, q).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+id+"'.")
}

// TestInstallationTokenNarrowedToRepositories: a token made for some of the
// installation's repositories finds only those of the private ones, in a
// lookup and in a list across repositories (card 081 and the security
// review, believed).
func TestInstallationTokenNarrowedToRepositories(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	_, in := f.readerApp()
	f.tell(write.By("twin", orgdomain.TokenIssued{Token: "narrow", Login: world.AppBot, Installation: in.ID, Repositories: []string{"api"}}))
	f.ask("token:narrow", `{ repository(owner: "acme", name: "api") { name } }`).want(t, `{"repository":{"name":"api"}}`)
	f.ask("token:narrow", `{ repository(owner: "acme", name: "ops") { name } }`).
		wantError(t, "NOT_FOUND", `["repository"]`, "Could not resolve to a Repository with the name 'acme/ops'.")
	f.ask(world.AppBot, `{ repository(owner: "acme", name: "ops") { name } }`).want(t, `{"repository":{"name":"ops"}}`)
	r := f.ask("token:narrow", `{ organization(login: "acme") { repositories(first: 20) { nodes { name } } } }`)
	if len(r.Errors) != 0 || strings.Contains(r.Raw, `"ops"`) || !strings.Contains(r.Raw, `"api"`) {
		t.Errorf("a list across repositories: %s", r.Raw)
	}
}

// TestTheGateAsksOfEveryMutation: an App without a permission hears that, whatever else the
// mutation would say, and its resolver isn't asked.
func TestTheGateAsksOfEveryMutation(t *testing.T) {
	t.Parallel()
	implemented, err := implementedFields()
	if err != nil {
		t.Fatal(err)
	}
	g := gate{implemented: implemented, mu: &sync.Mutex{}, r: &Resolver{writes: mutationWrites}}
	cred := auth.Credential{Viewer: world.AppBot, Installation: &orgdb.Grant{Org: "acme", Permissions: map[string]string{"metadata": "read"}}}
	asked := 0
	for coord := range implemented {
		field, ok := strings.CutPrefix(coord, "Mutation.")
		if !ok {
			continue
		}
		asked++
		ctx := gqlgen.WithFieldContext(auth.WithCredential(t.Context(), cred), &gqlgen.FieldContext{
			Object: "Mutation", Field: gqlgen.CollectedField{Field: &ast.Field{Name: field, Alias: field}},
		})
		if _, err := g.around(ctx, func(context.Context) (any, error) {
			t.Errorf("%s: its resolver was asked", field)
			return nil, nil
		}); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v", field, err)
		}
	}
	if asked < 100 {
		t.Errorf("only %d mutations are served", asked)
	}

	f := newBase(t)
	f.ask(world.AppBot, fmt.Sprintf(`mutation { updatePullRequest(input: {pullRequestId: %q, projectIds: ["P"]}) { clientMutationId } }`, f.subjectID(world.Owner, world.RepoAPI, 1))).
		wantError(t, "FORBIDDEN", `["updatePullRequest"]`, "Resource not accessible by integration")
}

// TestMutationsAsAnApp: the write gate (auth.MayWrite) for mutations. The
// base world's read-only installation is refused, one with administration
// write may change a repository's settings, and an organisation's isn't
// modelled for a bot.
func TestMutationsAsAnApp(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	repo := lookup(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { id } }`).Data, "repository", "id")
	org := lookup(f.ask(world.Owner, `{ organization(login: "acme") { id } }`).Data, "organization", "id")
	update := fmt.Sprintf(`mutation { updateRepository(input: {repositoryId: %q, description: "by the bot"}) { repository { description } } }`, repo)
	f.ask(world.AppBot, update).wantError(t, "FORBIDDEN", `["updateRepository"]`, "Resource not accessible by integration")
	f.tell(write.By("owen", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}),
		write.By("owen", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read", "organization_administration": "write"}}),
		write.By("twin", orgdomain.TokenIssued{Token: "builder-token", Login: "builder[bot]"}))
	f.ask("token:builder-token", update).want(t, `{"updateRepository":{"repository":{"description":"by the bot"}}}`)
	r := f.ask("token:builder-token", fmt.Sprintf(`mutation { updateOrganizationWebCommitSignoffSetting(input: {organizationId: %q, webCommitSignoffRequired: true}) { message } }`, org))
	if len(r.Errors) != 1 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("an organisation's setting by a bot: %s", r.Raw)
	}
}
