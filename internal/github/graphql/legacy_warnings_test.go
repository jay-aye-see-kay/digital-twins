package graphql

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/apptest"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// noRepo is a database ID no repository has.
const noRepo = 1 << 40

// repoIDs are a repository's legacy and current node IDs.
func (f *fixture) repoIDs(viewer, fullName string) (legacy, next string) {
	f.t.Helper()
	owner, name, _ := strings.Cut(fullName, "/")
	r := f.ask(viewer, fmt.Sprintf(`{ repository(owner: %q, name: %q) { id databaseId } }`, owner, name))
	n, _ := lookup(r.Data, "repository", "databaseId").(float64)
	if n == 0 {
		f.t.Fatalf("%s: %s", fullName, r.Raw)
	}
	return ids.LegacyNode("Repository", int64(n)), str(lookup(r.Data, "repository", "id"))
}

// warningsJSON is the extensions a response ends with, warning of legacy and
// next IDs in turn, with the words and members observed.
func warningsJSON(pairs ...string) string {
	var ws []string
	for pair := range slices.Chunk(pairs, 2) {
		ws = append(ws, fmt.Sprintf(`{"type":"DEPRECATION","message":"The id %[1]s is deprecated. Update your cache to use the next_global_id from the data payload.",`+
			`"data":{"legacy_global_id":"%[1]s","next_global_id":"%[2]s"},"link":"https://docs.github.com"}`, pair[0], pair[len(pair)-1]))
	}
	return `"extensions":{"warnings":[` + strings.Join(ws, ",") + `]}}`
}

func (r reply) wantWarnings(t *testing.T, pairs ...string) {
	t.Helper()
	if want := warningsJSON(pairs...); !strings.HasSuffix(r.Raw, want) {
		t.Errorf("got %s\nwant it to end %s", r.Raw, want)
	}
}

func (r reply) wantNoExtensions(t *testing.T) {
	t.Helper()
	if strings.Contains(r.Raw, "extensions") || strings.Contains(r.Raw, "DEPRECATION") {
		t.Errorf("a response with extensions: %s", r.Raw)
	}
}

func TestLegacyRepositoryID(t *testing.T) {
	f := readBase(t)
	api, apiNext := f.repoIDs("owen", world.RepoAPI)
	ops, opsNext := f.repoIDs("owen", world.RepoOps)
	org := f.id(`{ organization(login: "acme") { id } }`, "organization", "id")

	t.Run("node", func(t *testing.T) {
		r := f.ask("erin", fmt.Sprintf(`{ node(id: %q) { id ... on Repository { nameWithOwner } } }`, api))
		if want := fmt.Sprintf(`{"data":{"node":{"id":%q,"nameWithOwner":"acme/api"}},`, apiNext) + warningsJSON(api, apiNext); r.Raw != want {
			t.Errorf("got  %s\nwant %s", r.Raw, want)
		}
	})
	t.Run("nodes, a mix of forms", func(t *testing.T) {
		n := int64(lookup(f.ask("owen", `{ user(login: "owen") { databaseId } }`).Data, "user", "databaseId").(float64)) //nolint:forcetypeassert // a test
		user, pull := ids.LegacyNode("User", n), "MDExOlB1bGxSZXF1ZXN0MQ=="
		r := f.ask("owen", fmt.Sprintf(`{ nodes(ids: [%q, %q, %q, %q, %q, %q, %q]) { __typename id } }`, ops, org, apiNext, user, pull, api, ops))
		r.wantData(t, fmt.Sprintf(`{"nodes":[{"__typename":"Repository","id":%[1]q},{"__typename":"Organization","id":%[2]q},{"__typename":"Repository","id":%[3]q},
			{"__typename":"User","id":%[4]q},null,{"__typename":"Repository","id":%[3]q},{"__typename":"Repository","id":%[1]q}]}`, opsNext, org, apiNext, ids.Node(ids.User, n)))
		// A legacy ID of a type the twin doesn't read is still one that doesn't decode.
		r.wantError(t, "NOT_FOUND", `["nodes",4]`, "Could not resolve to a node with the global id of '"+pull+"'")
		// One for each repository, in the order given, and none for the account.
		r.wantWarnings(t, ops, opsNext, api, apiNext)
	})
	t.Run("the document's order", func(t *testing.T) {
		// gqlgen resolves these in no fixed order.
		for range 20 {
			r := f.ask("owen", fmt.Sprintf(`{ z: node(id: %[1]q) { id } ...F a: node(id: %[1]q) { id } } fragment F on Query { b: node(id: %[2]q) { id } }`, ops, api))
			r.wantWarnings(t, ops, opsNext, api, apiNext)
		}
	})
	t.Run("a variable", func(t *testing.T) {
		f.askVars("erin", `query($id: ID!) { node(id: $id) { id } }`, map[string]any{"id": api}).wantWarnings(t, api, apiNext)
	})
	t.Run("beside a field that fails", func(t *testing.T) {
		r := f.ask("erin", fmt.Sprintf(`{ node(id: %q) { ... on Repository { name primaryLanguage { name } } } }`, api))
		r.wantError(t, "NOT_IMPLEMENTED", `["node","primaryLanguage"]`, "not implemented: Repository.primaryLanguage")
		r.wantWarnings(t, api, apiNext)
	})
	t.Run("a request with none", func(t *testing.T) {
		f.ask("owen", fmt.Sprintf(`{ node(id: %q) { id } nodes(ids: [%q]) { id } }`, apiNext, org)).wantNoExtensions(t)
		f.ask("owen", `{ node(id: "MDEwOlJlcG9zaXRvcnkw") { id } }`). // 010:Repository0
										wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of 'MDEwOlJlcG9zaXRvcnkw'")
	})
}

// A request refused before it runs resolves no ID, so it warns of none.
func TestLegacyRepositoryIDOfARequestThatDoesNotRun(t *testing.T) {
	f := readBase(t)
	api, _ := f.repoIDs("owen", world.RepoAPI)
	many := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%q,", api), 101), ",")
	for _, c := range []struct{ name, query, says string }{
		{"the field gate", fmt.Sprintf(`mutation { createDiscussion(input: {repositoryId: %q, categoryId: "x", title: "t", body: "b"}) { clientMutationId } }`, api), "not implemented: Mutation.createDiscussion"},
		{"validation", fmt.Sprintf(`{ node(id: %q) { id nope } }`, api), "nope"},
		{"scopes", fmt.Sprintf(`{ node(id: %q) { id } organization(login: "acme") { requiresTwoFactorAuthentication } }`, api), typeInsufficientScopes},
		{"too many nodes", fmt.Sprintf(`{ node(id: %q) { id } nodes(ids: [%s]) { id } }`, api, many), typeArgumentLimit},
		{"a dry run", fmt.Sprintf(`{ node(id: %q) { id } rateLimit(dryRun: true) { cost } }`, api), `{"data":{"rateLimit":{"cost":1}}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := f.ask("erin", c.query)
			if !strings.Contains(r.Raw, c.says) || strings.Contains(r.Raw, "DEPRECATION") || strings.Contains(r.Raw, "warnings") {
				t.Errorf("want %s and no warning: %s", c.says, r.Raw)
			}
		})
	}
}

// legacyRepoArguments are requests that name a repository by the ID %[1]q, one
// for each way the twin reads such an argument. %[2]q is an issue type's.
var legacyRepoArguments = map[string]string{ //nolint:gochecknoglobals // a constant table
	"node":               `{ node(id: %[1]q) { id } }`,
	"nodes":              `{ nodes(ids: [%[1]q]) { id } }`,
	"IssueType.issues":   `{ node(id: %[2]q) { ... on IssueType { issues(first: 1, repositoryId: %[1]q) { totalCount } } } }`,
	"createIssue":        `mutation { createIssue(input: {repositoryId: %[1]q, title: "Old ID"}) { issue { title } } }`,
	"updateRepository":   `mutation { updateRepository(input: {repositoryId: %[1]q, description: "Old ID"}) { repository { description } } }`,
	"addStar":            `mutation { addStar(input: {starrableId: %[1]q}) { starrable { viewerHasStarred } } }`,
	"updateSubscription": `mutation { updateSubscription(input: {subscribableId: %[1]q, state: IGNORED}) { subscribable { viewerSubscription } } }`,
	"createRepositoryRuleset": `mutation { createRepositoryRuleset(input: {sourceId: %[1]q, name: "Old ID", target: BRANCH, enforcement: DISABLED,
		conditions: {refName: {include: ["~ALL"], exclude: []}}}) { ruleset { name } } }`,
}

func legacyRepoRequest(name, id, issueType string) string {
	q := legacyRepoArguments[name]
	if !strings.Contains(q, "%[2]q") {
		return fmt.Sprintf(q, id)
	}
	return fmt.Sprintf(q, id, issueType)
}

// Every argument that names a repository takes its legacy ID, does the same as
// for the current one, and warns of it.
func TestEveryRepositoryArgumentTakesALegacyID(t *testing.T) {
	t.Parallel()
	for name := range legacyRepoArguments {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var bodies [2]string
			for i := range bodies {
				f := newBase(t)
				typ := f.id(`{ organization(login: "acme") { issueTypes(first: 1) { nodes { id } } } }`, "organization", "issueTypes", "nodes", 0, "id")
				legacy, next := f.repoIDs("owen", world.RepoAPI)
				viewer := "owen"
				if name == "updateSubscription" {
					viewer = f.notifier("owen")
				}
				id := []string{next, legacy}[i]
				r := f.ask(viewer, legacyRepoRequest(name, id, typ))
				if len(r.Errors) != 0 {
					t.Fatalf("%s: %s", id, r.Raw)
				}
				bodies[i] = r.Raw
				if i == 1 {
					bodies[i] = strings.TrimSuffix(r.Raw, ","+warningsJSON(legacy, next)) + "}"
				}
			}
			if bodies[0] != bodies[1] {
				t.Errorf("by its current ID %s\nby its legacy ID %s", bodies[0], bodies[1])
			}
		})
	}
}

// A mutation that names two repositories warns of both, the first argument read first.
func TestLegacyRepositoryIDsOfAPullRequest(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	api, next := f.repoIDs("owen", world.RepoAPI)
	ops, opsNext := f.repoIDs("owen", world.RepoOps)
	r := f.ask("owen", fmt.Sprintf(`mutation { createPullRequest(input: {repositoryId: %q, headRepositoryId: %q, baseRefName: "main", headRefName: "x", title: "t"}) { clientMutationId } }`, api, ops))
	if len(r.Errors) != 1 { // the head isn't there: both were resolved first
		t.Errorf("%s", r.Raw)
	}
	r.wantWarnings(t, api, next, ops, opsNext)
}

// A repository the viewer can't see answers as one that doesn't exist, to the
// byte but for the ID asked for: no warning, no new ID, nothing appended.
func TestHiddenLegacyRepositoryIDIsAMissingOne(t *testing.T) {
	missing := ids.LegacyNode("Repository", noRepo)
	same := func(t *testing.T, f *fixture, viewer, name, hidden, typ string) {
		t.Helper()
		h, m := f.ask(viewer, legacyRepoRequest(name, hidden, typ)), f.ask(viewer, legacyRepoRequest(name, missing, typ))
		if got := strings.ReplaceAll(h.Raw, hidden, missing); got != m.Raw || h.Status != m.Status {
			t.Errorf("hidden  %s\nmissing %s", h.Raw, m.Raw)
		}
		if !strings.Contains(m.Raw, "NOT_FOUND") || !strings.Contains(m.Raw, missing) {
			t.Errorf("%s", m.Raw)
		}
		h.wantNoExtensions(t)
	}

	f := newBase(t)
	ops, _ := f.repoIDs("owen", world.RepoOps)
	typ := f.id(`{ organization(login: "acme") { issueTypes(first: 1) { nodes { id } } } }`, "organization", "issueTypes", "nodes", 0, "id")
	notes, _ := f.repoIDs(world.Frank, world.RepoNotes)
	notifier := f.notifier("erin")
	for name := range legacyRepoArguments {
		t.Run(name, func(t *testing.T) {
			viewer, hidden := "erin", ops
			switch name {
			case "updateSubscription":
				viewer = notifier
			case "IssueType.issues":
				viewer, hidden = world.Bob, notes // who sees the issue type, as erin doesn't
			}
			same(t, f, viewer, name, hidden, typ)
		})
	}

	apps, issuer := newAppWriters(t)
	shop, _ := apps.repoIDs(world.Owner, world.RepoShop)
	vault, _ := apps.repoIDs(world.Owner, world.RepoVault)
	all := issuer.Token(world.Gate, world.Org, apptest.Ask{}).Token
	narrowed := issuer.Token(world.Gate, world.Org, apptest.Ask{Repositories: []string{"api"}}).Token
	t.Run("an App's token, not selected", func(t *testing.T) { same(t, apps, "token:"+all, "node", vault, "") })
	t.Run("an App's token, narrowed away", func(t *testing.T) { same(t, apps, "token:"+narrowed, "node", shop, "") })
	t.Run("an App's token, selected", func(t *testing.T) {
		if r := apps.ask("token:"+all, legacyRepoRequest("node", shop, "")); !strings.Contains(r.Raw, "DEPRECATION") {
			t.Errorf("%s", r.Raw)
		}
	})
}
