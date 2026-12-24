package rest

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

// A pull request read as an issue (card 026): issues/get and
// issues/list-for-repo, against the base world (docs/base-world.md "Pull
// requests"). docs/rest-pull-requests.md "Issues" says each rule and what was
// observed on ghtwin-lab.

func TestIssueIsThePullRequest(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	r := f.get(alice, "/repos/acme/api/issues/3")
	if r.Status != http.StatusOK {
		t.Fatalf("%d: %s", r.Status, r.Raw)
	}
	is, pr := r.object(t), f.get(alice, "/repos/acme/api/pulls/3").object(t)
	if num(t, is, "id") != num(t, pr, "id")*1000+1 {
		t.Errorf("the issue's ID is the pull request's first child: %v, %v", is["id"], pr["id"])
	}
	for _, k := range []string{"node_id", "number", "title", "body", "state", "locked", "created_at", "updated_at", "closed_at", "author_association", "draft"} {
		if is[k] != pr[k] {
			t.Errorf("%s: issue %v, pull request %v", k, is[k], pr[k])
		}
	}
	if sub(t, is, "pull_request")["url"] != pr["url"] || is["state_reason"] != nil || is["closed_by"] != nil {
		t.Errorf("pull_request %v, state_reason %v, closed_by %v", is["pull_request"], is["state_reason"], is["closed_by"])
	}
	if num(t, is, "comments") != num(t, pr, "comments") {
		t.Errorf("comments: issue %v, pull request %v", is["comments"], pr["comments"])
	}
	// Last-Modified is updated_at (observed on issues/get).
	updated, err := time.Parse(time.RFC3339, str(t, is, "updated_at"))
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Header.Get("Last-Modified"); got != updated.UTC().Format(http.TimeFormat) {
		t.Errorf("Last-Modified %q, updated_at %v", got, is["updated_at"])
	}
	if _, ok := is["assignee"]; !ok {
		t.Error("2022-11-28 has assignee")
	}
	if _, ok := f.get(alice, "/repos/acme/api/issues/3", "X-GitHub-Api-Version", "2026-03-10").object(t)["assignee"]; ok {
		t.Error("2026-03-10 has no assignee (observed)")
	}
	// The list item is the single GET (observed).
	for _, it := range f.get(alice, "/repos/acme/api/issues").list(t) {
		if num(t, it, "number") == 3 && len(it) != len(is) {
			t.Errorf("the list item has %d keys, the GET %d", len(it), len(is))
		}
	}
}

func TestIssueClosedBy(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for number, want := range map[string]any{
		"5":  "alice", // closed by its author
		"1":  "bob",   // merged: the merger, not the author
		"10": "alice", // bob closed and reopened it, alice merged it
		"3":  nil,     // open
	} {
		is := f.get(alice, "/repos/acme/api/issues/"+number).object(t)
		var got any
		if by, ok := is["closed_by"].(map[string]any); ok {
			got = by["login"]
		}
		if got != want {
			t.Errorf("#%s closed_by %v, want %v", number, got, want)
		}
	}
}

func TestIssuesListParameters(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"", []int{14, 11, 7, 4, 3}},                                        // open, newest first; #13 and #14 are plain issues
		{"direction=asc", []int{3, 4, 7, 11, 14}},                           //
		{"sort=bogus&direction=bogus", []int{14, 11, 7, 4, 3}},              // observed: ignored
		{"state=closed&direction=asc", []int{1, 2, 5, 6, 8, 9, 10, 12, 13}}, //
		{"state=all&creator=bob&direction=asc", []int{2, 4, 6, 8, 10, 12}},
		{"state=all&creator=nobody-here", []int{}}, // observed: an empty list
		{"state=all&labels=feature&direction=asc", []int{1, 3, 9}},
		{"state=all&labels=feature,bug", []int{}}, // every label must match
		{"state=all&assignee=alice&direction=asc", []int{1, 3}},
		{"assignee=none&direction=asc", []int{4, 7, 11, 14}},
		{"state=all&creator=erin&direction=asc", []int{13}},
		{"state=all&labels=docs&direction=asc", []int{6, 8, 10, 14}},
		{"state=all&milestone=2&direction=asc", []int{3, 9, 10, 13}},
		{"state=all&milestone=*&direction=asc", []int{1, 2, 3, 9, 10, 13}},
		{"milestone=none&direction=asc", []int{4, 7, 11, 14}},
	} {
		got := numbers(t, f.get(alice, "/repos/acme/api/issues?"+tc.query))
		if !slices.Equal(got, tc.want) {
			t.Errorf("?%s: %v, want %v", tc.query, got, tc.want)
		}
	}
	// since is updated_at >= since: the newest update is in, a second later is out.
	all := f.get(alice, "/repos/acme/api/issues?state=all&sort=updated").list(t)
	newest := str(t, all[0], "updated_at")
	if got := numbers(t, f.get(alice, "/repos/acme/api/issues?state=all&since="+newest)); !slices.Equal(got, []int{num(t, all[0], "number")}) {
		t.Errorf("since=%s: %v", newest, got)
	}
	// sort=comments counts issue comments, review comments and reviews with a
	// body; #3 is the busiest.
	if got := numbers(t, f.get(alice, "/repos/acme/api/issues?sort=comments")); got[0] != 3 {
		t.Errorf("sort=comments: %v", got)
	}
}

func TestIssuesListValidation(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for q, field := range map[string]string{"state=bogus": "state", "milestone=99": "milestone"} {
		r := f.get(alice, "/repos/acme/api/issues?"+q)
		if r.Status != http.StatusUnprocessableEntity {
			t.Fatalf("?%s: %d %s", q, r.Status, r.Raw)
		}
		b := r.object(t)
		e := first(t, subs(t, b, "errors"))
		if b["message"] != "Validation Failed" || e["field"] != field || e["code"] != "invalid" || e["resource"] != "Issue" ||
			b["documentation_url"] != "https://docs.github.com/v3/issues/#list-issues" {
			t.Errorf("?%s: %s", q, r.Raw)
		}
	}
	r := f.get(alice, "/repos/acme/api/issues?since=yesterday")
	if r.Status != http.StatusUnprocessableEntity || !strings.Contains(str(t, r.object(t), "message"), "ISO 8601") {
		t.Errorf("a bad since: %d %s", r.Status, r.Raw)
	}
	// mentioned has no rule that fits GitHub's answers (msgRepoMentioned).
	for _, q := range []string{"mentioned=alice", "issue_field_values=a:b"} {
		if r := f.get(alice, "/repos/acme/api/issues?"+q); r.Status != http.StatusNotImplemented {
			t.Errorf("?%s: %d %s", q, r.Status, r.Raw)
		}
	}
	for _, who := range []string{erin, ""} {
		if r := f.get(who, "/repos/acme/ops/issues"); r.Status != http.StatusNotFound {
			t.Errorf("a private repository as %q: %d", who, r.Status)
		}
	}
	if r := f.get(alice, "/repos/acme/api/issues/999"); r.Status != http.StatusNotFound {
		t.Errorf("a missing issue: %d", r.Status)
	}
}

// linkRels is a Link header as rel → URL.
func linkRels(t *testing.T, h string) map[string]*url.URL {
	t.Helper()
	out := map[string]*url.URL{}
	for part := range strings.SplitSeq(h, ", ") {
		target, rel, ok := strings.Cut(part, ">; rel=")
		if !ok {
			t.Fatalf("Link %q", h)
		}
		u, err := url.Parse(strings.TrimPrefix(target, "<"))
		if err != nil {
			t.Fatal(err)
		}
		out[strings.Trim(rel, `"`)] = u
	}
	return out
}

func TestIssuesCursors(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	first := f.get(alice, "/repos/acme/api/issues?state=all&per_page=5")
	rels := linkRels(t, first.Header.Get("Link"))
	next, ok := rels["next"]
	if !ok || len(rels) != 1 || next.Query().Get("after") == "" || next.Query().Get("page") != "2" {
		t.Fatalf("page 1 has only next, with after and page=2 (observed): %q", first.Header.Get("Link"))
	}
	if !strings.HasPrefix(next.Path, "/repositories/") {
		t.Errorf("the Link names the repository by ID: %s", next.Path)
	}
	second := f.get(alice, next.RequestURI())
	rels = linkRels(t, second.Header.Get("Link"))
	prev := rels["prev"]
	if prev == nil || rels["next"] == nil || prev.Query().Get("before") == "" || prev.Query().Has("after") || prev.Query().Get("page") != "1" {
		t.Fatalf("page 2 has next and prev, prev with before and no after: %q", second.Header.Get("Link"))
	}
	third := f.get(alice, rels["next"].RequestURI())
	got := slices.Concat(numbers(t, first), numbers(t, second), numbers(t, third))
	if want := []int{14, 13, 12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}; !slices.Equal(got, want) {
		t.Errorf("the three pages: %v, want %v", got, want)
	}
	if third.Header.Get("Link") == "" || linkRels(t, third.Header.Get("Link"))["next"] != nil {
		t.Errorf("the last page has prev only: %q", third.Header.Get("Link"))
	}
	if back := numbers(t, f.get(alice, prev.RequestURI())); !slices.Equal(back, numbers(t, first)) {
		t.Errorf("prev from page 2 is page 1: %v", back)
	}
	if r := f.get(alice, "/repos/acme/api/issues?after=bogus"); r.Status == http.StatusOK {
		t.Errorf("a bad cursor: %d %s", r.Status, r.Raw)
	}
}
