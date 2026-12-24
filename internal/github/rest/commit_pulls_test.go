package rest

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The pull requests associated with a commit over REST (card 127:
// repos/list-pull-requests-associated-with-commit), in the base world:
// acme/api#1 merged by a merge commit, #2 squashed, #6 rebased, #3 open,
// #5 closed without merging, #12 merged by a merge commit into release.
// The rule is GitHub's description, believed (no capture sends it).

// commitPulls are the numbers of the pull requests associated with ref in
// acme/api, as login reads them.
func commitPulls(t *testing.T, f *fixture, login, ref string) []string {
	t.Helper()
	r := f.get(login, "/repos/acme/api/commits/"+ref+"/pulls")
	wantStatus(t, r, http.StatusOK, "")
	list := r.list(t)
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, jsonNumber(p["number"]))
	}
	return out
}

// pullSHAs are a pull request's head SHA, merge commit SHA and commits, as
// alice reads them.
func pullSHAs(t *testing.T, f *fixture, number string) (head, merge string, commits []string) {
	t.Helper()
	p := f.get(world.Alice, "/repos/acme/api/pulls/"+number).object(t)
	head = str(t, sub(t, p, "head"), "sha")
	merge, _ = p["merge_commit_sha"].(string)
	for _, c := range f.get(world.Alice, "/repos/acme/api/pulls/"+number+"/commits").list(t) {
		commits = append(commits, str(t, c, "sha"))
	}
	return head, merge, commits
}

// TestCommitPulls: a commit the default branch holds lists the merged pull
// request that brought it in (its commits, its merge commit, a squash, each
// of a rebase's commits); any other lists the open and merged ones holding
// it, never a closed one; a commit no pull request brought lists none; a
// branch name is its tip.
func TestCommitPulls(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	head1, merge1, commits1 := pullSHAs(t, f, "1")
	head2, merge2, _ := pullSHAs(t, f, "2")
	head3, _, _ := pullSHAs(t, f, "3")
	head5, _, _ := pullSHAs(t, f, "5")
	head6, merge6, _ := pullSHAs(t, f, "6")
	head12, merge12, _ := pullSHAs(t, f, "12")
	if merge1 == "" || merge2 == "" || merge6 == "" || merge12 == "" {
		t.Fatalf("merge commits: %q %q %q %q", merge1, merge2, merge6, merge12)
	}
	history := f.get(world.Alice, "/repos/acme/api/commits?per_page=100").list(t)
	root := str(t, history[len(history)-1], "sha")

	for _, c := range []struct {
		name, ref string
		want      []string
	}{
		{"a merge commit's pull request's commit", commits1[0], []string{"1"}},
		{"a merged head", head1, []string{"1"}},
		{"a merge commit", merge1, []string{"1"}},
		{"a squash", merge2, []string{"2"}},
		{"a squashed head, which main doesn't hold", head2, []string{"2"}},
		{"a rebase's last commit", merge6, []string{"6"}},
		{"a rebased head, which main doesn't hold", head6, []string{"6"}},
		{"an open pull request's head", head3, []string{"3"}},
		{"a closed pull request's head", head5, nil},
		{"a merge into release", merge12, []string{"12"}},
		{"a head merged into release", head12, []string{"12"}},
		{"the root, which no pull request brought", root, nil},
		{"an abbreviated SHA", head3[:7], []string{"3"}},
	} {
		if got := commitPulls(t, f, world.Alice, c.ref); !slices.Equal(got, c.want) {
			t.Errorf("%s (%s): %v, want %v", c.name, c.ref, got, c.want)
		}
	}
	main := f.get(world.Alice, "/repos/acme/api/branches/main").object(t)
	tip := str(t, sub(t, main, "commit"), "sha")
	if got, want := commitPulls(t, f, world.Alice, "main"), commitPulls(t, f, world.Alice, tip); !slices.Equal(got, want) || len(got) != 1 {
		t.Errorf("main: %v, its tip %v", got, want)
	}
}

// TestCommitPullsItems: each item is the pull request as pulls/list shows
// it; everyone who reads the repository sees the same, and a private one is
// a 404 to who can't.
func TestCommitPullsItems(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	head3, _, _ := pullSHAs(t, f, "3")
	r := f.get(world.Alice, "/repos/acme/api/commits/"+head3+"/pulls")
	item := r.list(t)[0]
	var listed []map[string]any
	if err := json.Unmarshal([]byte(f.get(world.Alice, "/repos/acme/api/pulls?per_page=100").Raw), &listed); err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(listed, func(m map[string]any) bool { return jsonNumber(m["number"]) == "3" })
	if at < 0 || !reflect.DeepEqual(item, listed[at]) {
		t.Errorf("the item isn't pulls/list's:\n%v", item)
	}
	if r.Header.Get("Link") != "" {
		t.Errorf("one item, Link %q", r.Header.Get("Link"))
	}
	if got := commitPulls(t, f, "", head3); !slices.Equal(got, []string{"3"}) {
		t.Errorf("anonymous: %v", got)
	}
	ops := f.get(world.Alice, "/repos/acme/ops/pulls/2").object(t)
	opsHead := str(t, sub(t, ops, "head"), "sha")
	wantStatus(t, f.get(world.Erin, "/repos/acme/ops/commits/"+opsHead+"/pulls"), http.StatusNotFound, "Not Found")
	if got := f.get(world.Alice, "/repos/acme/ops/commits/"+opsHead+"/pulls").list(t); len(got) != 1 || jsonNumber(got[0]["number"]) != "2" {
		t.Errorf("acme/ops#2's head: %v", got)
	}
}

// TestCommitPullsRebase: every commit a rebase made lists the rebased pull
// request, not only the last (its merge_commit_sha).
func TestCommitPullsRebase(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	_, merge6, commits6 := pullSHAs(t, f, "6")
	sha := merge6
	for i := range commits6 {
		if got := commitPulls(t, f, world.Alice, sha); !slices.Equal(got, []string{"6"}) {
			t.Errorf("the rebase's commit %d from the last (%s): %v", i, sha, got)
		}
		parents, _ := f.get(world.Alice, "/repos/acme/api/commits/"+sha).object(t)["parents"].([]any)
		first, _ := parents[0].(map[string]any)
		sha = str(t, first, "sha")
	}
	// The commit the rebase started from is someone else's.
	if got := commitPulls(t, f, world.Alice, sha); slices.Contains(got, "6") {
		t.Errorf("the rebase's base %s lists #6: %v", sha, got)
	}
}

// TestCommitPullsPages: per_page and page as the other lists, with a Link
// header on /repositories/{id}/commits/{sha}/pulls (believed).
func TestCommitPullsPages(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	// A second pull request on #3's head branch's commits: alice opens one
	// from it into release.
	head3 := str(t, sub(t, f.get(world.Alice, "/repos/acme/api/pulls/3").object(t), "head"), "sha")
	branch := str(t, sub(t, f.get(world.Alice, "/repos/acme/api/pulls/3").object(t), "head"), "ref")
	wantStatus(t, f.send(http.MethodPost, world.Alice, "/repos/acme/api/pulls", `{"title":"Config to release","head":"`+branch+`","base":"release"}`), http.StatusCreated, "")
	all := commitPulls(t, f, world.Alice, head3)
	if len(all) != 2 || all[0] != "3" {
		t.Fatalf("both: %v", all)
	}
	r := f.get(world.Alice, "/repos/acme/api/commits/"+head3+"/pulls?per_page=1")
	if got := r.list(t); len(got) != 1 || jsonNumber(got[0]["number"]) != "3" {
		t.Errorf("page 1: %s", r.Raw)
	}
	link := r.Header.Get("Link")
	if !strings.Contains(link, "/commits/"+head3+"/pulls?per_page=1&page=2>; rel=\"next\"") || !strings.Contains(link, "/repositories/") {
		t.Errorf("Link %q", link)
	}
	r = f.get(world.Alice, "/repos/acme/api/commits/"+head3+"/pulls?per_page=1&page=2")
	if got := r.list(t); len(got) != 1 || jsonNumber(got[0]["number"]) != all[1] {
		t.Errorf("page 2: %s", r.Raw)
	}
}

// TestCommitPullsRefusals: an unknown repository is a 404, an empty one the
// 409 list-commits answers; a revision that names no commit and a fork are
// not implemented, naming them.
func TestCommitPullsRefusals(t *testing.T) {
	t.Parallel()
	f := newBase(t)
	wantStatus(t, f.get(world.Alice, "/repos/acme/nothing/commits/main/pulls"), http.StatusNotFound, "Not Found")
	for _, c := range []struct{ path, says string }{
		{"/repos/acme/api/commits/0123456789abcdef0123456789abcdef01234567/pulls", "names no commit"},
		{"/repos/acme/api/commits/no-such-branch/pulls", "names no commit"},
	} {
		r := f.get(world.Alice, c.path)
		wantStatus(t, r, http.StatusNotImplemented, "")
		if msg := str(t, r.object(t), "message"); !strings.Contains(msg, c.says) {
			t.Errorf("%s: %q", c.path, msg)
		}
	}
	wantStatus(t, f.send(http.MethodPost, world.Dana, "/repos/acme/api/forks", `{"default_branch_only":true}`), http.StatusAccepted, "")
	r := f.get(world.Dana, "/repos/dana/api/commits/main/pulls")
	wantStatus(t, r, http.StatusNotImplemented, "")
	if msg := str(t, r.object(t), "message"); !strings.Contains(msg, "fork") {
		t.Errorf("a fork: %q", msg)
	}
	wantStatus(t, f.send(http.MethodPost, world.Owner, "/orgs/acme/repos", `{"name":"blank"}`), http.StatusCreated, "")
	wantStatus(t, f.get(world.Owner, "/repos/acme/blank/commits/main/pulls"), http.StatusConflict, msgRepoEmpty)
}

// TestCommitPullsSpec: the operation as GitHub's pinned description
// (openapi.json, trimmed) documents it: a page of pull-request-simple, a
// Link header, and the 409.
func TestCommitPullsSpec(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string                     `json:"operationId"`
			Responses   map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	op := doc.Paths["/repos/{owner}/{repo}/commits/{commit_sha}/pulls"]["get"]
	if op.OperationID != "repos/list-pull-requests-associated-with-commit" {
		t.Fatalf("operationId %q", op.OperationID)
	}
	if got := slices.Sorted(maps.Keys(op.Responses)); !slices.Equal(got, []string{"200", "409"}) {
		t.Errorf("the documented responses: %v", got)
	}
	ok := string(op.Responses["200"])
	if !strings.Contains(ok, "pull-request-simple") || !strings.Contains(ok, "Link") {
		t.Errorf("the 200: %s", ok)
	}
}
