package prproj_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// reader is the Reader over the base world, as the server builds it.
func reader(t *testing.T) (*prproj.Reader, *twin) {
	t.Helper()
	w := newTwin(t)
	w.replay(baseEvents(t), nil)
	return prproj.NewReader(w.proj, orgproj.NewReader(w.proj)), w
}

func login(v world.Viewer) prproj.Viewer { return prproj.Viewer(v.Login) }

func mustPull(t *testing.T, r *prproj.Reader, v prproj.Viewer, repo string, n int) prproj.Pull {
	t.Helper()
	p, err := r.Pull(t.Context(), v, repo, n)
	if err != nil {
		t.Fatalf("%s#%d as %q: %v", repo, n, v, err)
	}
	return p
}

// A pull request, and everything on it, is visible exactly when its
// repository is, for every kind of viewer.
func TestVisibilityFollowsTheRepository(t *testing.T) {
	t.Parallel()
	busiest := map[string]int{world.RepoAPI: 3, world.RepoOps: 3, world.RepoBilling: 1, world.RepoDotfiles: 1, world.RepoNotes: 1}
	r, w := reader(t)
	org := orgproj.NewReader(w.proj)
	for _, v := range world.Viewers() {
		for _, repo := range baseRepos() {
			_, repoErr := org.Repo(t.Context(), login(v), repo)
			visible := repoErr == nil
			// The first pull request of every repository.
			p, err := r.Pull(t.Context(), login(v), repo, 1)
			if visible != (err == nil) {
				t.Errorf("%s as %q: repository visible %v, pull request error %v", repo, v.Login, visible, err)
				continue
			}
			if !visible {
				if !errors.Is(err, prproj.ErrNotFound) {
					t.Errorf("%s as %q: %v, want ErrNotFound", repo, v.Login, err)
				}
				owner, _, _ := strings.Cut(repo, "/")
				seer := prproj.Viewer(world.Owner)
				if owner == "frank" {
					seer = prproj.Viewer(world.Frank)
				}
				// The busiest pull request of the repository has the most to hide.
				all := mustPull(t, r, seer, repo, busiest[repo])
				checkHiddenEverywhere(t, r, login(v), all, childrenOf(t, r, seer, all))
				if _, err := r.Pulls(t.Context(), login(v), repo, prproj.PullQuery{Page: projection.PageArgs{Size: 10}}); !errors.Is(err, prproj.ErrNotFound) {
					t.Errorf("%s as %q: listing %v, want ErrNotFound", repo, v.Login, err)
				}
				continue
			}
			if p.Number != 1 || p.Repository.FullName() != repo {
				t.Errorf("%s as %q: got %s#%d", repo, v.Login, p.Repository.FullName(), p.Number)
			}
		}
	}
}

// checkHiddenEverywhere asks for everything on a pull request the viewer can't
// see, by every route, and wants ErrNotFound from each.
func checkHiddenEverywhere(t *testing.T, r *prproj.Reader, v prproj.Viewer, p prproj.Pull, id childIDs) {
	t.Helper()
	ctx := t.Context()
	page := projection.PageArgs{Size: 5}
	type call struct {
		what string
		err  func() error
	}
	errOf := func(_ any, err error) error { return err }
	calls := []call{
		{"PullByID", func() error { return errOf(r.PullByID(ctx, v, p.ID)) }},
		{"Labels", func() error { return errOf(r.Labels(ctx, v, p.IssueID(), prproj.LabelsByCreated, false, page)) }},
		{"Files", func() error { return errOf(r.Files(ctx, v, p.ID, page)) }},
		{"Commits", func() error { return errOf(r.Commits(ctx, v, p.ID, page)) }},
		{"IssueComments", func() error { return errOf(r.IssueComments(ctx, v, p.IssueID(), page)) }},
		{"Reviews", func() error { return errOf(r.Reviews(ctx, v, p.ID, prproj.ReviewQuery{Page: page})) }},
		{"Threads", func() error { return errOf(r.Threads(ctx, v, p.ID, page)) }},
		{"Assignees", func() error { return errOf(r.Assignees(ctx, v, p.IssueID(), page)) }},
		{"ReviewRequests", func() error { return errOf(r.ReviewRequests(ctx, v, p.ID, page)) }},
		{"TeamReviewRequested", func() error { return errOf(r.TeamReviewRequested(ctx, v, p.ID)) }},
		{"TeamEverAsked", func() error { return errOf(r.TeamEverAsked(ctx, v, p.ID)) }},
		{"InTeamsAsked", func() error { return errOf(r.InTeamsAsked(ctx, v, p.ID)) }},
		{"TeamReviewed", func() error { return errOf(r.TeamReviewed(ctx, v, p.ID, "core")) }},
		{"Reactions", func() error {
			return errOf(r.Reactions(ctx, v, p.IssueID(), prdomain.OnIssue, 0, prproj.ReactionQuery{Page: page}))
		}},
		{"ReactionGroups", func() error { return errOf(r.ReactionGroups(ctx, v, p.IssueID(), prdomain.OnIssue, 0)) }},
		{"ViewerReacted", func() error { return errOf(r.ViewerReacted(ctx, v, p.IssueID(), prdomain.OnIssue, 0)) }},
		{"ReviewDecision", func() error { return errOf(r.ReviewDecision(ctx, v, p.ID)) }},
	}
	if p.MergeCommit != nil {
		calls = append(calls,
			call{"Commit", func() error { return errOf(r.Commit(ctx, v, p.RepoID, p.MergeCommit.SHA)) }},
			call{"Parents", func() error { return errOf(r.Parents(ctx, v, p.RepoID, p.MergeCommit.SHA, page)) }})
	}
	// What hangs off the pull request by its own ID.
	if id.comment != 0 {
		calls = append(calls, call{"IssueCommentByID", func() error { return errOf(r.IssueCommentByID(ctx, v, id.comment)) }})
	}
	if id.review != 0 {
		calls = append(calls,
			call{"ReviewByID", func() error { return errOf(r.ReviewByID(ctx, v, id.review)) }},
			call{"ReviewComments", func() error { return errOf(r.ReviewComments(ctx, v, id.review, page)) }})
	}
	if id.thread != 0 {
		calls = append(calls,
			call{"ThreadByID", func() error { return errOf(r.ThreadByID(ctx, v, id.thread)) }},
			call{"ThreadComments", func() error { return errOf(r.ThreadComments(ctx, v, id.thread, page)) }},
			call{"ReviewCommentByID", func() error { return errOf(r.ReviewCommentByID(ctx, v, id.thread)) }})
	}
	for _, c := range calls {
		if err := c.err(); !errors.Is(err, prproj.ErrNotFound) {
			t.Errorf("%s of %s#%d as %q: %v, want ErrNotFound", c.what, p.Repository.FullName(), p.Number, v, err)
		}
	}
}

// childIDs are IDs of a comment, a review and a thread (with its root
// comment) of one pull request, to ask for by ID.
type childIDs struct{ comment, review, thread int64 }

// childrenOf reads some as a viewer who can see the pull request, so the
// IDs asked for are real ones.
func childrenOf(t *testing.T, r *prproj.Reader, owner prproj.Viewer, p prproj.Pull) childIDs {
	t.Helper()
	page := projection.PageArgs{Size: 1}
	var out childIDs
	if cs, err := r.IssueComments(t.Context(), owner, p.IssueID(), page); err != nil {
		t.Fatal(err)
	} else if len(cs.Items) > 0 {
		out.comment = cs.Items[0].ID
	}
	if rs, err := r.Reviews(t.Context(), owner, p.ID, prproj.ReviewQuery{Page: page}); err != nil {
		t.Fatal(err)
	} else if len(rs.Items) > 0 {
		out.review = rs.Items[0].ID
	}
	if ts, err := r.Threads(t.Context(), owner, p.ID, page); err != nil {
		t.Fatal(err)
	} else if len(ts.Items) > 0 {
		out.thread = ts.Items[0].ID
	}
	return out
}

func TestPullRequestListings(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prproj.Viewer(world.Owner)
	list := func(q prproj.PullQuery) []int {
		t.Helper()
		q.Page.Size = 100
		p, err := r.Pulls(ctx, owen, world.RepoAPI, q)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int, 0, len(p.Items))
		for _, x := range p.Items {
			out = append(out, x.Number)
		}
		return out
	}
	all := []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	if got := list(prproj.PullQuery{}); !slices.Equal(got, all) {
		t.Errorf("default order: %v, want oldest first %v", got, all)
	}
	if got := list(prproj.PullQuery{Descending: true}); !slices.Equal(got, []int{12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1}) {
		t.Errorf("descending: %v", got)
	}
	if got := list(prproj.PullQuery{States: []prdomain.State{prdomain.Open}}); !slices.Equal(got, []int{3, 4, 7, 11}) {
		t.Errorf("open: %v", got)
	}
	if got := list(prproj.PullQuery{States: []prdomain.State{prdomain.Closed, prdomain.Merged}}); !slices.Equal(got, []int{1, 2, 5, 6, 8, 9, 10, 12}) {
		t.Errorf("closed and merged: %v", got)
	}
	if got := list(prproj.PullQuery{Base: "release"}); !slices.Equal(got, []int{12}) {
		t.Errorf("base release: %v", got)
	}
	if got := list(prproj.PullQuery{Head: "rework-config"}); !slices.Equal(got, []int{3}) {
		t.Errorf("head: %v", got)
	}
	if got := list(prproj.PullQuery{Labels: []string{"WIP"}}); !slices.Equal(got, []int{4}) {
		t.Errorf("label wip (case-insensitive): %v", got)
	}
	if got := list(prproj.PullQuery{Labels: []string{"wip", "bug"}}); !slices.Equal(got, []int{2, 4, 12}) {
		t.Errorf("two labels keep either: %v", got)
	}
	if got := list(prproj.PullQuery{Labels: []string{}}); len(got) != 0 {
		t.Errorf("an empty list of labels keeps none: %v", got)
	}
}

// By updated time, ties are broken by ID in the order's direction, and an
// ordering the twin doesn't serve is ErrSort.
func TestPullRequestsByUpdated(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prproj.Viewer(world.Owner)
	asc := must(r.Pulls(ctx, owen, world.RepoAPI, prproj.PullQuery{Sort: prproj.SortUpdated, Page: projection.PageArgs{Size: 100}}))(t)
	if len(asc.Items) != 12 {
		t.Fatalf("by updated: %d pull requests", len(asc.Items))
	}
	for i := 1; i < len(asc.Items); i++ {
		a, b := asc.Items[i-1], asc.Items[i]
		if a.UpdatedAt.After(b.UpdatedAt) || (a.UpdatedAt.Equal(b.UpdatedAt) && a.ID > b.ID) {
			t.Errorf("by updated: #%d (%s) before #%d (%s)", a.Number, a.UpdatedAt, b.Number, b.UpdatedAt)
		}
	}
	if _, err := r.Pulls(ctx, owen, world.RepoAPI, prproj.PullQuery{Sort: "reactions"}); !errors.Is(err, orgproj.ErrSort) {
		t.Errorf("an ordering the twin doesn't serve: %v, want ErrSort", err)
	}
}

// What a pull request says of itself, for the busy open one and a merged one.
func TestPullRequestFields(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	alice := prproj.Viewer(world.Alice)

	p := mustPull(t, r, alice, world.RepoAPI, 3)
	if p.Author.Login != world.Alice || p.AuthorAssociation != prproj.AssociationMember || p.State != prdomain.Open || p.IsDraft || p.Locked {
		t.Errorf("acme/api#3: %+v", p)
	}
	if p.HeadBranch != "rework-config" || p.BaseBranch != "main" || p.HeadSHA == "" || p.BaseSHA == "" || p.MergeCommit != nil || p.MergedBy != nil || p.MergedAt != nil || p.ClosedAt != nil {
		t.Errorf("acme/api#3 git: %+v", p)
	}
	if p.Milestone == nil || p.Milestone.Title != "v1.1" || p.Milestone.Creator.Login == "" {
		t.Errorf("acme/api#3 milestone: %+v", p.Milestone)
	}
	if !p.RequiresReview {
		t.Error("acme/api has a review rule on main")
	}
	if known, _ := p.Mergeable(); !known {
		t.Error("an open pull request of the base world has its test merge")
	}
	if p.UpdatedAt.Before(p.CreatedAt) {
		t.Errorf("updated %s before created %s", p.UpdatedAt, p.CreatedAt)
	}

	m := mustPull(t, r, alice, world.RepoAPI, 1)
	if m.State != prdomain.Merged || m.MergeCommit == nil || m.MergedBy == nil || m.MergedAt == nil || m.ClosedAt == nil || !m.ClosedAt.Equal(*m.MergedAt) {
		t.Errorf("acme/api#1 merged: %+v", m)
	}
	if known, _ := m.Mergeable(); known {
		t.Error("a merged pull request is always UNKNOWN (observed)")
	}
	if m.MergeCommit.ParentCount != 2 {
		t.Errorf("the merge commit has %d parents, want 2", m.MergeCommit.ParentCount)
	}

	// The counts are the lengths of the connections.
	for _, repo := range baseRepos() {
		for n := 1; ; n++ {
			pr, err := r.Pull(t.Context(), prproj.Viewer(world.Owner), repo, n)
			if errors.Is(err, prproj.ErrNotFound) && repo != world.RepoNotes && repo != world.RepoDotfiles {
				break
			}
			if errors.Is(err, prproj.ErrNotFound) {
				// frank's repositories are private or not the owner's to read
				pr, err = r.Pull(t.Context(), prproj.Viewer(world.Frank), repo, n)
			}
			if errors.Is(err, prproj.ErrNotFound) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			checkReadCounts(t, r, pr)
		}
	}
}

func checkReadCounts(t *testing.T, r *prproj.Reader, p prproj.Pull) {
	t.Helper()
	ctx := t.Context()
	v := prproj.Viewer(world.Owner)
	if p.Repository.Owner.Login == world.Frank {
		v = prproj.Viewer(world.Frank)
	}
	one := projection.PageArgs{Size: 100}
	name := p.Repository.FullName()
	files := must(r.Files(ctx, v, p.ID, one))(t)
	commits := must(r.Commits(ctx, v, p.ID, one))(t)
	comments := must(r.IssueComments(ctx, v, p.IssueID(), one))(t)
	reviews := must(r.Reviews(ctx, v, p.ID, prproj.ReviewQuery{Page: one}))(t)
	threads := must(r.Threads(ctx, v, p.ID, one))(t)
	var reviewComments, additions, deletions int
	for _, th := range threads.Items {
		cs := must(r.ThreadComments(ctx, v, th.ID, one))(t)
		reviewComments += len(cs.Items)
		if len(cs.Items) == 0 || cs.Items[0].ID != th.ID {
			t.Errorf("%s#%d: thread %d does not start with its root comment", name, p.Number, th.ID)
		}
	}
	for _, f := range files.Items {
		additions += f.Additions
		deletions += f.Deletions
	}
	if files.Total != p.ChangedFiles || len(files.Items) != p.ChangedFiles || additions != p.Additions || deletions != p.Deletions {
		t.Errorf("%s#%d: files %d (%d items, +%d -%d), pull says %d files +%d -%d", name, p.Number, files.Total, len(files.Items), additions, deletions, p.ChangedFiles, p.Additions, p.Deletions)
	}
	if commits.Total != p.Commits || len(commits.Items) != p.Commits {
		t.Errorf("%s#%d: commits %d, pull says %d", name, p.Number, commits.Total, p.Commits)
	}
	if comments.Total != p.Comments || reviews.Total != p.Reviews || reviewComments != p.ReviewComments {
		t.Errorf("%s#%d: comments %d reviews %d review comments %d; pull says %d %d %d", name, p.Number, comments.Total, reviews.Total, reviewComments, p.Comments, p.Reviews, p.ReviewComments)
	}
	// The last commit of the list is the head.
	if n := len(commits.Items); n > 0 && commits.Items[n-1].Commit.SHA != p.HeadSHA {
		t.Errorf("%s#%d: the last commit is %s, the head %s", name, p.Number, commits.Items[n-1].Commit.SHA, p.HeadSHA)
	}
}

// authorAssociation follows the rule in docs/domain-pull-requests.md.
func TestAuthorAssociation(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	owen := prproj.Viewer(world.Owner)
	assoc := func(repo string, n int) prproj.Association {
		t.Helper()
		v := owen
		if strings.HasPrefix(repo, "frank/") {
			v = prproj.Viewer(world.Frank)
		}
		return mustPull(t, r, v, repo, n).AuthorAssociation
	}
	for _, tc := range []struct {
		repo string
		n    int
		want prproj.Association
		why  string
	}{
		{world.RepoAPI, 1, prproj.AssociationMember, "alice is a member of acme"},
		{world.RepoBilling, 1, prproj.AssociationCollaborator, "dave has a direct grant and is no member"},
		{world.RepoDotfiles, 1, prproj.AssociationOwner, "frank owns his repository"},
		{world.RepoNotes, 1, prproj.AssociationOwner, "frank owns his repository"},
	} {
		if got := assoc(tc.repo, tc.n); got != tc.want {
			t.Errorf("%s#%d: %s, want %s (%s)", tc.repo, tc.n, got, tc.want, tc.why)
		}
	}
}

// A comment's and a review's association: erin is a stranger, the App's bot
// has no commits, dana is a member.
func TestCommentAuthorAssociation(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	seen := map[string]prproj.Association{}
	all := projection.PageArgs{Size: 100}
	eachPull(t, r, func(v prproj.Viewer, p prproj.Pull) {
		repo := p.Repository.FullName()
		for _, c := range must(r.IssueComments(t.Context(), v, p.IssueID(), all))(t).Items {
			seen[repo+" "+c.Author.Login] = c.AuthorAssociation
		}
		for _, c := range must(r.Reviews(t.Context(), v, p.ID, prproj.ReviewQuery{Page: all}))(t).Items {
			seen[repo+" "+c.Author.Login] = c.AuthorAssociation
		}
	})
	for key, want := range map[string]prproj.Association{
		"acme/api erin":            prproj.AssociationNone,
		"acme/api dana":            prproj.AssociationMember,
		"acme/api " + world.AppBot: prproj.AssociationNone,
		"acme/billing alice":       prproj.AssociationMember,
		"frank/dotfiles erin":      prproj.AssociationNone,
		"acme/ops dana":            prproj.AssociationMember,
	} {
		if got, ok := seen[key]; !ok || got != want {
			t.Errorf("%s: %q (found %v), want %s", key, got, ok, want)
		}
	}
}

// A review comment's place in the diff: the hunk ends at the commented line,
// and the position indexes the line in the patch, counting later hunk headers.
// eachPull calls f with every pull request of the base world, read by a
// viewer who can see it.
func eachPull(t *testing.T, r *prproj.Reader, f func(v prproj.Viewer, p prproj.Pull)) {
	t.Helper()
	for _, repo := range baseRepos() {
		v := prproj.Viewer(world.Owner)
		if strings.HasPrefix(repo, "frank/") {
			v = prproj.Viewer(world.Frank)
		}
		for n := 1; ; n++ {
			p, err := r.Pull(t.Context(), v, repo, n)
			if errors.Is(err, prproj.ErrNotFound) {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			f(v, p)
		}
	}
}

// must is a reader's result, failing the test on its error. It takes the
// test second so a two-result call fits: must(r.Files(...))(t).
func must[T any](x T, err error) func(*testing.T) T {
	return func(t *testing.T) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
}

// checkInDiff checks that a review comment sits in the diff: its hunk, and
// for a current comment the line of the head's patch at its position.
func checkInDiff(t *testing.T, label string, c prproj.ReviewComment, patches map[string][]string) {
	t.Helper()
	lines := strings.Split(c.DiffHunk, "\n")
	if !strings.HasPrefix(lines[0], "@@ ") || c.OriginalPosition < 1 {
		t.Errorf("%s: hunk %q, original position %d", label, c.DiffHunk, c.OriginalPosition)
	}
	if c.Outdated {
		if c.Position != 1 || c.Line != nil || c.CommitSHA != c.OriginalCommitSHA {
			t.Errorf("%s, outdated: position %d, line %v, commit %s (original %s); want 1, nil, original", label, c.Position, c.Line, c.CommitSHA, c.OriginalCommitSHA)
		}
		return
	}
	// Current: the position indexes the head's patch, and the hunk's last
	// line is that very line.
	patch, ok := patches[c.Path]
	if !ok || c.Position >= len(patch) {
		t.Errorf("%s: no patch line %d of %s", label, c.Position, c.Path)
		return
	}
	if want := lines[len(lines)-1]; patch[c.Position] != want && c.CommitSHA == c.OriginalCommitSHA {
		t.Errorf("%s: patch line %d is %q, the hunk ends %q", label, c.Position, patch[c.Position], want)
	}
	if c.Line == nil {
		t.Errorf("%s: current, with no line", label)
	}
}

func TestReviewCommentsSitInTheDiff(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	checked := 0
	all := projection.PageArgs{Size: 100}
	eachPull(t, r, func(v prproj.Viewer, p prproj.Pull) {
		patches := map[string][]string{}
		for _, f := range must(r.Files(ctx, v, p.ID, all))(t).Items {
			patches[f.Path] = strings.Split(f.Patch, "\n")
		}
		for _, th := range must(r.Threads(ctx, v, p.ID, all))(t).Items {
			for _, c := range must(r.ThreadComments(ctx, v, th.ID, all))(t).Items {
				checked++
				checkInDiff(t, fmt.Sprintf("%s#%d comment %d", p.Repository.FullName(), p.Number, c.ID), c, patches)
			}
		}
	})
	if checked < 8 {
		t.Errorf("only %d review comments checked: the base world has more", checked)
	}
}

// Paging with a three-key cursor (reviews) and with positions (files, labels,
// commits), and what each does when the list changes between pages.
func TestPagingCursors(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	alice := prproj.Viewer(world.Alice)
	p := mustPull(t, r, alice, world.RepoAPI, 3)

	all, err := r.Reviews(ctx, alice, p.ID, prproj.ReviewQuery{Page: projection.PageArgs{Size: 100}})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) < 4 {
		t.Fatalf("acme/api#3 has %d reviews", len(all.Items))
	}
	var got []int64
	after := ""
	for {
		page, err := r.Reviews(ctx, alice, p.ID, prproj.ReviewQuery{Page: projection.PageArgs{Size: 1, After: after}})
		if err != nil {
			t.Fatal(err)
		}
		for _, rv := range page.Items {
			got = append(got, rv.ID)
		}
		c, err := projection.DecodeCursor(page.EndCursor)
		if len(page.Items) > 0 && (err != nil || !c.HasKey || !c.HasKey2 || c.Key != c.Key2) {
			t.Fatalf("review cursor %q: %+v %v, want [submittedAt, createdAt, id]", page.EndCursor, c, err)
		}
		if !page.HasNext {
			break
		}
		after = page.EndCursor
	}
	want := make([]int64, 0, len(all.Items))
	for _, rv := range all.Items {
		want = append(want, rv.ID)
	}
	if !slices.Equal(got, want) {
		t.Errorf("one review at a time: %v, want %v", got, want)
	}
	// Reviews are chronological, ties by ID.
	for i := 1; i < len(all.Items); i++ {
		a, b := all.Items[i-1], all.Items[i]
		if a.SubmittedAt.After(*b.SubmittedAt) || (a.SubmittedAt.Equal(*b.SubmittedAt) && a.ID > b.ID) {
			t.Errorf("reviews out of order: %d (%s) before %d (%s)", a.ID, a.SubmittedAt, b.ID, b.SubmittedAt)
		}
	}
}

// Files page by position, in path order, and a keyed cursor is not a
// position.
func TestFilePositions(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	alice := prproj.Viewer(world.Alice)
	p := mustPull(t, r, alice, world.RepoAPI, 3)
	files := must(r.Files(ctx, alice, p.ID, projection.PageArgs{Size: 1}))(t)
	if files.Total != 2 || files.StartCursor != "MQ" || !files.HasNext || files.HasPrevious {
		t.Errorf("files page: %+v", files)
	}
	// Files are in path order.
	both := must(r.Files(ctx, alice, p.ID, projection.PageArgs{Size: 100}))(t)
	if !slices.IsSortedFunc(both.Items, func(a, b prproj.File) int { return strings.Compare(a.Path, b.Path) }) {
		t.Errorf("files are not in path order: %v", both.Items)
	}
	if _, err := r.Files(ctx, alice, p.ID, projection.PageArgs{Size: 1, After: "garbage!"}); !errors.Is(err, projection.ErrCursor) {
		t.Errorf("a bad cursor: %v, want ErrCursor", err)
	}
	// A keyed cursor is not a position, and the reverse.
	if _, err := r.Reviews(ctx, alice, p.ID, prproj.ReviewQuery{Page: projection.PageArgs{Size: 1, After: "MQ"}}); !errors.Is(err, projection.ErrCursor) {
		t.Errorf("a position cursor on reviews: %v, want ErrCursor", err)
	}
	reviews := must(r.Reviews(ctx, alice, p.ID, prproj.ReviewQuery{Page: projection.PageArgs{Size: 1}}))(t)
	if _, err := r.Files(ctx, alice, p.ID, projection.PageArgs{Size: 1, After: reviews.EndCursor}); !errors.Is(err, projection.ErrCursor) {
		t.Errorf("a review cursor on files: %v, want ErrCursor", err)
	}
}

func TestReactionGroups(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	alice := prproj.Viewer(world.Alice)
	p := mustPull(t, r, alice, world.RepoAPI, 3)
	groups, err := r.ReactionGroups(ctx, alice, p.IssueID(), prdomain.OnIssue, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 8 {
		t.Fatalf("%d groups, want all eight (observed)", len(groups))
	}
	contents := make([]prdomain.Content, 0, len(groups))
	total := 0
	for _, g := range groups {
		contents = append(contents, g.Content)
		total += g.Count
		if (g.Count == 0) != (g.CreatedAt == nil) {
			t.Errorf("%s: count %d, createdAt %v", g.Content, g.Count, g.CreatedAt)
		}
	}
	if !slices.Equal(contents, prproj.ReactionContents()) {
		t.Errorf("group order %v", contents)
	}
	list, err := r.Reactions(ctx, alice, p.IssueID(), prdomain.OnIssue, 0, prproj.ReactionQuery{Page: projection.PageArgs{Size: 100}})
	if err != nil {
		t.Fatal(err)
	}
	if total == 0 || list.Total != total || len(list.Items) != total {
		t.Errorf("the groups count %d, the list %d (%d items)", total, list.Total, len(list.Items))
	}
	// The group's time is its first reaction's.
	for _, g := range groups {
		if g.Count == 0 {
			continue
		}
		var first *prproj.Reaction
		for i, rc := range list.Items {
			if rc.Content == g.Content && (first == nil || rc.CreatedAt.Before(first.CreatedAt)) {
				first = &list.Items[i]
			}
		}
		if first == nil || !first.CreatedAt.Equal(*g.CreatedAt) {
			t.Errorf("%s: group time %v, first reaction %v", g.Content, g.CreatedAt, first)
		}
	}
	// A filter by content.
	for _, g := range groups {
		one, err := r.Reactions(ctx, alice, p.IssueID(), prdomain.OnIssue, 0, prproj.ReactionQuery{Page: projection.PageArgs{Size: 100}, Content: g.Content})
		if err != nil {
			t.Fatal(err)
		}
		if one.Total != g.Count {
			t.Errorf("%s: filtered %d, group %d", g.Content, one.Total, g.Count)
		}
	}
}

// The base world's reviewDecisions, from its stories (docs/base-world.md):
// acme/api's rule on main counts bob's approvals but not dana's, and the
// push after bob's approval of api#3 made it stale. Without a rule the
// decision is null until a verdict.
func TestBaseWorldReviewDecisions(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prproj.Viewer(world.Owner)
	for _, c := range []struct {
		repo   string
		number int
		want   string
	}{
		{world.RepoAPI, 3, prproj.DecisionReviewRequired},   // bob's approval stale, dana's doesn't count
		{world.RepoAPI, 4, prproj.DecisionReviewRequired},   // a draft nobody reviewed
		{world.RepoAPI, 5, prproj.DecisionChangesRequested}, // closed with bob's change request
		{world.RepoAPI, 9, prproj.DecisionApproved},         // bob's change request dismissed, then his approval
		{world.RepoOps, 2, prproj.DecisionApproved},         // no rule: bob's approval is the verdict
		{world.RepoBilling, 1, "null"},                      // no rule, only comments
	} {
		p := mustPull(t, r, owen, c.repo, c.number)
		got, err := r.ReviewDecision(ctx, owen, p.ID)
		if err != nil {
			t.Fatal(err)
		}
		gotS := "null"
		if got != nil {
			gotS = *got
		}
		if gotS != c.want {
			t.Errorf("%s#%d: %s, want %s", c.repo, c.number, gotS, c.want)
		}
	}
}

func TestCommitsAndIdentities(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prproj.Viewer(world.Owner)
	// acme/api#9 has a commit authored by an email that maps to no account.
	p := mustPull(t, r, owen, world.RepoAPI, 9)
	cs, err := r.Commits(ctx, owen, p.ID, projection.PageArgs{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	var unmapped, mapped int
	for _, c := range cs.Items {
		if c.Commit.Author.User == nil {
			unmapped++
		} else {
			mapped++
		}
		if c.Commit.Author.At.IsZero() || len(c.Commit.SHA) != 40 {
			t.Errorf("commit %+v", c.Commit)
		}
	}
	if unmapped != 1 || mapped < 3 {
		t.Errorf("acme/api#9: %d commits with no account, %d with one", unmapped, mapped)
	}
	// acme/api#10 has old commit dates: they are the commits' own, not the clock's.
	old := mustPull(t, r, owen, world.RepoAPI, 10)
	cs, err = r.Commits(ctx, owen, old.ID, projection.PageArgs{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	if cs.Items[0].Commit.Author.At.Year() != 2024 {
		t.Errorf("acme/api#10 first commit dated %s, want 2024", cs.Items[0].Commit.Author.At)
	}
	// A merge commit has two parents, in order, by position.
	m := mustPull(t, r, owen, world.RepoAPI, 1)
	parents, err := r.Parents(ctx, owen, m.RepoID, m.MergeCommit.SHA, projection.PageArgs{Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if parents.Total != 2 || len(parents.Items) != 1 || parents.StartCursor != "MQ" || !parents.HasNext {
		t.Errorf("parents page: %+v", parents)
	}
	if _, err := r.Commit(ctx, owen, m.RepoID, strings.Repeat("0", 40)); !errors.Is(err, prproj.ErrNotFound) {
		t.Errorf("a commit that isn't there: %v", err)
	}
}

// MEMBER needs a membership the viewer can see: alice's is public, dana's
// concealed, so only acme's members read dana as MEMBER (observed for an
// anonymous viewer: COLLABORATOR for a concealed member with a grant).
func TestAuthorAssociationHidesConcealedMembership(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	all := projection.PageArgs{Size: 100}
	byViewer := func(v prproj.Viewer) map[string]prproj.Association {
		out := map[string]prproj.Association{}
		for n := 1; ; n++ {
			p, err := r.Pull(t.Context(), v, world.RepoAPI, n)
			if err != nil {
				break
			}
			out["pull "+p.Author.Login] = p.AuthorAssociation
			for _, c := range must(r.IssueComments(t.Context(), v, p.IssueID(), all))(t).Items {
				out[c.Author.Login] = c.AuthorAssociation
			}
		}
		return out
	}
	for _, tc := range []struct {
		viewer     prproj.Viewer
		danaMember bool
	}{
		{prproj.Viewer(world.Bob), true},
		{prproj.Viewer(world.Erin), false},
		{"", false},
	} {
		seen := byViewer(tc.viewer)
		if seen["pull alice"] != prproj.AssociationMember {
			t.Errorf("%q: alice %q, want MEMBER (her membership is public)", tc.viewer, seen["pull alice"])
		}
		if got, ok := seen["dana"]; !ok || (got == prproj.AssociationMember) != tc.danaMember {
			t.Errorf("%q: dana %q (found %v), MEMBER %v", tc.viewer, got, ok, tc.danaMember)
		}
	}
}

// closed_by is who closed or merged a pull request, for every pull request
// of the base world (card 026); and the issue list's creator and since.
func TestClosedByAndIssueFilters(t *testing.T) {
	t.Parallel()
	r, _ := reader(t)
	ctx := t.Context()
	owen := prproj.Viewer(world.Owner)
	all := projection.PageArgs{Size: 100}
	pulls := must(r.Pulls(ctx, owen, world.RepoAPI, prproj.PullQuery{Page: all}))(t)
	for _, p := range pulls.Items {
		switch {
		case p.State == prdomain.Open && p.ClosedBy != nil:
			t.Errorf("#%d is open, closed by %s", p.Number, p.ClosedBy.Login)
		case p.State == prdomain.Merged && (p.ClosedBy == nil || p.MergedBy == nil || p.ClosedBy.Login != p.MergedBy.Login):
			t.Errorf("#%d: closed by %v, merged by %v", p.Number, p.ClosedBy, p.MergedBy)
		case p.State == prdomain.Closed && p.ClosedBy == nil:
			t.Errorf("#%d is closed by no one", p.Number)
		}
	}
	creator := must(r.Pulls(ctx, owen, world.RepoAPI, prproj.PullQuery{Page: all, Creator: world.Bob, Since: &pulls.Items[0].CreatedAt}))(t)
	for _, p := range creator.Items {
		if p.Author.Login != world.Bob || p.UpdatedAt.Before(pulls.Items[0].CreatedAt) {
			t.Errorf("creator and since: #%d by %s updated %s", p.Number, p.Author.Login, p.UpdatedAt)
		}
	}
}
