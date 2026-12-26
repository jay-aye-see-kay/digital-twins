package prproj_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
)

// TestMemoAnswersAsAFreshRead checks that with a Memo, a review comment read
// again is what a read without one gives: in the same state, after an event
// changes it, after the read clock moves, and for a viewer who can't see it.
func TestMemoAnswersAsAFreshRead(t *testing.T) {
	t.Parallel()
	r, w := reader(t)
	owner := prproj.Viewer(world.Owner)
	c := firstReviewComment(t, r, owner, world.RepoOps)
	ctx := t.Context()
	memo := prproj.WithMemo(ctx)

	same := func(label string, v prproj.Viewer) prproj.ReviewComment {
		t.Helper()
		want, wantErr := r.ReviewCommentByID(ctx, v, c.ID)
		for range 2 {
			got, err := r.ReviewCommentByID(memo, v, c.ID)
			if fmt.Sprint(err) != fmt.Sprint(wantErr) || !reflect.DeepEqual(got, want) {
				t.Fatalf("%s, as %s: with a memo %+v, %v; without %+v, %v", label, v, got, err, want, wantErr)
			}
		}
		return want
	}
	before := same("the same state", owner)

	last := w.log.Events()[len(w.log.Events())-1].At
	if _, err := w.log.Append(eventlog.Draft{Actor: before.Author.Login, At: last.Add(time.Hour), Payload: prdomain.ReviewCommentEdited{
		Repo: world.RepoOps, Number: c.Number, Comment: c.ID, Body: "edited for the memo",
	}}); err != nil {
		t.Fatal(err)
	}
	if after := same("after an edit", owner); after.Body != "edited for the memo" {
		t.Errorf("after an edit the body is %q", after.Body)
	}
	w.now = last.Add(48 * time.Hour)
	same("after the clock moves", owner)
	if _, err := r.ReviewCommentByID(memo, prproj.Viewer(world.Erin), c.ID); !errors.Is(err, prproj.ErrNotFound) {
		t.Errorf("a non-member read a private repository's comment the owner had read: %v", err)
	}
	same("a non-member", prproj.Viewer(world.Erin))
}

// firstReviewComment is the first review comment of the first pull request
// in repo that has one.
func firstReviewComment(t *testing.T, r *prproj.Reader, v prproj.Viewer, repo string) prproj.ReviewComment {
	t.Helper()
	page := projection.PageArgs{Size: 100}
	for n := 1; n <= 50; n++ {
		p, err := r.Pull(t.Context(), v, repo, n)
		if err != nil {
			continue
		}
		ts, err := r.Threads(t.Context(), v, p.ID, page)
		if err != nil {
			t.Fatal(err)
		}
		for _, th := range ts.Items {
			cs, err := r.ThreadComments(t.Context(), v, th.ID, page)
			if err != nil {
				t.Fatal(err)
			}
			if len(cs.Items) > 0 {
				return cs.Items[0]
			}
		}
	}
	t.Fatalf("no review comment in %s", repo)
	return prproj.ReviewComment{}
}

// TestPreloadedCommitsAreAsRead: what PreloadCommits leaves for Commit is what Commit
// reads, for the heads of every workflow run, and is another viewer's to read for
// themselves.
func TestPreloadedCommitsAreAsRead(t *testing.T) {
	t.Parallel()
	r, w := reader(t)
	repo := repoID(t, w, world.RepoAPI)
	runs, err := r.WorkflowRuns(t.Context(), world.Owner, repo, prproj.WorkflowRunFilter{}, false, projection.PageArgs{Size: 100})
	if err != nil || len(runs.Items) == 0 {
		t.Fatalf("%d runs: %v", len(runs.Items), err)
	}
	memo := prproj.WithMemo(t.Context())
	if err := r.PreloadCommits(memo, world.Owner, repo, runs.Items); err != nil {
		t.Fatal(err)
	}
	for _, run := range runs.Items {
		want, err := r.Commit(t.Context(), world.Owner, repo, run.HeadSHA)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := r.Commit(memo, world.Owner, repo, run.HeadSHA); err != nil || !reflect.DeepEqual(got, want) || len(got.ParentSHAs) == 0 {
			t.Errorf("preloaded %+v, %v\n     read %+v", got, err, want)
		}
		if got, err := r.Commit(memo, world.Erin, repo, run.HeadSHA); err != nil || got.SHA != run.HeadSHA {
			t.Errorf("another viewer: %+v, %v", got, err)
		}
	}
}
