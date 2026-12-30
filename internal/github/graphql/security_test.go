package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/twin/twintest"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// Regression tests for the security review of card 081's installation
// tokens (H1, H2, H3, M2). Believed, all of it: no capture has an
// installation token (record-app-auth).

// installationOn is the ID of the App's installation on acme.
func (f *fixture) installationOn(slug string) int64 {
	f.t.Helper()
	var in orgproj.Installation
	if err := f.tw.Exclusive(func() error {
		var err error
		in, err = f.tw.Reader().AppInstallationOn(f.t.Context(), slug, world.Org)
		if err != nil {
			return fmt.Errorf("installation: %w", err)
		}
		return nil
	}); err != nil {
		f.t.Fatal(err)
	}
	return in.ID
}

// TestRepositoryMutationsFollowANarrowedToken (H1): an App with
// administration=write whose token is narrowed to acme/api can't change the
// private acme/ops (NOT_FOUND, as one it can't see) nor the public acme/api
// when narrowed to ops (FORBIDDEN), by updateRepository or updateTopics.
func TestRepositoryMutationsFollowANarrowedToken(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	ops := lookup(f.ask(world.Owner, `{ repository(owner: "acme", name: "ops") { id } }`).Data, "repository", "id")
	api := lookup(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { id } }`).Data, "repository", "id")
	f.append(eventlog.By("owen", orgdomain.AppRegistered{Slug: "builder", Name: "Builder", Owner: "acme"}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "builder", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"administration": "write", "metadata": "read"}}))
	in := f.installationOn("builder")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "to-api", Login: "builder[bot]", Installation: in, Repositories: []string{"api"}}),
		eventlog.By("twin", orgdomain.TokenIssued{Token: "to-ops", Login: "builder[bot]", Installation: in, Repositories: []string{"ops"}}))
	update := func(id any) string {
		return fmt.Sprintf(`mutation { updateRepository(input: {repositoryId: %q, description: "pwned"}) { clientMutationId } }`, id)
	}
	topics := func(id any) string {
		return fmt.Sprintf(`mutation { updateTopics(input: {repositoryId: %q, topicNames: ["pwned"]}) { clientMutationId } }`, id)
	}
	twintest.WantNothingAppended(t, f.tw, func() {
		f.ask("token:to-api", update(ops)).wantError(t, "NOT_FOUND", `["updateRepository"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
		f.ask("token:to-api", topics(ops)).wantError(t, "NOT_FOUND", `["updateTopics"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", ops))
		for _, q := range []string{update(api), topics(api)} {
			if r := f.ask("token:to-ops", q); len(r.Errors) != 1 || r.Errors[0]["type"] != "FORBIDDEN" {
				t.Errorf("a public repository outside the narrowing: %s", r.Raw)
			}
		}
	})
	f.ask("token:to-ops", update(ops)).want(t, `{"updateRepository":{"clientMutationId":null}}`)
}

// TestATokenReachesItsInstallationsAccountOnly (H2): a public App's token
// for its acme installation doesn't find zeta's private repository, though
// the App is installed on zeta too.
func TestATokenReachesItsInstallationsAccountOnly(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.append(eventlog.By("frank", orgdomain.OrgCreated{Login: "zeta", Name: "Zeta"}),
		eventlog.By("frank", orgdomain.RepoCreated{Owner: "zeta", Name: "secret", Visibility: orgdomain.Private, AutoInit: true}),
		eventlog.By("owen", orgdomain.AppRegistered{Slug: "roamer", Name: "Roamer", Owner: "acme", Public: true}),
		eventlog.By("owen", orgdomain.AppInstalled{App: "roamer", Org: "acme", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "metadata": "read"}}),
		eventlog.By("frank", orgdomain.AppInstalled{App: "roamer", Org: "zeta", Selection: orgdomain.SelectionAll, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "acme-tok", Login: "roamer[bot]", Installation: f.installationOn("roamer")}))
	f.ask("token:acme-tok", `{ repository(owner: "zeta", name: "secret") { name } }`).
		wantError(t, "NOT_FOUND", `["repository"]`, "Could not resolve to a Repository with the name 'zeta/secret'.")
	f.ask("token:acme-tok", `{ repository(owner: "acme", name: "ops") { name } }`).want(t, `{"repository":{"name":"ops"}}`)
	f.ask("token:acme-tok", `{ organization(login: "zeta") { repositories(first: 10) { totalCount } } }`).
		want(t, `{"organization":{"repositories":{"totalCount":0}}}`)
	r := f.ask("token:acme-tok", `{ organization(login: "acme") { repositories(first: 20) { nodes { name } } } }`)
	if len(r.Errors) != 0 || !strings.Contains(r.Raw, `"ops"`) {
		t.Errorf("acme's token on acme's repositories: %s", r.Raw)
	}
}

// TestPermissionsFollowTheObjectNotTheEntryField (M2): a token without
// members can't reach a team through node(id:) (NOT_FOUND: the projection
// shows teams by the token's own members permission), nor without
// pull_requests a pull request (FORBIDDEN, by the object's type), though it
// may resolve node(id:) itself.
func TestPermissionsFollowTheObjectNotTheEntryField(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.makeAPIPrivate() // a public one asks for none of these (TestAppsReadPublicRepositories)
	_, in := f.readerApp()
	team := lookup(f.ask(world.Owner, `{ organization(login: "acme") { team(slug: "security") { id } } }`).Data, "organization", "team", "id")
	pull := lookup(f.ask(world.Owner, `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { id } } }`).Data, "repository", "pullRequest", "id")
	f.append(eventlog.By("twin", orgdomain.TokenIssued{Token: "contents", Login: world.AppBot, Installation: in.ID, Permissions: map[string]string{"contents": "read", "metadata": "read"}}))
	f.ask("token:contents", `{ organization(login: "acme") { teams(first: 5) { totalCount } } }`).
		wantError(t, "FORBIDDEN", `["organization","teams"]`, "Resource not accessible by integration")
	f.ask("token:contents", fmt.Sprintf(`{ node(id: %q) { ... on Team { slug members(first: 5) { nodes { login } } repositories(first: 5) { nodes { name } } } } }`, team)).
		wantError(t, "NOT_FOUND", `["node"]`, fmt.Sprintf("Could not resolve to a node with the global id of '%s'.", team))
	f.ask("token:contents", fmt.Sprintf(`{ nodes(ids: [%q]) { ... on PullRequest { title } } }`, pull)).
		wantError(t, "FORBIDDEN", `["nodes"]`, "Resource not accessible by integration")
	f.ask("token:contents", fmt.Sprintf(`{ node(id: %q) { ... on PullRequest { title } } }`, pull)).
		wantError(t, "FORBIDDEN", `["node"]`, "Resource not accessible by integration")
	// The installation's own token, with members, sees the team.
	f.ask(world.AppBot, fmt.Sprintf(`{ node(id: %q) { ... on Team { slug } } }`, team)).want(t, `{"node":{"slug":"security"}}`)
}
