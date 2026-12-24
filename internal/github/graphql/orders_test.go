package graphql

import (
	"cmp"
	"encoding/base64"
	"fmt"
	"slices"
	"testing"
)

// The orders captured in pr-orders (card 035, docs/graphql-pull-requests.md):
// pullRequests(orderBy: COMMENTS) and PullRequest.comments(orderBy:
// UPDATED_AT).

// byCommentCount is acme/api's pull request numbers by their issue comment
// count, ties by ID (the default order), checking the base world can tell
// that from the ID order and from a count that takes in review comments.
func byCommentCount(t *testing.T, f *fixture) []string {
	t.Helper()
	type pr struct {
		number           string
		comments, review float64
	}
	r := f.ask("alice", `{ `+apiPRs+`(first: 100) { nodes { number comments { totalCount } totalCommentsCount } } } }`)
	nodes := arr(lookup(r.Data, "repository", "pullRequests", "nodes"))
	all := make([]pr, 0, len(nodes)) // by ID
	for _, n := range nodes {
		c := num(lookup(n, "comments", "totalCount"))
		all = append(all, pr{keyString(lookup(n, "number")), c, num(lookup(n, "totalCommentsCount")) - c})
	}
	slices.SortStableFunc(all, func(a, b pr) int { return cmp.Compare(a.comments, b.comments) })
	out := make([]string, 0, len(all))
	for _, p := range all {
		out = append(out, p.number)
	}
	if !slices.ContainsFunc(all, func(p pr) bool { return p.review > 0 }) || slices.Equal(out, numbers(f, "alice", "")) {
		t.Fatalf("the base world needs other comments and an order that isn't the ID's: %+v", all)
	}
	return out
}

// TestPullRequestsByComments: by the issue comment count, ties by ID in the
// direction.
func TestPullRequestsByComments(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	asc := byCommentCount(t, f)
	desc := slices.Clone(asc)
	slices.Reverse(desc)
	if got := numbers(f, "alice", `, orderBy: {field: COMMENTS, direction: ASC}`); !slices.Equal(got, asc) {
		t.Errorf("ASC: %v, want %v", got, asc)
	}
	if got := numbers(f, "bob", `, orderBy: {field: COMMENTS, direction: DESC}`); !slices.Equal(got, desc) {
		t.Errorf("DESC: %v, want %v", got, desc)
	}
	if got := numbers(f, "alice", `, orderBy: {field: COMMENTS, direction: DESC}, states: [OPEN]`); len(got) != 4 {
		t.Errorf("filtered: %v", got)
	}
}

// TestPullRequestsByCommentsCursors: [null, id] cursors, which page to
// nothing, as GitHub's.
func TestPullRequestsByCommentsCursors(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	asc := byCommentCount(t, f)
	const page = `query($o: IssueOrder!, $after: String, $before: String, $last: Int, $first: Int) { repository(owner: "acme", name: "api") {
		pullRequests(first: $first, last: $last, orderBy: $o, after: $after, before: $before) { totalCount
		pageInfo { hasNextPage hasPreviousPage startCursor endCursor } nodes { number } } } }`
	created := str(lookup(f.ask("alice", `{ `+apiPRs+`(first: 1, orderBy: {field: CREATED_AT, direction: ASC}) { pageInfo { endCursor } } } }`).Data,
		"repository", "pullRequests", "pageInfo", "endCursor"))
	for _, dir := range []string{"ASC", "DESC"} {
		o := map[string]any{"field": "COMMENTS", "direction": dir}
		r := f.askVars("alice", page, map[string]any{"o": o, "first": 3})
		end := str(lookup(r.Data, "repository", "pullRequests", "pageInfo", "endCursor"))
		if raw, err := base64.URLEncoding.DecodeString(end); err != nil || len(raw) < 12 || string(raw[:12]) != "cursor:v2:\x92\xc0" {
			t.Errorf("%s: cursor %q (%q), want [null, id]", dir, end, raw)
		}
		if !flag(lookup(r.Data, "repository", "pullRequests", "pageInfo", "hasNextPage")) {
			t.Errorf("%s: first page has no next: %s", dir, r.Raw)
		}
		// GitHub's next page, after a cursor without the count: nothing.
		for _, vars := range []map[string]any{{"o": o, "first": 3, "after": end}, {"o": o, "last": 3, "before": end}} {
			f.askVars("alice", page, vars).want(t, `{"repository":{"pullRequests":{"totalCount":12,
				"pageInfo":{"hasNextPage":false,"hasPreviousPage":false,"startCursor":null,"endCursor":null},"nodes":[]}}}`)
		}
		// A cursor of another ordering isn't one of these.
		if r := f.askVars("alice", page, map[string]any{"o": o, "first": 3, "after": created}); len(r.Errors) != 1 || str(r.Errors[0]["type"]) != "INVALID_CURSOR_ARGUMENTS" {
			t.Errorf("%s after a CREATED_AT cursor: %s", dir, r.Raw)
		}
		// The last page without a cursor is the order's end.
		last := arr(lookup(f.askVars("alice", page, map[string]any{"o": o, "last": 2}).Data, "repository", "pullRequests", "nodes"))
		got := make([]string, 0, len(last))
		for _, n := range last {
			got = append(got, keyString(lookup(n, "number")))
		}
		want := asc[len(asc)-2:]
		if dir == "DESC" {
			want = []string{asc[1], asc[0]}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s last 2: %v, want %v", dir, got, want)
		}
	}
}

// issueComment is a comment's databaseId and updatedAt.
type issueComment struct {
	id      float64
	updated string
}

// commentPage reads a page of pull request n's comments.
func commentPage(t *testing.T, f *fixture, n, size int, args string) (out []issueComment, next bool, end string) {
	t.Helper()
	const q = `{ repository(owner: "acme", name: "api") { pullRequest(number: %d) {
		comments(first: %d%s) { totalCount pageInfo { hasNextPage endCursor } edges { cursor node { databaseId updatedAt } } } } } }`
	r := f.ask("alice", fmt.Sprintf(q, n, size, args))
	if len(r.Errors) != 0 {
		t.Fatal(r.Raw)
	}
	c := lookup(r.Data, "repository", "pullRequest", "comments")
	for _, e := range arr(lookup(c, "edges")) {
		out = append(out, issueComment{num(lookup(e, "node", "databaseId")), str(lookup(e, "node", "updatedAt"))})
	}
	return out, flag(lookup(c, "pageInfo", "hasNextPage")), str(lookup(c, "pageInfo", "endCursor"))
}

// TestCommentsByUpdated: a pull request's comments by updatedAt, paged with
// [updatedAt, id] cursors. Ties are internal/world's TestOrdersOnTies.
func TestCommentsByUpdated(t *testing.T) {
	t.Parallel()
	f := readBase(t)
	checked := false
	for n := 1; n <= 12; n++ {
		byID, _, _ := commentPage(t, f, n, 100, "")
		if len(byID) < 2 {
			continue
		}
		checked = true
		for _, dir := range []string{"ASC", "DESC"} {
			want := slices.Clone(byID)
			slices.SortStableFunc(want, func(a, b issueComment) int { return cmp.Compare(a.updated, b.updated) })
			if dir == "DESC" {
				slices.Reverse(want)
			}
			order := fmt.Sprintf(", orderBy: {field: UPDATED_AT, direction: %s}", dir)
			if all, _, _ := commentPage(t, f, n, 100, order); !slices.Equal(all, want) {
				t.Errorf("#%d %s: %v, want %v", n, dir, all, want)
			}
			if paged := commentsInPages(t, f, n, order); !slices.Equal(paged, want) {
				t.Errorf("#%d %s in pages of 1: %v, want %v", n, dir, paged, want)
			}
		}
	}
	if !checked {
		t.Fatal("no pull request with two comments")
	}
}

// commentsInPages walks pull request n's comments one to a page, checking
// each cursor is [updatedAt, id].
func commentsInPages(t *testing.T, f *fixture, n int, order string) []issueComment {
	t.Helper()
	var paged []issueComment
	for after := ""; ; {
		page, next, end := commentPage(t, f, n, 1, order+after)
		paged = append(paged, page...)
		if !next {
			return paged
		}
		if raw, err := base64.URLEncoding.DecodeString(end); err != nil || len(raw) < 12 || string(raw[:12]) != "cursor:v2:\x92\xb4" {
			t.Fatalf("#%d: cursor %q, want [updatedAt, id]", n, raw)
		}
		after = fmt.Sprintf(", after: %q", end)
	}
}
