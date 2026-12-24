package rest

import (
	"cmp"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The pulls sorts and the deep-page cap captured in pr-orders (card 035,
// docs/rest-pull-requests.md).

// TestPullsPopularity: popularity is by the issue comment count (not review
// comments), then by number (ID) in the same direction, ascending by default.
func TestPullsPopularity(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	type pr struct{ number, comments, reviewComments int }
	byNumber := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=all&direction=asc&per_page=100"))
	all := make([]pr, 0, len(byNumber))
	for _, n := range byNumber {
		p := f.get(alice, fmt.Sprintf("/repos/acme/api/pulls/%d", n)).object(t)
		all = append(all, pr{n, num(t, p, "comments"), num(t, p, "review_comments")})
	}
	byComments := slices.Clone(all)
	slices.SortStableFunc(byComments, func(a, b pr) int { return cmp.Compare(a.comments, b.comments) }) // numbers ascending already
	want := make([]int, 0, len(byComments))
	distinct := map[int]bool{}
	for _, p := range byComments {
		want = append(want, p.number)
		distinct[p.comments] = true
	}
	if len(distinct) < 2 || len(distinct) == len(all) {
		t.Fatalf("the base world needs both different comment counts and ties: %+v", all)
	}
	if !slices.ContainsFunc(all, func(p pr) bool { return p.reviewComments > 0 }) {
		t.Fatalf("the base world needs review comments, to show they don't count: %+v", all)
	}
	reversed := slices.Clone(want)
	slices.Reverse(reversed)
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"sort=popularity", want}, // ascending by default (captured: page 2 without a direction)
		{"sort=popularity&direction=asc", want},
		{"sort=popularity&direction=desc", reversed},
	} {
		if got := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=all&per_page=100&"+tc.query)); !slices.Equal(got, tc.want) {
			t.Errorf("?%s: %v, want %v", tc.query, got, tc.want)
		}
	}
	// Paged with page numbers, as the other sorts.
	var paged []int
	for page := 1; page <= 5; page++ {
		paged = append(paged, numbers(t, f.get(alice, fmt.Sprintf("/repos/acme/api/pulls?state=all&sort=popularity&per_page=3&page=%d", page)))...)
	}
	if !slices.Equal(paged, want) {
		t.Errorf("popularity in pages of 3: %v, want %v", paged, want)
	}
}

// TestPullsLongRunning: long-running orders closed pull requests by
// created_at, then number, ascending by default (captured); a list that
// could hold an open one answers 501 (believed, card 136).
func TestPullsLongRunning(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	created := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=all&sort=created&direction=asc&per_page=100"))
	closed := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=closed&sort=created&direction=asc&per_page=100"))
	closedDesc := slices.Clone(closed)
	slices.Reverse(closedDesc)
	if len(closed) < 2 || len(closed) == len(created) {
		t.Fatalf("the base world needs closed and open pull requests: %v of %v", closed, created)
	}
	for _, tc := range []struct {
		query string
		want  []int
	}{
		{"sort=long-running", closed},
		{"sort=long-running&direction=desc", closedDesc},
	} {
		if got := numbers(t, f.get(alice, "/repos/acme/api/pulls?state=closed&per_page=100&"+tc.query)); !slices.Equal(got, tc.want) {
			t.Errorf("?%s: %v, want %v", tc.query, got, tc.want)
		}
	}
	for _, state := range []string{"all", "open"} {
		if r := f.get(alice, "/repos/acme/api/pulls?sort=long-running&state="+state); r.Status != http.StatusNotImplemented {
			t.Errorf("long-running with state=%s: %d", state, r.Status)
		}
	}
	if r := f.get(alice, "/repos/acme/api/pulls?sort=long-running&state=open&base=no-such-branch"); r.Status != http.StatusOK {
		t.Errorf("long-running with no open pull request to keep: %d", r.Status)
	}
}

// TestDeepPageCap: the repository's issue comments page no further than row
// 30000 (captured on cli/cli): a page that starts there is GitHub's 422,
// however few rows there are (believed); pulls have no such cap.
func TestDeepPageCap(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	for _, q := range []string{"per_page=1&page=30001", "per_page=1&page=100000", "per_page=100&page=301", "page=1001", "per_page=7&page=4287"} {
		r := f.get(alice, "/repos/acme/api/issues/comments?"+q)
		if r.Status != http.StatusUnprocessableEntity || !strings.Contains(r.Raw, `"message":"In order to keep the API fast for everyone, pagination is limited for this resource."`) ||
			!strings.Contains(r.Raw, `"documentation_url":"https://docs.github.com/v3/#pagination"`) || !strings.Contains(r.Raw, `"status":"422"`) {
			t.Errorf("?%s: %d %s", q, r.Status, r.Raw)
		}
	}
	for _, q := range []string{"per_page=1&page=30000", "per_page=100&page=300", "per_page=7&page=4286"} {
		if r := f.get(alice, "/repos/acme/api/issues/comments?"+q); r.Status != http.StatusOK || r.Raw != "[]" {
			t.Errorf("?%s: %d %s", q, r.Status, r.Raw)
		}
	}
	if r := f.get(alice, "/repos/acme/api/pulls?state=all&per_page=100&page=1000"); r.Status != http.StatusOK || r.Raw != "[]" {
		t.Errorf("pulls page 1000: %d %s", r.Status, r.Raw)
	}
}

// TestDeepPageWindow: the window and the Link header of a list longer than
// the cap, as cli/cli's: page 1's last link is the cap's page, the cap's page
// has no next or last, and the page that crosses the cap stops at it.
func TestDeepPageWindow(t *testing.T) {
	t.Parallel()
	const base = "https://api.github.com"
	const path = "/repositories/212613049/issues/comments"
	const total = 33544 // more than the cap
	u := func(query, rel string) string { return "<" + base + path + "?" + query + `>; rel="` + rel + `"` }
	for _, tc := range []struct {
		query        string
		p            pagination
		offset, size int
		link         string
	}{
		{"per_page=1", pagination{1, 1}, 0, 1, u("per_page=1&page=2", "next") + ", " + u("per_page=1&page=30000", "last")},
		{"per_page=100", pagination{1, 100}, 0, 100, u("per_page=100&page=2", "next") + ", " + u("per_page=100&page=300", "last")},
		{"per_page=1&page=30000", pagination{30000, 1}, 29999, 1, u("per_page=1&page=29999", "prev") + ", " + u("per_page=1&page=1", "first")},
		{"per_page=7&page=4286", pagination{4286, 7}, 29995, 5, u("per_page=7&page=4285", "prev") + ", " + u("per_page=7&page=1", "first")},
	} {
		x := &exchange{api: base, rawQuery: tc.query}
		a, err := x.deepPage(tc.p)
		if err != nil || a.Offset != tc.offset || a.Size != tc.size {
			t.Errorf("%s: %+v, %v", tc.query, a, err)
		}
		if got := x.link(path, tc.p, min(total, deepPageLimit)); got != tc.link {
			t.Errorf("%s: Link\n%s, want\n%s", tc.query, got, tc.link)
		}
	}
	x := &exchange{}
	if _, err := x.deepPage(pagination{30001, 1}); err == nil || x.problem.status != http.StatusUnprocessableEntity {
		t.Errorf("page 30001: %v %+v", err, x.problem)
	}
}
