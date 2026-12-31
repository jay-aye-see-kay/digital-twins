package graphql

import (
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// These tests pin how connections behave, from what GitHub was observed to do
// on 2026-11-29 (docs/domain.md "Pagination", "observed, not yet a
// recording"): argument errors, the page-info flags, cursors, and what a
// consumer paging while the world changes sees.

func TestConnectionArgumentErrors(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	const repos = `{ organization(login: "acme") { repositories(%s) { totalCount nodes { name } } } }`
	for _, tc := range []struct {
		name, query, nullAt, typ, path, message string
	}{
		{"first over the cap", fmt.Sprintf(repos, "first: 101"), "organization", "EXCESSIVE_PAGINATION", `["organization","repositories"]`,
			"Requesting 101 records on the `repositories` connection exceeds the `first` limit of 100 records."},
		{"last over the cap", fmt.Sprintf(repos, "last: 101"), "organization", "EXCESSIVE_PAGINATION", `["organization","repositories"]`,
			"Requesting 101 records on the `repositories` connection exceeds the `last` limit of 100 records."},
		{"first below zero", fmt.Sprintf(repos, "first: -1"), "organization", "INVALID_PAGINATION", `["organization","repositories"]`,
			"`first` on the `repositories` connection cannot be less than zero."},
		{"last below zero", fmt.Sprintf(repos, "last: -1"), "organization", "INVALID_PAGINATION", `["organization","repositories"]`,
			"`last` on the `repositories` connection cannot be less than zero."},
		{"first and last", fmt.Sprintf(repos, "first: 1, last: 1"), "organization", "", `["organization","repositories"]`,
			"Passing both `first` and `last` to paginate the `repositories` connection is not supported."},
		{"no page size", `{ organization(login: "acme") { repositories { nodes { name } } } }`, "organization", "MISSING_PAGINATION_BOUNDARIES", `["organization","repositories"]`,
			"You must provide a `first` or `last` value to properly paginate the `repositories` connection."},
		{"no page size, page info", `{ organization(login: "acme") { repositories { pageInfo { hasNextPage } } } }`, "organization", "MISSING_PAGINATION_BOUNDARIES", `["organization","repositories"]`,
			"You must provide a `first` or `last` value to properly paginate the `repositories` connection."},
		{"garbage cursor", fmt.Sprintf(repos, `first: 1, after: "garbage"`), "organization", "INVALID_CURSOR_ARGUMENTS", `["organization","repositories"]`,
			"`garbage` does not appear to be a valid cursor."},
		{"cursor of another shape", fmt.Sprintf(repos, `first: 1, orderBy: {field: CREATED_AT, direction: ASC}, after: "`+idCursor(5)+`"`), "organization", "INVALID_CURSOR_ARGUMENTS", `["organization","repositories"]`,
			"The cursor does not appear to be a valid cursor."},
		{"privacy and visibility", fmt.Sprintf(repos, "first: 1, privacy: PUBLIC, visibility: PRIVATE"), "organization", "ARGUMENT_ERROR", `["organization","repositories"]`,
			"Privacy and visibility cannot both be specified"},
		// Some connections name themselves in the "excessive" error.
		{"members over the cap", `{ organization(login: "acme") { membersWithRole(first: 101) { totalCount } } }`, "organization", "EXCESSIVE_PAGINATION", `["organization","membersWithRole"]`,
			"Requesting 101 records on the `membersWithRole` connection exceeds the `first` limit of 100 records."},
		{"user repositories over the cap", `{ user(login: "alice") { repositories(first: 101) { totalCount } } }`, "user", "EXCESSIVE_PAGINATION", `["user","repositories"]`,
			"Requesting 101 records on the `repositories` connection exceeds the `first` limit of 100 records."},
		{"user organizations over the cap", `{ user(login: "alice") { organizations(first: 101) { totalCount } } }`, "user", "EXCESSIVE_PAGINATION", `["user","organizations"]`,
			"Requesting 101 records on the `organizations` connection exceeds the `first` limit of 100 records."},
		{"members, no page size", `{ organization(login: "acme") { membersWithRole { nodes { login } } } }`, "organization", "MISSING_PAGINATION_BOUNDARIES", `["organization","membersWithRole"]`,
			"You must provide a `first` or `last` value to properly paginate the `membersWithRole` connection."},
		// Not implemented, named by the argument: never ignored.
		{"isLocked", fmt.Sprintf(repos, "first: 1, isLocked: true"), "organization", "NOT_IMPLEMENTED", `["organization","repositories"]`,
			"not implemented: Organization.repositories(isLocked)"},
	} {
		r := f.ask("owen", tc.query)
		r.wantData(t, fmt.Sprintf(`{%q:null}`, tc.nullAt)) // the connection is non-null, so its parent goes
		r.wantError(t, tc.typ, tc.path, tc.message)
		if t.Failed() {
			t.Logf("case %q", tc.name)
		}
	}
	// collaborators is nullable, so the repository survives its error.
	r := f.ask("owen", `{ repository(owner: "acme", name: "api") { name collaborators(first: 101) { totalCount } } }`)
	r.wantData(t, `{"repository":{"name":"api","collaborators":null}}`)
	r.wantError(t, "EXCESSIVE_PAGINATION", `["repository","collaborators"]`, "Requesting 101 records on the connection exceeds the `first` limit of 100 records.")
	// With no page selected a cursor is ignored, even a broken one (recorded:
	// reads 046, found by the fidelity replay).
	f.ask("owen", `{ organization(login: "acme") { repositories(first: 1, after: "not-a-cursor") { totalCount } } }`).
		want(t, `{"organization":{"repositories":{"totalCount":3}}}`)
	// The cap is on the argument, not on the data: 100 is allowed.
	f.ask("owen", fmt.Sprintf(repos, "first: 100")).want(t, `{"organization":{"repositories":{"totalCount":3,"nodes":[{"name":"api"},{"name":"ops"},{"name":"billing"}]}}}`)
}

func TestPageNeededOnlyForNodes(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// totalCount alone needs no page size (observed 2026-11-29)...
	f.ask("owen", `{ organization(login: "acme") { repositories { totalCount } membersWithRole { totalCount } } }`).
		want(t, `{"organization":{"repositories":{"totalCount":3},"membersWithRole":{"totalCount":6}}}`)
	f.ask("owen", `{ repository(owner: "acme", name: "api") { collaborators { totalCount } } }`).
		want(t, `{"repository":{"collaborators":{"totalCount":6}}}`)
	// ...null and empty cursors mean none, and null `first` is absent.
	f.ask("owen", `{ organization(login: "acme") { repositories(first: null, last: 1, after: "", before: null) { nodes { name } } } }`).
		want(t, `{"organization":{"repositories":{"nodes":[{"name":"billing"}]}}}`)
}

// TestACountReadsNoPage: a query of totalCount alone asks as much for a page of 1 as for one of
// 100, and a timeline's counts of its page are those that they are beside its nodes.
func TestACountReadsNoPage(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	ask := func(field string) (answer reply, queries int) {
		watch := func(told func(string, []any)) {
			if err := f.tw.Ask(t.Context(), func(db statedb.DB) error { statedb.Watch(db, told); return nil }); err != nil {
				t.Fatal(err)
			}
		}
		watch(func(string, []any) { queries++ })
		defer watch(nil)
		answer = f.ask(world.Alice, `{ repository(owner: "acme", name: "api") { pullRequest(number: 1) { `+field+` } } }`)
		return answer, queries
	}
	for _, conn := range []string{"timelineItems", "comments", "reviews", "reviewThreads", "commits", "files"} {
		one, asked := ask(conn + "(first: 1) { totalCount }")
		all, more := ask(conn + "(first: 100) { totalCount }")
		if one.Raw != all.Raw || asked != more {
			t.Errorf("%s: %s by %d queries, and of 100 %s by %d", conn, one.Raw, asked, all.Raw, more)
		}
		whole, most := ask(conn + "(first: 100) { totalCount nodes { __typename } }")
		if num(lookup(whole.Data, "repository", "pullRequest", conn, "totalCount")) != num(lookup(all.Data, "repository", "pullRequest", conn, "totalCount")) || most < more {
			t.Errorf("%s: with its nodes %s", conn, whole.Raw)
		}
	}
	const counts = "filteredCount pageCount"
	alone, _ := ask("timelineItems(first: 3, skip: 1) { " + counts + " }")
	beside, _ := ask("timelineItems(first: 3, skip: 1) { " + counts + " nodes { __typename } }")
	for c := range strings.FieldsSeq(counts) {
		got, want := lookup(alone.Data, "repository", "pullRequest", "timelineItems", c), lookup(beside.Data, "repository", "pullRequest", "timelineItems", c)
		if num(got) != num(want) || num(want) < 3 {
			t.Errorf("%s alone is %v, and beside the nodes %v", c, got, want)
		}
	}
}

func TestZeroSizedPages(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	// Observed 2026-11-29: no edges, null cursors, and the flag that says
	// there would have been some.
	f.ask("owen", `{ organization(login: "acme") { repositories(first: 0) { totalCount pageInfo { hasNextPage hasPreviousPage startCursor endCursor } edges { cursor } nodes { name } } } }`).
		want(t, `{"organization":{"repositories":{"totalCount":3,"pageInfo":{"hasNextPage":true,"hasPreviousPage":false,"startCursor":null,"endCursor":null},"edges":[],"nodes":[]}}}`)
	f.ask("owen", `{ organization(login: "acme") { repositories(last: 0) { pageInfo { hasNextPage hasPreviousPage } } } }`).
		want(t, `{"organization":{"repositories":{"pageInfo":{"hasNextPage":false,"hasPreviousPage":true}}}}`)
}

func TestPageInfoFlags(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	all := f.ask("owen", `{ organization(login: "acme") { repositories(first: 100) { edges { cursor } } } }`)
	edges := arr(lookup(all.Data, "organization", "repositories", "edges"))
	c := make([]string, 0, len(edges))
	for _, e := range edges {
		c = append(c, str(lookup(e, "cursor")))
	}
	for _, tc := range []struct {
		args       string
		names      []string
		next, prev bool
	}{
		{`first: 2`, []string{"api", "ops"}, true, false},
		{`first: 3`, []string{"api", "ops", "billing"}, false, false},
		{`last: 2`, []string{"ops", "billing"}, false, true},
		{fmt.Sprintf(`first: 2, after: %q`, c[0]), []string{"ops", "billing"}, false, true}, // after sets hasPreviousPage
		{fmt.Sprintf(`first: 1, after: %q`, c[0]), []string{"ops"}, true, true},
		{fmt.Sprintf(`first: 2, before: %q`, c[2]), []string{"api", "ops"}, false, false},
		{fmt.Sprintf(`last: 2, before: %q`, c[2]), []string{"api", "ops"}, true, false}, // before sets hasNextPage
		{fmt.Sprintf(`last: 1, before: %q`, c[2]), []string{"ops"}, true, true},
		{fmt.Sprintf(`first: 5, after: %q, before: %q`, c[0], c[2]), []string{"ops"}, false, false}, // both: neither
	} {
		r := f.ask("owen", fmt.Sprintf(`{ organization(login: "acme") { repositories(%s) { nodes { name } pageInfo { hasNextPage hasPreviousPage } } } }`, tc.args))
		nodes := arr(lookup(r.Data, "organization", "repositories", "nodes"))
		got := make([]string, 0, len(nodes))
		for _, n := range nodes {
			got = append(got, str(lookup(n, "name")))
		}
		pi := obj(lookup(r.Data, "organization", "repositories", "pageInfo"))
		if !slices.Equal(got, tc.names) || pi["hasNextPage"] != tc.next || pi["hasPreviousPage"] != tc.prev {
			t.Errorf("(%s): %v %v; want %v next %v prev %v", strings.ReplaceAll(tc.args, `"`, ""), got, pi, tc.names, tc.next, tc.prev)
		}
	}
}

// Cursors are GitHub's: "cursor:v2:" and a MessagePack array, [id] for the
// default order and [key, id] for an ordering with a key (observed
// 2026-11-29 on repositories, members and collaborators).
func TestCursorsAreGitHubsFormat(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	decode := func(c string) string {
		raw, err := base64.URLEncoding.DecodeString(c)
		if err != nil {
			t.Fatalf("cursor %q: %v", c, err)
		}
		return string(raw)
	}
	get := func(viewer, query string, path ...any) string {
		r := f.ask(viewer, query)
		if len(r.Errors) != 0 {
			t.Fatal(r.Raw)
		}
		return str(lookup(r.Data, path...))
	}
	apiID := num(lookup(f.ask("owen", `{ repository(owner: "acme", name: "api") { databaseId } }`).Data, "repository", "databaseId"))
	byID := get("owen", `{ organization(login: "acme") { repositories(first: 1) { edges { cursor } } } }`, "organization", "repositories", "edges", 0, "cursor")
	if got, want := decode(byID), "cursor:v2:\x91"+string(rune(apiID)); got != want {
		t.Errorf("default order: %q, want %q", got, want)
	}
	created := get("owen", `{ organization(login: "acme") { repositories(first: 1, orderBy: {field: CREATED_AT, direction: DESC}) { edges { cursor } } } }`, "organization", "repositories", "edges", 0, "cursor")
	if got := decode(created); !strings.HasPrefix(got, "cursor:v2:\x92\xb42025-04-08T09:00:") {
		t.Errorf("created: %q", got)
	}
	named := get("owen", `{ organization(login: "acme") { repositories(first: 1, orderBy: {field: NAME, direction: ASC}) { edges { cursor } } } }`, "organization", "repositories", "edges", 0, "cursor")
	if got := decode(named); !strings.HasPrefix(got, "cursor:v2:\x92\xa3api") { // fixstr of length 3
		t.Errorf("name: %q", got)
	}
	member := get("owen", `{ organization(login: "acme") { membersWithRole(first: 1) { edges { cursor } } } }`, "organization", "membersWithRole", "edges", 0, "cursor")
	if got := decode(member); !strings.HasPrefix(got, "cursor:v2:\x91") || len(got) != len("cursor:v2:\x91\x03") {
		t.Errorf("member: %q", got)
	}
	// Each cursor resumes its own ordering.
	for o, rest := range map[string]string{
		"CREATED_AT": `[{"name":"ops"},{"name":"billing"}]`, "UPDATED_AT": `[{"name":"api"},{"name":"billing"}]`, // after ops, its watch the base world's earliest
		"PUSHED_AT": `[{"name":"billing"},{"name":"ops"}]`, // by when each was last pushed to: api, billing, ops "NAME": `[{"name":"billing"},{"name":"ops"}]`,
	} {
		r := f.ask("owen", fmt.Sprintf(`{ organization(login: "acme") { repositories(first: 1, orderBy: {field: %s, direction: ASC}) { edges { cursor } } } }`, o))
		c := str(lookup(r.Data, "organization", "repositories", "edges", 0, "cursor"))
		f.ask("owen", fmt.Sprintf(`{ organization(login: "acme") { repositories(first: 5, orderBy: {field: %s, direction: ASC}, after: %q) { totalCount nodes { name } } } }`, o, c)).
			want(t, `{"organization":{"repositories":{"totalCount":3,"nodes":`+rest+`}}}`)
	}
}

func TestOrderBy(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.tell(write.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/api", Description: new("touched")}))
	for _, tc := range []struct {
		orderBy string
		want    []string
	}{
		{``, []string{"api", "ops", "billing"}},
		{`orderBy: {field: CREATED_AT, direction: ASC}`, []string{"api", "ops", "billing"}},
		{`orderBy: {field: CREATED_AT, direction: DESC}`, []string{"billing", "ops", "api"}},
		{`orderBy: {field: NAME, direction: ASC}`, []string{"api", "billing", "ops"}},
		{`orderBy: {field: NAME, direction: DESC}`, []string{"ops", "billing", "api"}},
		{`orderBy: {field: UPDATED_AT, direction: DESC}`, []string{"api", "billing", "ops"}}, // api was touched last
		{`orderBy: {field: UPDATED_AT, direction: ASC}`, []string{"ops", "billing", "api"}},
		{`orderBy: null`, []string{"api", "ops", "billing"}},
	} {
		q := fmt.Sprintf(`{ organization(login: "acme") { repositories(first: 10, %s) { nodes { name } } } }`, tc.orderBy)
		if got := f.list("owen", q, "name", "organization", "repositories", "nodes"); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.orderBy, got, tc.want)
		}
	}
}

func TestRepositoryFilters(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.tell(write.By("owen", orgdomain.RepoArchived{Repo: "acme/ops"}),
		write.By("bob", orgdomain.RepoForked{Source: "acme/api", Owner: "bob", Name: "api-fork"}))
	for _, tc := range []struct {
		owner, args string
		want        []string
	}{
		{"organization", `privacy: PUBLIC`, []string{"api"}},
		{"organization", `privacy: PRIVATE`, []string{"ops", "billing"}},
		{"organization", `visibility: PRIVATE`, []string{"ops", "billing"}},
		{"organization", `visibility: INTERNAL`, nil},
		{"organization", `isArchived: true`, []string{"ops"}},
		{"organization", `isArchived: false`, []string{"api", "billing"}},
		{"organization", `isFork: true`, nil},
		{"organization", `hasIssuesEnabled: true`, []string{"api", "ops", "billing"}},
		{"organization", `hasIssuesEnabled: false`, nil},
		// Affiliations make no difference on an organisation (observed 2026-11-29).
		{"organization", `ownerAffiliations: [OWNER]`, []string{"api", "ops", "billing"}},
		{"organization", `affiliations: [COLLABORATOR]`, []string{"api", "ops", "billing"}},
	} {
		q := fmt.Sprintf(`{ organization(login: "acme") { repositories(first: 10, %s) { totalCount nodes { name } } } }`, tc.args)
		got := f.list("owen", q, "name", tc.owner, "repositories", "nodes")
		if !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s: %v, want %v", tc.args, got, tc.want)
		}
	}
	f.ask("owen", `{ user(login: "bob") { repositories(first: 10, isFork: true) { nodes { nameWithOwner parent { nameWithOwner } } } } }`).
		want(t, `{"user":{"repositories":{"nodes":[{"nameWithOwner":"bob/api-fork","parent":{"nameWithOwner":"acme/api"}}]}}}`)
}

// ---- A user's repositories, and their affiliations ----

// Observed 2026-11-29 against ghtwin-lab (docs/domain.md): a user's
// repositories are those they own and those they hold a direct grant on, among
// the ones the viewer can see; the viewer's own affiliation is a second filter,
// whose default shows public repositories and those the viewer owns or has a
// grant on.
func TestUserRepositoriesAffiliations(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	repos := func(viewer, user, args string) []string {
		q := fmt.Sprintf(`{ user(login: %q) { repositories(first: 100%s) { nodes { nameWithOwner } } } }`, user, args)
		return f.list(viewer, q, "nameWithOwner", "user", "repositories", "nodes")
	}
	for _, tc := range []struct {
		name, viewer, user, args string
		want                     []string
	}{
		// alice has direct grants on acme/api, acme/ops and frank/notes.
		{"own list, default", "alice", "alice", ``, []string{"frank/notes", "acme/api", "acme/ops"}},
		{"own list, owner only", "alice", "alice", `, ownerAffiliations: [OWNER]`, nil},
		{"own list, collaborator", "alice", "alice", `, ownerAffiliations: [COLLABORATOR]`, []string{"frank/notes", "acme/api", "acme/ops"}},
		// A member's base permission is no grant, but the organisation's
		// repositories are the member's through it: with the viewer's own
		// organisation affiliation they all show.
		{"own list, organisation member", "alice", "alice", `, ownerAffiliations: [ORGANIZATION_MEMBER], affiliations: [ORGANIZATION_MEMBER]`, []string{"acme/api", "acme/ops", "acme/billing"}},
		{"own list, organisation member, default viewer", "alice", "alice", `, ownerAffiliations: [ORGANIZATION_MEMBER]`, []string{"acme/api", "acme/ops"}},
		{"frank's own", "frank", "frank", ``, []string{"frank/dotfiles", "frank/notes"}},
		{"frank's, seen by alice", "alice", "frank", ``, []string{"frank/dotfiles", "frank/notes"}},
		{"frank's, seen by erin", "erin", "frank", ``, []string{"frank/dotfiles"}},
		// Another viewer sees only what they can read, and by default only the
		// public ones or those they have a grant on.
		{"alice's, seen by erin", "erin", "alice", ``, []string{"acme/api"}},
		{"alice's, seen by owen", "owen", "alice", ``, []string{"acme/api"}},
		{"alice's, seen by owen, as an organisation member", "owen", "alice", `, affiliations: [ORGANIZATION_MEMBER]`, []string{"acme/api", "acme/ops"}},
		{"alice's, seen by bob", "bob", "alice", ``, []string{"acme/api", "acme/ops"}},
		{"alice's, seen by erin, with a grant", "erin", "alice", `, affiliations: [COLLABORATOR]`, nil},
		{"alice's, seen by dave", "dave", "alice", ``, []string{"acme/api"}},
		{"dave's", "dave", "dave", ``, []string{"acme/billing"}},
		{"dave's, seen by erin", "erin", "dave", ``, nil},
		// Organisation membership counts only where the viewer may see it.
		{"bob's organisation repositories, seen by erin", "erin", "bob", `, ownerAffiliations: [ORGANIZATION_MEMBER]`, nil},
		{"alice's, seen by erin: public membership", "erin", "alice", `, ownerAffiliations: [ORGANIZATION_MEMBER]`, []string{"acme/api"}},
	} {
		if got := repos(tc.viewer, tc.user, tc.args); !slices.Equal(got, tc.want) && (len(got) != 0 || len(tc.want) != 0) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// viewer.repositories is the same list for the viewer themself.
	got := f.list("alice", `{ viewer { repositories(first: 100) { nodes { nameWithOwner } } } }`, "nameWithOwner", "viewer", "repositories", "nodes")
	if want := []string{"frank/notes", "acme/api", "acme/ops"}; !slices.Equal(got, want) {
		t.Errorf("viewer.repositories: %v, want %v", got, want)
	}
	// repositoryOwner is the same list for a user, and an organisation's for an organisation.
	got = f.list("erin", `{ repositoryOwner(login: "frank") { repositories(first: 100) { nodes { nameWithOwner } } } }`, "nameWithOwner", "repositoryOwner", "repositories", "nodes")
	if want := []string{"frank/dotfiles"}; !slices.Equal(got, want) {
		t.Errorf("repositoryOwner(frank): %v, want %v", got, want)
	}
	got = f.list("erin", `{ repositoryOwner(login: "acme") { repositories(first: 100) { nodes { nameWithOwner } } } }`, "nameWithOwner", "repositoryOwner", "repositories", "nodes")
	if want := []string{"acme/api"}; !slices.Equal(got, want) {
		t.Errorf("repositoryOwner(acme): %v, want %v", got, want)
	}
}

// ---- Paging while the world changes ----

// pager reads one page at a time and hands back the cursor, so a test can
// append writes between pages.
type pager struct {
	t       *testing.T
	f       *fixture
	viewer  string
	field   string // the connection, as a query fragment with %s for the page arguments
	path    []any
	key     string
	size    int
	cursor  string
	hasNext bool
	total   float64
}

func (p *pager) next() []string {
	p.t.Helper()
	args := fmt.Sprintf("first: %d", p.size)
	if p.cursor != "" {
		args += fmt.Sprintf(", after: %q", p.cursor)
	}
	r := p.f.ask(p.viewer, fmt.Sprintf(p.field, args))
	if len(r.Errors) != 0 {
		p.t.Fatal(r.Raw)
	}
	conn := lookup(r.Data, p.path...)
	pi := obj(lookup(conn, "pageInfo"))
	p.hasNext, p.total = flag(pi["hasNextPage"]), num(lookup(conn, "totalCount"))
	if c := str(pi["endCursor"]); c != "" {
		p.cursor = c
	}
	nodes := arr(lookup(conn, "nodes"))
	out := make([]string, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, keyString(lookup(n, p.key)))
	}
	return out
}

const acmeRepos = `{ organization(login: "acme") { repositories(%s, orderBy: {field: CREATED_AT, direction: ASC}) { totalCount nodes { name } pageInfo { hasNextPage endCursor } } } }`

func newRepoPager(t *testing.T, f *fixture, viewer, order string) *pager {
	t.Helper()
	return &pager{t: t, f: f, viewer: viewer, size: 1, key: "name", path: []any{"organization", "repositories"},
		field: strings.Replace(acmeRepos, "orderBy: {field: CREATED_AT, direction: ASC}", order, 1)}
}

func TestPagingWhileARepositoryIsCreated(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	p := newRepoPager(t, f, "owen", `orderBy: {field: CREATED_AT, direction: ASC}`)
	if got := p.next(); !slices.Equal(got, []string{"api"}) || !p.hasNext || p.total != 3 {
		t.Fatalf("page 1: %v next %v total %v", got, p.hasNext, p.total)
	}
	f.tell(write.By("owen", orgdomain.RepoCreated{Owner: "acme", Name: "web", Visibility: orgdomain.Public}))
	var rest []string
	for p.hasNext {
		rest = append(rest, p.next()...)
	}
	// Nothing read twice or skipped: the new repository is simply last, and
	// the total moved with the world.
	if want := []string{"ops", "billing", "web"}; !slices.Equal(rest, want) || p.total != 4 {
		t.Errorf("the rest: %v total %v, want %v and 4", rest, p.total, want)
	}
}

// Ordered by update time, a repository changed after it was read moves to the
// end and is read again, and one changed before it was read is read once: the
// duplicates and gaps a keyset cursor implies (docs/domain.md "Pagination").
func TestPagingWhileARepositoryIsUpdated(t *testing.T) {
	t.Parallel()
	touch := func(repo string) write.Draft {
		return write.By("owen", orgdomain.RepoSettingsChanged{Repo: "acme/" + repo, Description: new("touched")})
	}
	run := func(t *testing.T, touched string) []string {
		t.Helper()
		f := newBase(t)
		p := newRepoPager(t, f, "owen", `orderBy: {field: UPDATED_AT, direction: ASC}`)
		p.size = 2
		got := p.next()
		// The base world's watches bump last: alice's of ops, bob's of api,
		// dave's of billing.
		if !slices.Equal(got, []string{"ops", "api"}) {
			t.Fatalf("page 1: %v", got)
		}
		f.tell(touch(touched))
		for p.hasNext {
			got = append(got, p.next()...)
		}
		return got
	}
	// billing was not read yet: it moves to the end, and is read once.
	if got := run(t, "billing"); !slices.Equal(got, []string{"ops", "api", "billing"}) {
		t.Errorf("an unread repository touched: %v", got)
	}
	// ops was already read: it comes round again.
	if got := run(t, "ops"); !slices.Equal(got, []string{"ops", "api", "billing", "ops"}) {
		t.Errorf("a read repository touched: %v", got)
	}
}

func TestPagingWhileAMemberJoins(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	p := &pager{t: t, f: f, viewer: "owen", size: 2, key: "login", path: []any{"organization", "membersWithRole"},
		field: `{ organization(login: "acme") { membersWithRole(%s) { totalCount nodes { login } pageInfo { hasNextPage endCursor } } } }`}
	if got := p.next(); !slices.Equal(got, []string{"owen", "alice"}) || !p.hasNext {
		t.Fatalf("page 1: %v", got)
	}
	// carol accepts: her user ID is between dana's and mia's, so she comes
	// after dana, on a page not yet read.
	f.tell(write.By("carol", orgdomain.InvitationAccepted{Org: "acme", Invitee: "carol"}))
	var rest []string
	for p.hasNext {
		rest = append(rest, p.next()...)
	}
	if want := []string{"bob", "dana", "carol", "mia", "tom"}; !slices.Equal(rest, want) || p.total != 7 {
		t.Errorf("the rest: %v total %v, want %v and 7", rest, p.total, want)
	}
}

func TestPagingWhileAViewerLosesAccess(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	// dave reads acme's repositories (api and billing), one at a time. His grant
	// goes after the first page: billing is no longer his to read.
	p := newRepoPager(t, f, "dave", `orderBy: {field: CREATED_AT, direction: ASC}`)
	if got := p.next(); !slices.Equal(got, []string{"api"}) || !p.hasNext {
		t.Fatalf("page 1: %v", got)
	}
	f.tell(write.By("owen", orgdomain.CollaboratorRemoved{Repo: "acme/billing", User: "dave"}))
	if got := p.next(); len(got) != 0 || p.hasNext || p.total != 1 {
		t.Errorf("page 2: %v next %v total %v; want nothing left", got, p.hasNext, p.total)
	}
}
