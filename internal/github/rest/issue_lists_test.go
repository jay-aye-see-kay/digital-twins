package rest

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The issue lists across repositories (card 093, docs/domain-issues.md#issue-lists)
// on the base world: acme/api#13 (erin's, closed, assigned to bob), #14
// (dana's, open), acme/ops#4 (tom's, in the private repository) among the
// pull requests, and frank/notes#1.

// where lists "repo#number" for each item of a list across repositories, so
// a test can name the repository each is from.
func where(t *testing.T, r reply) []string {
	t.Helper()
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	items := r.list(t)
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, fmt.Sprintf("%s#%d", str(t, sub(t, it, "repository"), "full_name"), num(t, it, "number")))
	}
	return out
}

func TestIssueListsFilters(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, c := range []struct {
		who, path string
		want      string
	}{
		// assigned is the default: bob is assigned acme/api#13 (closed), so state=all shows it.
		{world.Bob, "/issues?state=all", "[acme/api#13]"},
		{world.Bob, "/issues", "[]"},
		{world.Bob, "/issues?filter=assigned&state=closed", "[acme/api#13]"},
		{world.Dana, "/issues?filter=created&state=all", "[acme/api#14]"},
		{"tom", "/issues?filter=created&state=all", "[acme/ops#4]"},
		{world.Dana, "/issues?filter=created&state=closed", "[]"},
		// all and repos list every issue and pull request the viewer can read in their repositories.
		{world.Alice, "/issues?filter=repos&state=open&labels=docs", "[acme/api#14]"},
		// A viewer with no repository of their own has none: erin, a non-member.
		{world.Erin, "/issues?filter=all&state=all", "[]"},
	} {
		if got := fmt.Sprint(where(t, f.get(c.who, c.path))); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.who, c.path, got, c.want)
		}
	}
	// The same filters as the repository's list: sort, direction, since, labels.
	all := where(t, f.get(world.Dana, "/issues?filter=all&state=all&per_page=100"))
	if len(all) < 20 {
		t.Fatalf("dana's issues and pull requests: %v", all)
	}
	asc := where(t, f.get(world.Dana, "/issues?filter=all&state=all&direction=asc&per_page=100"))
	for i := range all {
		if all[i] != asc[len(asc)-1-i] {
			t.Fatalf("direction=asc reverses the list: %v against %v", all, asc)
		}
	}
	if got := where(t, f.get(world.Dana, "/issues?filter=all&state=all&since=2099-01-01T00:00:00Z")); len(got) != 0 {
		t.Errorf("since in the future: %v", got)
	}
}

// TestIssueListsHavePullRequestsAndRepositories: both kinds are listed, a
// pull request with its pull_request object, and every item carries its
// repository, as the repository's own list doesn't (captured: issues-rest
// 328 and the `issues` capture 004).
func TestIssueListsHavePullRequestsAndRepositories(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	items := f.get(world.Dana, "/issues?filter=all&state=all&per_page=100").list(t)
	var pulls, plain int
	for _, it := range items {
		repo := sub(t, it, "repository")
		if str(t, repo, "full_name") == "" || repo["permissions"] == nil || str(t, it, "repository_url") != str(t, repo, "url") {
			t.Fatalf("an item's repository: %v", repo)
		}
		if _, ok := it["pull_request"]; ok {
			pulls++
		} else {
			plain++
		}
	}
	if pulls == 0 || plain < 3 {
		t.Errorf("%d pull requests and %d plain issues listed", pulls, plain)
	}
	for _, it := range f.get(world.Alice, "/repos/acme/api/issues?state=all").list(t) {
		if _, ok := it["repository"]; ok {
			t.Fatalf("the repository's list sends no repository: %v", it["number"])
		}
	}
}

// TestIssueListsOfPrivateRepositories: a private repository's issues are
// listed to those who can read it and to no one else.
func TestIssueListsOfPrivateRepositories(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	if got := fmt.Sprint(where(t, f.get("tom", "/issues?filter=created&state=all"))); got != "[acme/ops#4]" {
		t.Errorf("tom's: %s", got)
	}
	for _, who := range []string{world.Erin, world.Dana} {
		for _, it := range where(t, f.get(who, "/issues?filter=all&state=all&per_page=100")) {
			if strings.HasPrefix(it, "frank/notes") {
				t.Errorf("%s lists frank's private repository: %s", who, it)
			}
		}
	}
	// A base-read member reads the private repository through the organisation.
	if got := where(t, f.get(world.Dana, "/orgs/acme/issues?filter=all&state=all&per_page=100")); !strings.Contains(fmt.Sprint(got), "acme/ops#4") {
		t.Errorf("an organisation member reads the private repository's issues: %v", got)
	}
}

// TestUserIssuesAreOwnedAndDirectRepositories: GET /user/issues covers the
// repositories the viewer owns or has a direct grant on, not those they
// reach as an organisation's member (believed from "owned and member
// repositories"; captured: admin, an organisation's owner, listed nothing
// though assigned in the organisation's repository).
func TestUserIssuesAreOwnedAndDirectRepositories(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	if got := where(t, f.get(world.Owner, "/user/issues?filter=all&state=all")); len(got) != 0 {
		t.Errorf("owen owns no repository and has no direct grant: %v", got)
	}
	if got := fmt.Sprint(where(t, f.get(world.Bob, "/user/issues?state=all"))); got != "[acme/api#13]" {
		t.Errorf("bob's assigned: %s", got)
	}
	if got := where(t, f.get(world.Owner, "/issues?filter=all&state=all&per_page=100")); len(got) < 20 {
		t.Errorf("GET /issues covers the organisation's repositories: %v", got)
	}
}

func TestOrgIssuesAreForMembers(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	wantStatus(t, f.get(world.Erin, "/orgs/acme/issues?filter=all"), http.StatusNotFound, "Not Found")
	r := f.get(world.Erin, "/orgs/acme/issues?filter=all")
	if got := str(t, r.object(t), "documentation_url"); !strings.HasSuffix(got, "#list-organization-issues-assigned-to-the-authenticated-user") {
		t.Errorf("the 404's documentation_url: %s", got)
	}
	wantStatus(t, f.get("", "/orgs/acme/issues"), http.StatusUnauthorized, "Requires authentication")
	wantStatus(t, f.get(world.Alice, "/orgs/nobody/issues"), http.StatusNotFound, "Not Found")
	// The link carries the organisation's ID, with page numbers and a last page.
	r = f.get(world.Alice, "/orgs/acme/issues?filter=all&state=all&per_page=3")
	rels := linkRels(t, r.Header.Get("Link"))
	if rels["next"] == nil || rels["last"] == nil || !strings.HasPrefix(rels["next"].Path, "/organizations/") || rels["next"].Query().Get("page") != "2" {
		t.Errorf("Link %q", r.Header.Get("Link"))
	}
	if got := len(r.list(t)); got != 3 {
		t.Errorf("%d items on a page of 3", got)
	}
	r = f.get(world.Alice, "/issues?filter=all&state=all&per_page=3&page=2")
	if rels := linkRels(t, r.Header.Get("Link")); rels["prev"] == nil || rels["first"] == nil || rels["next"] == nil || !strings.HasPrefix(rels["next"].Path, "/issues") {
		t.Errorf("Link %q", r.Header.Get("Link"))
	}
}

func TestIssueListsRefuse(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, path := range []string{"/issues", "/user/issues", "/orgs/acme/issues"} {
		wantStatus(t, f.get("", path), http.StatusUnauthorized, "Requires authentication")
		r := f.get(world.Alice, path+"?filter=bogus")
		if r.Status != http.StatusUnprocessableEntity {
			t.Fatalf("%s?filter=bogus: %d %s", path, r.Status, r.Raw)
		}
		b := r.object(t)
		e := first(t, subs(t, b, "errors"))
		if b["message"] != "Validation Failed" || e["field"] != "filter" || e["value"] != "bogus" || e["resource"] != "Issue" ||
			b["documentation_url"] != "https://docs.github.com/v3/issues/" {
			t.Errorf("%s: %s", path, r.Raw)
		}
		if r := f.get(world.Alice, path+"?state=bogus"); r.Status != http.StatusUnprocessableEntity {
			t.Errorf("%s?state=bogus: %d", path, r.Status)
		}
		// Nothing the twin doesn't model is answered with a guess.
		for _, q := range []string{"filter=subscribed", "collab=true", "orgs=true", "owned=true", "pulls=false"} {
			want := http.StatusNotImplemented
			if (strings.HasPrefix(q, "collab") || strings.HasPrefix(q, "orgs") || strings.HasPrefix(q, "owned") || strings.HasPrefix(q, "pulls")) && path != "/issues" {
				want = http.StatusOK // the operation has no such parameter: ignored
			}
			if r := f.get(world.Alice, path+"?"+q); r.Status != want {
				t.Errorf("%s?%s: %d, want %d", path, q, r.Status, want)
			}
		}
	}
	// An App's installation token: not implemented, not a guess.
	for _, path := range []string{"/issues", "/user/issues", "/orgs/acme/issues"} {
		if r := f.get(world.AppBot, path); r.Status != http.StatusNotImplemented {
			t.Errorf("an installation token's %s: %d %s", path, r.Status, r.Raw)
		}
	}
}

// TestIssueListsByType: type is none, * or an issue type's name, on the
// repository's list and the organisation's (believed: no capture lists by
// type).
func TestIssueListsByType(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	f.send(http.MethodPatch, world.Alice, "/repos/acme/api/issues/14", `{"type":"Bug"}`)
	f.send(http.MethodPatch, world.Alice, "/repos/acme/api/issues/13", `{"type":"Feature"}`)
	for _, c := range []struct{ path, want string }{
		{"/repos/acme/api/issues?state=all&type=Bug", "[14]"},
		{"/repos/acme/api/issues?state=all&type=bug", "[14]"},
		{"/repos/acme/api/issues?state=all&type=*&direction=asc", "[13 14]"},
		{"/repos/acme/api/issues?state=all&type=Task", "[]"},
		{"/repos/acme/api/issues?state=all&type=none&per_page=100&direction=asc", "[1 2 3 4 5 6 7 8 9 10 11 12]"},
	} {
		if got := fmt.Sprint(numbers(t, f.get(world.Alice, c.path))); got != c.want {
			t.Errorf("%s: %s, want %s", c.path, got, c.want)
		}
	}
	if got := fmt.Sprint(where(t, f.get(world.Alice, "/orgs/acme/issues?filter=all&state=all&type=Feature"))); got != "[acme/api#13]" {
		t.Errorf("the organisation's by type: %s", got)
	}
}

// TestMentionedStaysAfterTheTextChanges: a mention is recorded when the text
// is written, and an edit that removes it doesn't take it back (captured:
// issues-graphql 131 after steps 23 and 24, and issues-rest 331). A comment
// mentions too. The repository's own list has no mentioned (msgRepoMentioned).
func TestMentionedStaysAfterTheTextChanges(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	if got := where(t, f.get(world.Bob, "/issues?filter=mentioned&state=all")); len(got) != 0 {
		t.Fatalf("nobody mentions bob yet: %v", got)
	}
	f.send(http.MethodPatch, world.Dana, "/repos/acme/api/issues/14", `{"body":"cc @bob, and a@bob.example is not him"}`)
	if got := fmt.Sprint(where(t, f.get(world.Bob, "/issues?filter=mentioned&state=all"))); got != "[acme/api#14]" {
		t.Errorf("mentioned in the body: %s", got)
	}
	f.send(http.MethodPatch, world.Dana, "/repos/acme/api/issues/14", `{"body":"edited"}`)
	if got := fmt.Sprint(where(t, f.get(world.Bob, "/issues?filter=mentioned&state=all"))); got != "[acme/api#14]" {
		t.Errorf("the edit took the mention away, GitHub kept it: %s", got)
	}
	f.append(eventlog.By("alice", prdomain.IssueCommentPosted{Repo: "acme/api", Number: 13, Body: "thanks @dana\nand @nobody-here"}))
	if got := fmt.Sprint(where(t, f.get(world.Dana, "/issues?filter=mentioned&state=all"))); got != "[acme/api#13]" {
		t.Errorf("mentioned in a comment: %s", got)
	}
	if r := f.get(world.Dana, "/orgs/acme/issues?filter=mentioned&state=all"); fmt.Sprint(where(t, r)) != "[acme/api#13]" {
		t.Errorf("the organisation's: %s", r.Raw)
	}
}

// TestIssueListsExcludePullsSetting: GitHub's REST issue lists hold pull
// requests as issues, and the twin's do by default; the consistency setting
// issue_lists_exclude_pulls leaves them out of all four lists, as of the
// clock's now, and an issue read by number is unaffected.
func TestIssueListsExcludePullsSetting(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	paths := []string{"/repos/acme/api/issues?state=all&per_page=100", "/issues?filter=all&state=all&per_page=100", "/user/issues?filter=all&state=all&per_page=100", "/orgs/acme/issues?filter=all&state=all&per_page=100"}
	pulls := func() map[string]int {
		out := map[string]int{}
		for _, p := range paths {
			for _, it := range f.get(world.Alice, p).list(t) {
				if _, ok := it["pull_request"]; ok {
					out[p]++
				}
			}
		}
		return out
	}
	for p, n := range pulls() {
		if n == 0 {
			t.Errorf("%s lists no pull request by default", p)
		}
	}
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{IssueListsExcludePulls: new(true)}))
	if got := pulls(); len(got) != 0 {
		t.Errorf("pull requests still listed: %v", got)
	}
	if got := fmt.Sprint(numbers(t, f.get(world.Alice, "/repos/acme/api/issues?state=all&direction=asc&per_page=100"))); got != "[13 14]" {
		t.Errorf("the repository's issues without pull requests: %s", got)
	}
	if r := f.get(world.Alice, "/repos/acme/api/issues/3").object(t); r["pull_request"] == nil {
		t.Errorf("issues/get of a pull request's number is unaffected: %v", r)
	}
	f.append(eventlog.By("twin", consistdomain.ConsistencySet{IssueListsExcludePulls: new(false)}))
	if got := pulls(); len(got) != len(paths) {
		t.Errorf("turned off again: %v", got)
	}
}
