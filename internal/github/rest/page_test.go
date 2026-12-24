package rest

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestPaginationParameters(t *testing.T) {
	x := &exchange{}
	// Observed 2026-11-29 against api.github.com (docs/domain.md "Pagination").
	for _, tc := range []struct {
		perPage, page string
		want          pagination
	}{
		{"", "", pagination{1, 30}},
		{"1", "2", pagination{2, 1}},
		{"100", "1", pagination{1, 100}},
		{"100000", "2", pagination{2, 100}}, // capped
		{"0", "2", pagination{2, 30}},       // not a page size: the default
		{"-1", "2", pagination{2, 30}},
		{"abc", "2", pagination{2, 30}},
		{"1.5", "2", pagination{2, 30}},
		{" 1", "2", pagination{2, 1}}, // "%201" is 1
		{"1", "0", pagination{1, 1}},  // page 0 is page 1
		{"1", "-3", pagination{1, 1}},
		{"1", "2x", pagination{1, 1}}, // not a page number
		{"1", "0002", pagination{2, 1}},
	} {
		got, err := x.paginate(tc.perPage, tc.page)
		if err != nil || got != tc.want {
			t.Errorf("per_page=%q page=%q: %+v, %v; want %+v", tc.perPage, tc.page, got, err, tc.want)
		}
	}
	// Too large for 64 bits is a 422 with GitHub's message and documentation_url.
	x = &exchange{}
	if _, err := x.paginate("1", "99999999999999999999"); err == nil || x.problem.status != http.StatusUnprocessableEntity ||
		x.problem.message != "Pagination exceeds maximum limit of 9223372036854775807" ||
		x.problem.docs != "https://docs.github.com/rest/guides/using-pagination-in-the-rest-api" {
		t.Errorf("huge page: %v %+v", err, x.problem)
	}
	// A page far out is an empty page, not an overflow.
	if a := (pagination{page: 9223372036854775807, perPage: 100}).args(); a.Offset < 1<<30 || a.Size != 100 {
		t.Errorf("args = %+v", a)
	}
	if a := (pagination{page: 3, perPage: 10}).args(); a.Offset != 20 || a.Size != 10 {
		t.Errorf("args = %+v", a)
	}
}

// The Link header's rels, order and URLs, from the cases observed on
// 2026-11-29 on the test org's four repositories (docs/domain.md).
func TestLinkHeader(t *testing.T) {
	const base = "https://api.github.com"
	const path = "/organizations/362307611/repos"
	link := func(query string, p pagination, total int) string {
		return (&exchange{api: base, rawQuery: query}).link(path, p, total)
	}
	u := func(query, rel string) string { return "<" + base + path + "?" + query + `>; rel="` + rel + `"` }
	join := func(parts ...string) string { return strings.Join(parts, ", ") }
	for _, tc := range []struct {
		name, query string
		p           pagination
		total       int
		want        string
	}{
		{"first of two pages", "per_page=2", pagination{1, 2}, 4,
			join(u("per_page=2&page=2", "next"), u("per_page=2&page=2", "last"))},
		{"a middle page: prev, next, last, first", "per_page=1&page=2", pagination{2, 1}, 4,
			join(u("per_page=1&page=1", "prev"), u("per_page=1&page=3", "next"), u("per_page=1&page=4", "last"), u("per_page=1&page=1", "first"))},
		{"the last page has no next or last", "per_page=1&page=4", pagination{4, 1}, 4,
			join(u("per_page=1&page=3", "prev"), u("per_page=1&page=1", "first"))},
		{"beyond the last, prev is the last page", "per_page=1&page=5", pagination{5, 1}, 4,
			join(u("per_page=1&page=4", "prev"), u("per_page=1&page=4", "last"), u("per_page=1&page=1", "first"))},
		{"far beyond", "per_page=1&page=7", pagination{7, 1}, 4,
			join(u("per_page=1&page=4", "prev"), u("per_page=1&page=4", "last"), u("per_page=1&page=1", "first"))},
		{"page 0 is page 1", "per_page=1&page=0", pagination{1, 1}, 4,
			join(u("per_page=1&page=2", "next"), u("per_page=1&page=4", "last"))},
		{"one page, no header", "page=1", pagination{1, 30}, 4, ""},
		{"nothing to list, no header", "per_page=1&page=3", pagination{3, 1}, 0, ""},
		{"the query keeps its order and page is replaced in place", "sort=full_name&page=2&per_page=1", pagination{2, 1}, 4,
			join(u("sort=full_name&page=1&per_page=1", "prev"), u("sort=full_name&page=3&per_page=1", "next"), u("sort=full_name&page=4&per_page=1", "last"), u("sort=full_name&page=1&per_page=1", "first"))},
		{"page is appended, unknown parameters kept", "foo=bar&per_page=1&type=all", pagination{1, 1}, 4,
			join(u("foo=bar&per_page=1&type=all&page=2", "next"), u("foo=bar&per_page=1&type=all&page=4", "last"))},
		{"a repeated parameter keeps its last value", "per_page=1&page=2&per_page=2", pagination{2, 2}, 4,
			join(u("per_page=2&page=1", "prev"), u("per_page=2&page=1", "first"))},
		{"values are re-encoded", "per_page=%201&page=2", pagination{2, 1}, 4,
			join(u("per_page=+1&page=1", "prev"), u("per_page=+1&page=3", "next"), u("per_page=+1&page=4", "last"), u("per_page=+1&page=1", "first"))},
		{"a partial last page", "per_page=3", pagination{1, 3}, 4,
			join(u("per_page=3&page=2", "next"), u("per_page=3&page=2", "last"))},
	} {
		if got := link(tc.query, tc.p, tc.total); got != tc.want {
			t.Errorf("%s:\n got  %s\n want %s", tc.name, got, tc.want)
		}
	}
}

// The path of a Link is not the request's: it names the organisation, the
// repository or the user by ID (observed 2026-11-29).
func TestLinkPaths(t *testing.T) {
	f := readBase(t)
	for _, tc := range []struct{ viewer, path, want string }{
		{owen, "/orgs/acme/members?per_page=1", `<http://twin.test/organizations/14/members?per_page=1&page=2>; rel="next", <http://twin.test/organizations/14/members?per_page=1&page=6>; rel="last"`},
		{owen, "/orgs/ACME/repos?per_page=1", `<http://twin.test/organizations/14/repos?per_page=1&page=2>; rel="next", <http://twin.test/organizations/14/repos?per_page=1&page=3>; rel="last"`},
		{anon, "/orgs/acme/public_members?per_page=1&page=2", `<http://twin.test/organizations/14/public_members?per_page=1&page=1>; rel="prev", <http://twin.test/organizations/14/public_members?per_page=1&page=1>; rel="last", <http://twin.test/organizations/14/public_members?per_page=1&page=1>; rel="first"`},
		{owen, "/repos/acme/api/collaborators?per_page=2", `<http://twin.test/repositories/29/collaborators?per_page=2&page=2>; rel="next", <http://twin.test/repositories/29/collaborators?per_page=2&page=3>; rel="last"`},
		{alice, "/user/repos?per_page=2", `<http://twin.test/user/repos?per_page=2&page=2>; rel="next", <http://twin.test/user/repos?per_page=2&page=2>; rel="last"`},
		{alice, "/user/orgs?per_page=1&page=2", `<http://twin.test/user/orgs?per_page=1&page=1>; rel="prev", <http://twin.test/user/orgs?per_page=1&page=1>; rel="last", <http://twin.test/user/orgs?per_page=1&page=1>; rel="first"`},
		{owen, "/orgs/acme/invitations?per_page=1&page=2", `<http://twin.test/organizations/14/invitations?per_page=1&page=1>; rel="prev", <http://twin.test/organizations/14/invitations?per_page=1&page=1>; rel="last", <http://twin.test/organizations/14/invitations?per_page=1&page=1>; rel="first"`},
		{owen, "/orgs/acme/outside_collaborators?per_page=1&page=3", `<http://twin.test/organizations/14/outside_collaborators?per_page=1&page=1>; rel="prev", <http://twin.test/organizations/14/outside_collaborators?per_page=1&page=1>; rel="last", <http://twin.test/organizations/14/outside_collaborators?per_page=1&page=1>; rel="first"`},
		{owen, "/orgs/acme/members?per_page=1&page=1x&unknown=1", `<http://twin.test/organizations/14/members?per_page=1&page=2&unknown=1>; rel="next", <http://twin.test/organizations/14/members?per_page=1&page=6&unknown=1>; rel="last"`},
		{owen, "/users/frank/repos?per_page=1", ""}, // a single public repository: no Link
	} {
		got := f.get(tc.viewer, tc.path)
		if got.Status != 200 || got.Header.Get("Link") != tc.want {
			t.Errorf("%s: %d\n got  %q\n want %q", tc.path, got.Status, got.Header.Get("Link"), tc.want)
		}
	}
	// A user's repositories: /user/{id}/repos, with the account's ID (observed).
	r := f.get(owen, "/users/frank/repos?per_page=1&page=2")
	want := `<http://twin.test/user/1/repos?per_page=1&page=1>; rel="prev", <http://twin.test/user/1/repos?per_page=1&page=1>; rel="last", <http://twin.test/user/1/repos?per_page=1&page=1>; rel="first"`
	if r.Status != 200 || r.Header.Get("Link") != want {
		t.Errorf("/users/frank/repos: %d %q, want %q", r.Status, r.Header.Get("Link"), want)
	}
}

func TestPagesWalkTheListing(t *testing.T) {
	f := readBase(t)
	var got []string
	for page := 1; page <= 6; page++ {
		r := f.get(owen, "/orgs/acme/members?per_page=1&page="+string(rune('0'+page)))
		got = append(got, logins(t, r, "login")...)
	}
	if want := []string{"owen", "alice", "bob", "dana", "mia", "tom"}; !slices.Equal(got, want) {
		t.Errorf("walked %v, want %v", got, want)
	}
	if got := logins(t, f.get(owen, "/orgs/acme/members?per_page=1&page=7"), "login"); len(got) != 0 {
		t.Errorf("beyond the end: %v", got)
	}
	if r := f.get(owen, "/orgs/acme/members?per_page=1&page=99999999999999999999"); r.Status != 422 {
		t.Errorf("a huge page: %d", r.Status)
	}
}

// A consumer follows rel="next" verbatim (octokit does), so every URL a Link
// header gives must answer, with the page the named route gives, and only to
// a viewer who could ask for the named route. Found by the agreement tests
// (card 012): the twin wrote GitHub's by-ID URLs and then 404ed them.
func TestLinkTargetsAnswer(t *testing.T) {
	f := readBase(t)
	for _, tc := range []struct{ viewer, named, byID string }{
		{owen, "/orgs/acme/members?per_page=1&page=2", "/organizations/14/members?per_page=1&page=2"},
		{owen, "/orgs/acme/repos?per_page=1&page=2", "/organizations/14/repos?per_page=1&page=2"},
		{owen, "/repos/acme/api/collaborators?per_page=2&page=2", "/repositories/29/collaborators?per_page=2&page=2"},
		{owen, "/users/frank/repos?per_page=1&page=2", "/user/1/repos?per_page=1&page=2"},
		{owen, "/orgs/acme/outside_collaborators?per_page=1", "/organizations/14/outside_collaborators?per_page=1"},
		{owen, "/users/frank/starred?per_page=1", "/user/1/starred?per_page=1"},
		{owen, "/users/frank/subscriptions?per_page=1", "/user/1/subscriptions?per_page=1"},
		{owen, "/repos/acme/api/stargazers?per_page=1&page=2", "/repositories/29/stargazers?per_page=1&page=2"},
	} {
		want, got := f.get(tc.viewer, tc.named), f.get(tc.viewer, tc.byID)
		if got.Status != want.Status || got.Raw != want.Raw {
			t.Errorf("%s: %d %.80s\n want what %s gives: %d %.80s", tc.byID, got.Status, got.Raw, tc.named, want.Status, want.Raw)
		}
	}
	// What the viewer can't see isn't revealed by its ID: a private repository
	// and an unknown one are the same 404, and a bad credential is a 401 first.
	hidden, missing := f.get(anon, "/repositories/33/collaborators"), f.get(anon, "/repositories/9999/collaborators")
	if hidden.Status != 404 || missing.Status != 404 || hidden.Raw != missing.Raw {
		t.Errorf("a hidden repository by ID: %d %s, a missing one: %d %s", hidden.Status, hidden.Raw, missing.Status, missing.Raw)
	}
	if r := f.get("nobody-such", "/organizations/14/members"); r.Status != 401 {
		t.Errorf("a bad credential on a by-ID path: %d", r.Status)
	}
}
