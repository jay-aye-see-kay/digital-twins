package graphql

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// id asks for an object's node ID.
func (f *fixture) id(query string, path ...any) string {
	f.t.Helper()
	r := f.ask("owen", query)
	s := str(lookup(r.Data, path...))
	if s == "" {
		f.t.Fatalf("no id at %v: %s", path, r.Raw)
	}
	return s
}

func TestNode(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	org := f.id(`{ organization(login: "acme") { id } }`, "organization", "id")
	owen := f.id(`{ user(login: "owen") { id } }`, "user", "id")
	api := f.id(`{ repository(owner: "acme", name: "api") { id } }`, "repository", "id")
	ops := f.id(`{ repository(owner: "acme", name: "ops") { id } }`, "repository", "id")
	const typename = `__typename id ... on Actor { login } ... on Repository { nameWithOwner }`
	node := func(viewer, id string) reply {
		return f.ask(viewer, fmt.Sprintf(`{ node(id: %q) { %s } }`, id, typename))
	}

	node("erin", org).want(t, fmt.Sprintf(`{"node":{"__typename":"Organization","id":%q,"login":"acme"}}`, org))
	node("erin", owen).want(t, fmt.Sprintf(`{"node":{"__typename":"User","id":%q,"login":"owen"}}`, owen))
	node("erin", api).want(t, fmt.Sprintf(`{"node":{"__typename":"Repository","id":%q,"nameWithOwner":"acme/api"}}`, api))
	node("owen", ops).want(t, fmt.Sprintf(`{"node":{"__typename":"Repository","id":%q,"nameWithOwner":"acme/ops"}}`, ops))

	// The type prefix is a hint (observed 2026-11-29): "U_" finds an
	// organisation too, and the object's own ID comes back; "O_" finds only
	// organisations.
	asUser := "U_" + strings.TrimPrefix(org, "O_")
	node("erin", asUser).want(t, fmt.Sprintf(`{"node":{"__typename":"Organization","id":%q,"login":"acme"}}`, org))
	asOrg := "O_" + strings.TrimPrefix(owen, "U_")
	node("erin", asOrg).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+asOrg+"'.")

	// A private repository's ID is no more than a missing one, to a viewer who can't read it.
	hidden := node("erin", ops)
	hidden.wantData(t, `{"node":null}`)
	hidden.wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of '"+ops+"'.")

	// An ID that doesn't decode has no full stop in its message, and one that
	// decodes to something other than [0, id] has its own.
	f.ask("erin", `{ node(id: "nonsense") { id } }`).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of 'nonsense'")
	f.ask("erin", `{ node(id: "") { id } }`).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of ''")
	f.ask("erin", `{ node(id: "R_kgIF") { id } }`).wantError(t, "NOT_FOUND", `["node"]`, "Invalid global ID template")
	// Types the twin doesn't have.
	f.ask("erin", `{ node(id: "X_kgAB") { id } }`).wantError(t, "NOT_FOUND", `["node"]`, "Could not resolve to a node with the global id of 'X_kgAB'.")
}

func TestNodes(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	org := f.id(`{ organization(login: "acme") { id } }`, "organization", "id")
	ops := f.id(`{ repository(owner: "acme", name: "ops") { id } }`, "repository", "id")
	api := f.id(`{ repository(owner: "acme", name: "api") { id } }`, "repository", "id")

	// Each id is answered in its place, with an error at its own path.
	r := f.ask("erin", fmt.Sprintf(`{ nodes(ids: [%q, %q, "nonsense", %q, %q]) { __typename id } }`, org, ops, api, org))
	r.wantData(t, fmt.Sprintf(`{"nodes":[{"__typename":"Organization","id":%q},null,null,{"__typename":"Repository","id":%q},{"__typename":"Organization","id":%q}]}`, org, api, org))
	if len(r.Errors) != 2 {
		t.Fatalf("want two errors: %s", r.Raw)
	}
	for i, want := range []struct{ path, message string }{
		{`["nodes",1]`, "Could not resolve to a node with the global id of '" + ops + "'."},
		{`["nodes",2]`, "Could not resolve to a node with the global id of 'nonsense'"},
	} {
		e := r.Errors[i]
		path := fmt.Sprint(e["path"])
		if e["type"] != "NOT_FOUND" || e["message"] != want.message || path != strings.NewReplacer(`[`, `[`, `,`, ` `, `"`, ``).Replace(want.path) {
			t.Errorf("error %d: %v, want %s %s", i, e, want.path, want.message)
		}
		if e["locations"] == nil {
			t.Errorf("error %d has no locations", i)
		}
	}

	f.ask("erin", `{ nodes(ids: []) { id } }`).want(t, `{"nodes":[]}`)
	// The same id twice answers twice.
	f.ask("erin", fmt.Sprintf(`{ nodes(ids: [%q, %q]) { id } }`, org, org)).want(t, fmt.Sprintf(`{"nodes":[{"id":%q},{"id":%q}]}`, org, org))

	// More than 100 is refused before the query runs: no data, not even null
	// (observed 2026-11-29).
	idList := strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%q,", org), 101), ",")
	r = f.ask("erin", fmt.Sprintf(`{ nodes(ids: [%s]) { id } }`, idList))
	if r.Data != nil || strings.Contains(r.Raw, `"data"`) {
		t.Errorf("a response with data: %s", r.Raw)
	}
	r.wantError(t, "ARGUMENT_LIMIT", `["nodes"]`, "You may not provide more than 100 node ids; you provided 101.")
	idList = strings.TrimSuffix(strings.Repeat(fmt.Sprintf("%q,", org), 100), ",")
	if r := f.ask("erin", fmt.Sprintf(`{ nodes(ids: [%s]) { id } }`, idList)); len(r.Errors) != 0 || len(arr(lookup(r.Data, "nodes"))) != 100 {
		t.Errorf("100 ids: %s", r.Raw[:200])
	}
}

// The App's bot is a Bot, found by its own node ID and by none other.
func TestBotNode(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	var idList []string
	for n := int64(1); n <= 80; n++ {
		idList = append(idList, fmt.Sprintf("%q", ids.Node(ids.Bot, n)))
	}
	r := f.ask("erin", fmt.Sprintf(`{ nodes(ids: [%s]) { __typename id ... on Bot { login url resourcePath avatarUrl a64: avatarUrl(size: 64) databaseId createdAt updatedAt } } }`, strings.Join(idList, ",")))
	var bots []map[string]any
	for _, n := range arr(lookup(r.Data, "nodes")) {
		if m := obj(n); m != nil {
			bots = append(bots, m)
		}
	}
	if len(bots) != 1 {
		t.Fatalf("want one bot, found %d: %s", len(bots), r.Raw)
	}
	b := bots[0]
	if b["__typename"] != "Bot" || b["login"] != world.App || b["url"] != "https://github.com/apps/"+world.App ||
		b["resourcePath"] != "/apps/"+world.App || b["createdAt"] != "2025-04-14T09:00:00Z" {
		t.Errorf("bot: %v", b)
	}
	id := fmt.Sprint(b["databaseId"])
	if b["avatarUrl"] != "https://avatars.githubusercontent.com/in/"+id+"?v=4" ||
		b["a64"] != "https://avatars.githubusercontent.com/in/"+id+"?s=64&v=4" {
		t.Errorf("avatars: %v %v", b["avatarUrl"], b["a64"])
	}
}

func TestAvatarSize(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("erin", `{ user(login: "bob") { databaseId avatarUrl a64: avatarUrl(size: 64) } organization(login: "acme") { databaseId avatarUrl(size: 100) } }`)
	bob, org := fmt.Sprint(lookup(r.Data, "user", "databaseId")), fmt.Sprint(lookup(r.Data, "organization", "databaseId"))
	if lookup(r.Data, "user", "avatarUrl") != "https://avatars.githubusercontent.com/u/"+bob+"?v=4" ||
		lookup(r.Data, "user", "a64") != "https://avatars.githubusercontent.com/u/"+bob+"?s=64&v=4" ||
		lookup(r.Data, "organization", "avatarUrl") != "https://avatars.githubusercontent.com/u/"+org+"?s=100&v=4" {
		t.Errorf("avatars: %s", r.Raw)
	}
}

func TestRepositoryFields(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.tell(write.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "empty", Visibility: orgdomain.Private}),
		write.By("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api"}))
	const fields = `name nameWithOwner visibility isPrivate description homepageUrl isFork isArchived isDisabled isEmpty isTemplate
		defaultBranchRef { name } hasIssuesEnabled hasWikiEnabled hasProjectsEnabled hasDiscussionsEnabled hasPullRequestsEnabled
		createdAt updatedAt pushedAt url resourcePath sshUrl viewerPermission viewerCanAdminister owner { __typename login } parent { nameWithOwner }`
	f.ask("owen", `{ repository(owner: "acme", name: "api") { `+fields+` } }`).want(t, `{"repository":{
		"name":"api","nameWithOwner":"acme/api","visibility":"PUBLIC","isPrivate":false,"description":"The public API","homepageUrl":null,
		"isFork":false,"isArchived":false,"isDisabled":false,"isEmpty":false,"isTemplate":false,"defaultBranchRef":{"name":"main"},
		"hasIssuesEnabled":true,"hasWikiEnabled":true,"hasProjectsEnabled":true,"hasDiscussionsEnabled":false,"hasPullRequestsEnabled":true,
		"createdAt":"2025-04-08T09:00:00Z","updatedAt":"2025-06-03T10:31:01Z","pushedAt":"2025-05-19T09:40:01Z",
		"url":"https://github.com/acme/api","resourcePath":"/acme/api","sshUrl":"git@github.com:acme/api.git",
		"viewerPermission":"ADMIN","viewerCanAdminister":true,"owner":{"__typename":"Organization","login":"acme"},"parent":null}}`)
	// A repository with no commit has no default branch ref, and its pushedAt
	// is when GitHub finished creating it (captured 2026-12-02), as is its
	// updatedAt.
	r := f.ask("owen", `{ repository(owner: "acme", name: "empty") { isEmpty defaultBranchRef { name } createdAt updatedAt pushedAt visibility } }`)
	r.want(t, `{"repository":{"isEmpty":true,"defaultBranchRef":null,"createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:02Z","pushedAt":"2026-01-01T00:00:02Z","visibility":"PRIVATE"}}`)
	// A fork's parent is its source, and a user can own it.
	f.ask("erin", `{ repository(owner: "bob", name: "api") { isFork owner { __typename login ... on User { name } } parent { nameWithOwner owner { login } } } }`).
		want(t, `{"repository":{"isFork":true,"owner":{"__typename":"User","login":"bob","name":"Bob Reviewer"},"parent":{"nameWithOwner":"acme/api","owner":{"login":"acme"}}}}`)
	// A fork of a repository the viewer can't read shows no parent (believed).
	f.tell(write.By("bob", orgdomain.RepoForked{Source: "acme/ops", Owner: "bob", Name: "ops"}),
		write.By("bob", orgdomain.RepoVisibilityChanged{Repo: "bob/ops", Visibility: orgdomain.Public}))
	f.ask("erin", `{ repository(owner: "bob", name: "ops") { isFork parent { nameWithOwner } } }`).want(t, `{"repository":{"isFork":true,"parent":null}}`)
	f.ask("owen", `{ repository(owner: "bob", name: "ops") { parent { nameWithOwner } } }`).want(t, `{"repository":{"parent":{"nameWithOwner":"acme/ops"}}}`)
	// Names match case-insensitively.
	f.ask("erin", `{ repository(owner: "ACME", name: "API") { nameWithOwner } }`).want(t, `{"repository":{"nameWithOwner":"acme/api"}}`)
}

// The twin never answers a field it doesn't implement with a value.
func TestFieldsOutsideTheDomainAreNotImplemented(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.ask("owen", `{ repository(owner: "acme", name: "api") { name primaryLanguage { name } discussions(first: 1) { totalCount } } }`)
	if len(r.Errors) != 2 || r.Errors[0]["type"] != "NOT_IMPLEMENTED" || r.Errors[1]["type"] != "NOT_IMPLEMENTED" {
		t.Errorf("%s", r.Raw)
	}
	// interactionAbility isn't modelled: null with an error, never a guess.
	r = f.ask("owen", `{ organization(login: "acme") { login interactionAbility { limit } } }`)
	if len(r.Errors) != 1 || r.Errors[0]["message"] != "not implemented: Organization.interactionAbility" {
		t.Errorf("%s", r.Raw)
	}
}

// isSiteAdmin and archivedAt are served as constants because no cause in the
// model can change them. This test names that limit: when a site-admin cause or
// an organisation-archive cause is added, it fails, and the two functions in
// convert.go must start reading the state instead.
func TestNoSiteAdminOrArchiveCause(t *testing.T) {
	t.Parallel()
	for _, p := range orgdb.Module().Payloads() {
		typ := string(p.WriteType())
		if strings.Contains(typ, "site_admin") || strings.Contains(typ, "org_archived") || strings.Contains(typ, "org_unarchived") {
			t.Errorf("write %q can change isSiteAdmin or archivedAt: make them read the state (convert.go)", typ)
		}
	}
	f := readBase(t)
	r := f.ask("owen", `{ organization(login: "acme") { archivedAt } user(login: "owen") { isSiteAdmin } }`)
	r.want(t, `{"organization":{"archivedAt":null},"user":{"isSiteAdmin":false}}`)
}
