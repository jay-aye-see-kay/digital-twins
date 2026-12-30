package rest

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// searchNames is a search's item names: full_name for repositories, login
// for users.
func searchNames(t *testing.T, r reply, key string) []string {
	t.Helper()
	if r.Status != 200 {
		t.Fatalf("status %d: %s", r.Status, r.Raw)
	}
	items := subs(t, r.object(t), "items")
	out := make([]string, 0, len(items))
	for _, it := range items {
		m, _ := it.(map[string]any)
		out = append(out, str(t, m, key))
	}
	return out
}

func searchRepos(t *testing.T, f *fixture, v, q string, extra ...string) []string {
	t.Helper()
	path := "/search/repositories?q=" + url.QueryEscape(q)
	if len(extra) > 0 {
		path += "&" + strings.Join(extra, "&")
	}
	return searchNames(t, f.get(v, path), "full_name")
}

func searchUsers(t *testing.T, f *fixture, v, q string, extra ...string) []string {
	t.Helper()
	path := "/search/users?q=" + url.QueryEscape(q)
	if len(extra) > 0 {
		path += "&" + strings.Join(extra, "&")
	}
	return searchNames(t, f.get(v, path), "login")
}

func TestSearchReposVisibility(t *testing.T) { // GET /search/repositories
	f := readBase(t)
	// A private repository only to whoever can read it (captured:
	// org-users, anonymous found the lab's two public repositories, every
	// member all four), by ID in best match.
	for v, want := range map[string][]string{
		anon:   {"acme/api"},
		erin:   {"acme/api"},
		dave:   {"acme/api", "acme/billing"},
		alice:  {"acme/api", "acme/ops", "acme/billing"},
		owen:   {"acme/api", "acme/ops", "acme/billing"},
		appBot: {"acme/api", "acme/ops", "acme/billing"},
	} {
		if got := searchRepos(t, f, v, "org:acme"); !slices.Equal(got, want) {
			t.Errorf("%q org:acme: %v, want %v", v, got, want)
		}
	}
	if got := searchRepos(t, f, alice, "user:frank"); !slices.Equal(got, []string{"frank/dotfiles", "frank/notes"}) {
		t.Errorf("alice user:frank: %v", got)
	}
	if got := searchRepos(t, f, erin, "user:frank"); !slices.Equal(got, []string{"frank/dotfiles"}) {
		t.Errorf("erin user:frank: %v", got)
	}
	// Several scopes widen the search.
	if got := searchRepos(t, f, anon, "org:acme user:frank"); !slices.Equal(got, []string{"frank/dotfiles", "acme/api"}) {
		t.Errorf("org:acme user:frank: %v", got)
	}
	if got := searchRepos(t, f, alice, "repo:frank/notes"); !slices.Equal(got, []string{"frank/notes"}) {
		t.Errorf("repo:frank/notes: %v", got)
	}
	// A scope the viewer can't see is GitHub's 422, as one that doesn't exist.
	for _, q := range []string{"repo:frank/notes", "org:nobody", "user:nobody"} {
		r := f.get(erin, "/search/repositories?q="+url.QueryEscape(q))
		if r.Status != 422 || !strings.Contains(r.Raw, msgCannotSearch) {
			t.Errorf("erin %s: %d %s", q, r.Status, r.Raw)
		}
	}
}

func TestSearchReposBody(t *testing.T) {
	f := readBase(t)
	r := f.get(alice, "/search/repositories?q=org:acme")
	// total_count, incomplete_results and items in GitHub's order, and the
	// score as GitHub writes it (captured: org-users).
	if !strings.HasPrefix(r.Raw, `{"total_count":3,"incomplete_results":false,"items":[{"id":`) || !strings.Contains(r.Raw, `"score":1.0}`) {
		t.Errorf("body: %.200s", r.Raw)
	}
	// Each item is the organisation list's repository, with the score.
	list := f.get(alice, "/orgs/acme/repos").list(t)
	items := subs(t, r.object(t), "items")
	for i, it := range items {
		m, _ := it.(map[string]any)
		if m["score"] != 1.0 {
			t.Errorf("score: %v", m["score"])
		}
		delete(m, "score")
		for k := range list[i] {
			if _, ok := m[k]; !ok && k != "role_name" && k != "custom_properties" && k != "security_and_analysis" {
				t.Errorf("%s: no %s", m["full_name"], k)
			}
		}
	}
	// Not cached, and spent from the search budget (captured).
	if r.Header.Get("Cache-Control") != "no-cache" || r.Header.Get("ETag") != "" || r.Header.Get("X-Ratelimit-Resource") != "search" {
		t.Errorf("headers: %v", r.Header)
	}
	if got := f.get(anon, "/search/repositories?q=org:acme").Header.Get("Vary"); got != varyAnonymous {
		t.Errorf("anonymous Vary: %q", got)
	}
	// No permissions for an anonymous caller (captured).
	if m, _ := subs(t, f.get(anon, "/search/repositories?q=org:acme").object(t), "items")[0].(map[string]any); m["permissions"] != nil {
		t.Errorf("anonymous permissions: %v", m["permissions"])
	}
}

func TestSearchReposQualifiers(t *testing.T) {
	f := readBase(t)
	for q, want := range map[string][]string{
		// Keywords are looked for in the name, description and topics.
		"api":                            {"acme/api"},
		"dotfiles":                       {"frank/dotfiles"},
		"shell":                          {"frank/dotfiles"},
		"notes in:name":                  {"frank/notes"},
		"shell in:name":                  nil,
		"shell in:topics":                {"frank/dotfiles"},
		"topic:shell":                    {"frank/dotfiles"},
		"user:frank -topic:shell":        {"frank/notes"},
		"topics:>=1":                     {"frank/dotfiles", "frank/notes"},
		"topics:2":                       {"frank/dotfiles"},
		"is:private user:frank":          {"frank/notes"},
		"is:public":                      {"frank/dotfiles", "acme/api"},
		"stars:>=2":                      {"frank/dotfiles", "acme/api"},
		"stars:1..2":                     {"frank/dotfiles", "acme/ops", "acme/billing"},
		"stars:*..0":                     {"frank/notes"},
		"stars:<1":                       {"frank/notes"},
		"forks:0 user:frank":             {"frank/dotfiles", "frank/notes"},
		"archived:true":                  nil,
		"archived:false is:public":       {"frank/dotfiles", "acme/api"},
		"created:2025-04-08":             {"acme/api", "acme/ops", "acme/billing"},
		"created:<2025-04-08":            {"frank/dotfiles", "frank/notes"},
		"created:<=2025-01-20T10:00:01Z": {"frank/dotfiles"},
		"created:>2025-01-20T10:00:01Z user:frank": {"frank/notes"},
		"created:>2025-04-08":                      nil,
		"created:2025-04-01..2025-04-30 org:acme":  {"acme/api", "acme/ops", "acme/billing"},
		"pushed:>=2025-01-01 repo:acme/api":        {"acme/api"},
		"\"acme api\"":                             nil,
	} {
		if got := searchRepos(t, f, alice, q); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
}

func TestSearchReposSorts(t *testing.T) {
	f := readBase(t)
	// stars: api 4, dotfiles 2, ops and billing 1, notes 0; ties by ID in
	// the sort's direction.
	if got := searchRepos(t, f, alice, "stars:>=0", "sort=stars"); !slices.Equal(got, []string{"acme/api", "frank/dotfiles", "acme/billing", "acme/ops", "frank/notes"}) {
		t.Errorf("sort=stars: %v", got)
	}
	if got := searchRepos(t, f, alice, "stars:>=0", "sort=stars", "order=asc"); !slices.Equal(got, []string{"frank/notes", "acme/ops", "acme/billing", "frank/dotfiles", "acme/api"}) {
		t.Errorf("sort=stars&order=asc: %v", got)
	}
	// order is ignored without sort.
	if got := searchRepos(t, f, alice, "is:public", "order=desc"); !slices.Equal(got, []string{"frank/dotfiles", "acme/api"}) {
		t.Errorf("best match: %v", got)
	}
	// A sort: qualifier sorts as the parameter does, which wins over it.
	if got := searchRepos(t, f, alice, "user:frank sort:stars"); !slices.Equal(got, []string{"frank/dotfiles", "frank/notes"}) {
		t.Errorf("sort:stars: %v", got)
	}
	if got := searchRepos(t, f, alice, "user:frank sort:stars-desc", "sort=stars", "order=asc"); !slices.Equal(got, []string{"frank/notes", "frank/dotfiles"}) {
		t.Errorf("the qualifier and the parameter: %v", got)
	}
	if r := f.get(alice, "/search/repositories?q=api&sort=help-wanted-issues"); r.Status != 501 {
		t.Errorf("help-wanted-issues: %d", r.Status)
	}
}

func TestSearchQueryErrors(t *testing.T) {
	f := readBase(t)
	// No q (captured: org-users 182): a 422 with code missing, naming repo
	// in X-Accepted-OAuth-Scopes.
	for _, path := range []string{"/search/repositories", "/search/repositories?q=", "/search/users?q=+"} {
		r := f.get(alice, path)
		msg, docs, _ := errorOf(t, r)
		if r.Status != 422 || msg != "Validation Failed" || docs != searchDocs || !strings.Contains(r.Raw, `"code":"missing"`) {
			t.Errorf("%s: %d %s", path, r.Status, r.Raw)
		}
		if got := r.Header.Get("X-Accepted-Oauth-Scopes"); got != "repo" {
			t.Errorf("%s: accepted scopes %q", path, got)
		}
	}
	// Accept-Ranges on an anonymous 200, never its 422 (captured: search
	// 046 and 047).
	if r := f.get(anon, "/search/repositories?q=api"); r.Header.Get("Accept-Ranges") != "bytes" {
		t.Errorf("an anonymous search: Accept-Ranges %q", r.Header.Get("Accept-Ranges"))
	}
	if r := f.get(anon, "/search/repositories?q="); r.Status != 422 || r.Header.Get("Accept-Ranges") != "" {
		t.Errorf("an anonymous 422: %d, Accept-Ranges %q", r.Status, r.Header.Get("Accept-Ranges"))
	}
	if got := f.get(alice, "/search/repositories?q=api").Header.Get("X-Accepted-Oauth-Scopes"); got != "" {
		t.Errorf("a search's accepted scopes: %q", got)
	}
	r := f.get(alice, "/search/repositories?q="+strings.Repeat("a", 257))
	if r.Status != 422 || !strings.Contains(r.Raw, msgTooLong) {
		t.Errorf("too long: %d %s", r.Status, r.Raw)
	}
	// What the twin doesn't model is not implemented, never ignored.
	for _, q := range []string{"language:go", "license:mit", "api AND ops", "in:readme api", "is:internal", "stars:lots", "created:yesterday", "--org:acme", "\"open"} {
		for _, op := range []string{"repositories", "users"} {
			r := f.get(alice, "/search/"+op+"?q="+url.QueryEscape(q))
			if op == "users" && q == "in:readme api" {
				continue
			}
			if r.Status != 501 {
				t.Errorf("%s %s: %d %s", op, q, r.Status, r.Raw)
			}
		}
	}
	if r := f.get(alice, "/search/repositories?q=api", "Accept", "application/vnd.github.text-match+json"); r.Status != 501 {
		t.Errorf("text-match: %d", r.Status)
	}
}

func TestSearchPages(t *testing.T) {
	f := readBase(t)
	r := f.get(alice, "/search/repositories?q=stars:>=0&per_page=2&page=2")
	if got := searchNames(t, r, "full_name"); !slices.Equal(got, []string{"acme/api", "acme/ops"}) {
		t.Errorf("page 2: %v", got)
	}
	if got := r.object(t)["total_count"]; got != 5.0 {
		t.Errorf("total_count: %v", got)
	}
	want := `<http://twin.test/search/repositories?q=stars%3A%3E%3D0&per_page=2&page=1>; rel="prev", ` +
		`<http://twin.test/search/repositories?q=stars%3A%3E%3D0&per_page=2&page=3>; rel="next", ` +
		`<http://twin.test/search/repositories?q=stars%3A%3E%3D0&per_page=2&page=3>; rel="last", ` +
		`<http://twin.test/search/repositories?q=stars%3A%3E%3D0&per_page=2&page=1>; rel="first"`
	if got := r.Header.Get("Link"); got != want {
		t.Errorf("Link:\n got %s\nwant %s", got, want)
	}
	// Only the first 1,000 results (believed: GitHub's docs).
	r = f.get(alice, "/search/repositories?q=api&per_page=100&page=11")
	if msg, _, _ := errorOf(t, r); r.Status != 422 || msg != msgSearchCap {
		t.Errorf("past the cap: %d %s", r.Status, r.Raw)
	}
	if r := f.get(alice, "/search/repositories?q=api&per_page=100&page=10"); r.Status != 200 {
		t.Errorf("the last page under the cap: %d", r.Status)
	}
}

func TestSearchUsers(t *testing.T) { // GET /search/users
	f := readBase(t)
	// Users and organisations, never bots, to anyone, in best match: public
	// repositories, then ID, descending (card 086), sort=repositories' order.
	all := searchUsers(t, f, anon, "created:>2000-01-01")
	ids := logins(t, f.get(anon, "/users?per_page=100"), "login")
	if byRepos := searchUsers(t, f, anon, "created:>2000-01-01", "sort=repositories"); !slices.Equal(all, byRepos) {
		t.Errorf("every account: %v, want %v", all, byRepos)
	}
	if slices.Sort(ids); !slices.Equal(slices.Sorted(slices.Values(all)), ids) {
		t.Errorf("every account: %v, want %v", all, ids)
	}
	for q, want := range map[string][]string{
		"type:org":                           {"acme"},
		"acme":                               {"acme", "alice"}, // alice@acme.test, her public email
		"acme in:login":                      {"acme"},
		"alice":                              {"alice"},
		"alice in:login":                     {"alice"},
		"frank in:name":                      {"frank"},
		"fork in:name":                       {"frank"},
		"fork in:login":                      nil,
		"fullname:\"frank fork\"":            {"frank"},
		"repos:2":                            nil,
		"repos:>=1 type:user":                {"frank"},
		"repos:1":                            {"acme", "frank"}, // newest first
		"type:user repos:>0 -fullname:frank": nil,
	} {
		if got := searchUsers(t, f, erin, q); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", q, got, want)
		}
	}
	// followers: and the sorts, by FollowCounts.
	followed := searchUsers(t, f, anon, "followers:>=1", "sort=followers")
	if len(followed) == 0 {
		t.Fatal("nobody is followed")
	}
	counts := map[string]int{}
	for _, l := range followed {
		n, _ := f.get(anon, "/users/"+l).object(t)["followers"].(float64)
		counts[l] = int(n)
	}
	for i := 1; i < len(followed); i++ {
		if counts[followed[i-1]] < counts[followed[i]] {
			t.Errorf("sort=followers: %v (%v)", followed, counts)
		}
	}
	if got := searchUsers(t, f, anon, "followers:0 type:org"); len(got) != 0 && got[0] == "acme" {
		t.Errorf("acme has a follower in the base world: %v", got)
	}
	joined := searchUsers(t, f, anon, "type:user", "sort=joined", "order=asc")
	if joined[0] != "frank" {
		t.Errorf("sort=joined&order=asc: %v", joined)
	}
	if got := searchUsers(t, f, anon, "type:user", "sort=repositories"); got[0] != "frank" {
		t.Errorf("sort=repositories: %v", got)
	}
	r := f.get(anon, "/search/users?q=alice")
	if !strings.Contains(r.Raw, `"score":1.0`) || strings.Contains(r.Raw, `"name"`) {
		t.Errorf("a simple user with a score: %s", r.Raw)
	}
}

// TestSearchFlagged: GitHub's user search never finds a flagged account,
// even for itself, and refuses its repository searches with a 422, but for
// an empty q, still missing (captured: org-users, charlie; search, admin).
func TestSearchFlagged(t *testing.T) {
	f := newBase(t)
	if got := searchUsers(t, f, alice, "alice"); !slices.Equal(got, []string{"alice"}) {
		t.Fatalf("before the flag: %v", got)
	}
	f.append(eventlog.By("twin", orgdomain.UserFlagged{Login: "alice"}))
	for _, v := range []string{alice, erin, anon} {
		if got := searchUsers(t, f, v, "alice"); len(got) != 0 {
			t.Errorf("%s finds flagged alice: %v", v, got)
		}
	}
	for _, q := range []string{"api", strings.Repeat("a", 257), "repo:acme/nothing"} {
		r := f.get(alice, "/search/repositories?q="+url.QueryEscape(q))
		if r.Status != 422 || !strings.Contains(r.Raw, `"message":"User flagged as spammy."`) {
			t.Errorf("%.20s as flagged alice: %d %s", q, r.Status, r.Raw)
		}
	}
	if r := f.get(alice, "/search/repositories?q="); r.Status != 422 || !strings.Contains(r.Raw, `"code":"missing"`) {
		t.Errorf("no q as flagged alice: %d %s", r.Status, r.Raw)
	}
	if got := searchRepos(t, f, erin, "org:acme"); len(got) == 0 {
		t.Error("another viewer's repository search is refused")
	}
	// text-match is refused after the query (captured: search 057), so a
	// flagged viewer is refused as flagged, and the header names it.
	const textMatch = "application/vnd.github.text-match+json"
	r := f.get(alice, "/search/repositories?q=org:acme", "Accept", textMatch)
	if r.Status != 422 || !strings.Contains(r.Raw, msgFlagged) {
		t.Errorf("text-match as flagged alice: %d %s", r.Status, r.Raw)
	}
	if h := r.Header.Get("X-Github-Media-Type"); h != "github.v3; param=text-match; format=json" {
		t.Errorf("text-match as flagged alice: X-GitHub-Media-Type %q", h)
	}
	r = f.get(erin, "/search/repositories?q=org:acme", "Accept", textMatch)
	if r.Status != 501 || !strings.Contains(r.Raw, "not implemented: media type "+textMatch) {
		t.Errorf("text-match as erin: %d %s", r.Status, r.Raw)
	}
}

// TestSearchStarsDelay: with search_delay set, the index's star count, which
// stars: matches, trails a star and an unstar by that many seconds, while an
// item's stargazers_count is live (captured: search 082 to 088).
func TestSearchStarsDelay(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	before := num(t, f.get("bob", "/repos/acme/ops").object(t), "stargazers_count")
	find := func() []string {
		return searchRepos(t, f, "bob", fmt.Sprintf("repo:acme/ops stars:>%d", before))
	}
	advance := func() {
		t.Helper()
		if _, err := f.tw.AdvanceClock(31 * time.Second); err != nil {
			t.Fatal(err)
		}
	}
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{SearchDelay: new(30)}))
	wantStatus(t, f.send(http.MethodPut, "bob", "/user/starred/acme/ops", ""), http.StatusNoContent, "")
	if got := find(); len(got) != 0 {
		t.Fatalf("the star is indexed at once: %v", got)
	}
	advance()
	if got := find(); !slices.Equal(got, []string{"acme/ops"}) {
		t.Fatalf("after the delay: %v", got)
	}
	wantStatus(t, f.send(http.MethodDelete, "bob", "/user/starred/acme/ops", ""), http.StatusNoContent, "")
	r := f.get("bob", "/search/repositories?q="+url.QueryEscape(fmt.Sprintf("repo:acme/ops stars:>%d", before)))
	items := subs(t, r.object(t), "items")
	if len(items) != 1 {
		t.Fatalf("the unstar is indexed at once: %s", r.Raw)
	}
	if m, _ := items[0].(map[string]any); num(t, m, "stargazers_count") != before {
		t.Errorf("the item's stargazers_count isn't live: %s", r.Raw)
	}
	advance()
	if got := find(); len(got) != 0 {
		t.Errorf("after the unstar's delay: %v", got)
	}
}
