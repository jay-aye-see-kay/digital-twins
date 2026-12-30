package prdb_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// The reads card 019 added for REST (docs/rest-pull-requests.md).

// everything is a window holding every row of the base world's lists.
func everything() statedb.PageArgs { return statedb.PageArgs{Size: 1000} }

// A repository's comments are its pull requests' comments, by ID, and the
// query's order and since apply across them.
func TestRepositoryComments(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prdb.Viewer(world.Owner)
	// Every issue's comments, plain issues' and pull requests'.
	issues, err := r.Issues(ctx, owen, world.RepoAPI, prdb.PullQuery{Page: everything()})
	if err != nil {
		t.Fatal(err)
	}
	var want []int64
	for _, is := range issues.Items {
		cs, err := r.IssueCommentsOf(ctx, owen, is.ID, prdb.CommentQuery{Page: everything()})
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cs.Items {
			want = append(want, c.ID)
		}
	}
	slices.Sort(want)
	repoIDs := func(q prdb.CommentQuery) []int64 {
		t.Helper()
		q.Page = everything()
		cs, err := r.RepoIssueComments(ctx, owen, world.RepoAPI, q)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int64, 0, len(cs.Items))
		for _, c := range cs.Items {
			out = append(out, c.ID)
		}
		return out
	}
	if got := repoIDs(prdb.CommentQuery{}); len(want) < 3 || !slices.Equal(got, want) {
		t.Fatalf("by ID: %v, want %v", got, want)
	}
	desc := slices.Clone(want)
	slices.Reverse(desc)
	if got := repoIDs(prdb.CommentQuery{Descending: true}); !slices.Equal(got, desc) {
		t.Errorf("descending: %v", got)
	}

	if _, err := r.RepoIssueComments(ctx, owen, world.RepoAPI, prdb.CommentQuery{Page: everything(), Sort: "bogus"}); err == nil {
		t.Error("an unknown sort is an error, not a default")
	}
	for _, repo := range []string{world.RepoOps, "acme/missing"} {
		if _, err := r.RepoIssueComments(ctx, prdb.Viewer(world.Erin), repo, prdb.CommentQuery{Page: everything()}); !errors.Is(err, prdb.ErrNotFound) {
			t.Errorf("%s as a non-member: %v", repo, err)
		}
		if _, err := r.RepoReviewComments(ctx, prdb.Viewer(world.Erin), repo, prdb.CommentQuery{Page: everything()}); !errors.Is(err, prdb.ErrNotFound) {
			t.Errorf("%s review comments as a non-member: %v", repo, err)
		}
	}
}

// since is inclusive at the second, and a fraction rounds up to the next.
func TestCommentsSince(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	owen := prdb.Viewer(world.Owner)
	list := func(since *time.Time) []prdb.IssueComment {
		t.Helper()
		cs, err := r.RepoIssueComments(t.Context(), owen, world.RepoAPI, prdb.CommentQuery{Page: everything(), Since: since})
		if err != nil {
			t.Fatal(err)
		}
		return cs.Items
	}
	all := list(nil)
	times := make([]time.Time, 0, len(all))
	for _, c := range all {
		times = append(times, c.UpdatedAt)
	}
	slices.SortFunc(times, func(a, b time.Time) int { return a.Compare(b) })
	at := times[len(times)/2]
	count := func(strict bool) int {
		n := 0
		for _, u := range times {
			if u.After(at) || (!strict && u.Equal(at)) {
				n++
			}
		}
		return n
	}
	if got := list(&at); len(got) != count(false) {
		t.Errorf("since %s: %d, want %d", at, len(got), count(false))
	}
	frac := at.Add(500 * time.Millisecond)
	if got := list(&frac); len(got) != count(true) {
		t.Errorf("since %s: %d, want %d", frac, len(got), count(true))
	}
}

// Review comments by update time are ordered by updated_at, then ID.
func TestReviewCommentsByUpdated(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	owen := prdb.Viewer(world.Owner)
	for _, desc := range []bool{false, true} {
		cs, err := r.RepoReviewComments(t.Context(), owen, world.RepoAPI, prdb.CommentQuery{Page: everything(), Sort: prdb.CommentsByUpdated, Descending: desc})
		if err != nil {
			t.Fatal(err)
		}
		if len(cs.Items) < 3 {
			t.Fatalf("acme/api has review comments: %d", len(cs.Items))
		}
		ok := slices.IsSortedFunc(cs.Items, func(a, b prdb.ReviewComment) int {
			d := a.UpdatedAt.Compare(b.UpdatedAt)
			if d == 0 {
				d = int(a.ID - b.ID)
			}
			if desc {
				return -d
			}
			return d
		})
		if !ok {
			t.Errorf("descending %v: not by updated_at, then ID", desc)
		}
	}
}

// What REST's commits, files and milestones carry beyond GraphQL's reads.
func TestRESTChildFields(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prdb.Viewer(world.Owner)
	p := mustPull(t, r, owen, world.RepoAPI, 9)
	cs, err := r.Commits(ctx, owen, p.ID, everything())
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range cs.Items {
		if len(c.Commit.TreeSHA) != 40 || len(c.Commit.ParentSHAs) != c.Commit.ParentCount {
			t.Errorf("commit %d: tree %q, parents %v of %d", i, c.Commit.TreeSHA, c.Commit.ParentSHAs, c.Commit.ParentCount)
		}
		if i > 0 && c.Commit.ParentSHAs[0] != cs.Items[i-1].Commit.SHA {
			t.Errorf("commit %d's first parent is not commit %d", i, i-1)
		}
	}
	for _, n := range []int{1, 3, 9} {
		pr := mustPull(t, r, owen, world.RepoAPI, n)
		fs, err := r.Files(ctx, owen, pr.ID, everything())
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range fs.Items {
			if len(f.BlobSHA) != 40 {
				t.Errorf("#%d %s: blob %q", n, f.Path, f.BlobSHA)
			}
		}
	}

	// A milestone counts its issues by state, plain issues and pull
	// requests, merged as closed.
	m := mustPull(t, r, owen, world.RepoAPI, 3).Milestone
	if m == nil {
		t.Fatal("acme/api#3 has a milestone (base world)")
	}
	all, err := r.Issues(ctx, owen, world.RepoAPI, prdb.PullQuery{Page: everything()})
	if err != nil {
		t.Fatal(err)
	}
	var open, closed int
	for _, q := range all.Items {
		if q.Milestone == nil || q.Milestone.ID != m.ID {
			continue
		}
		if q.State == prdomain.Open {
			open++
		} else {
			closed++
		}
	}
	if m.OpenIssues != open || m.ClosedIssues != closed || open+closed == 0 {
		t.Errorf("milestone %q: %d open, %d closed; want %d, %d", m.Title, m.OpenIssues, m.ClosedIssues, open, closed)
	}
}
