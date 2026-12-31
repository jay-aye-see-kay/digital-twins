package prdb_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/consistency"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/world"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// read is what a read gave.
type read struct {
	what string
	got  any
	err  string
}

func (r read) String() string {
	b, err := json.Marshal(r.got)
	return fmt.Sprintf("%s: %s %v %s", r.what, b, err, r.err)
}

// everyRead makes the reads that a request makes over and over, each of all that the viewer
// can see.
func everyRead(ctx context.Context, r *prdb.Reader, v prdb.Viewer) []read {
	var out []read
	say := func(what string, got any, err error) { out = append(out, read{what, got, fmt.Sprint(err)}) }
	page := statedb.PageArgs{Size: 100}
	for _, repo := range baseRepos() {
		issues, err := r.Issues(ctx, v, repo, prdb.PullQuery{Page: page})
		say(repo+" issues", issues, err)
		stones, err := r.RepoMilestones(ctx, v, repo, prdb.MilestoneQuery{}, page)
		say(repo+" milestones", stones, err)
		pulls, err := r.Pulls(ctx, v, repo, prdb.PullQuery{Page: page})
		say(repo+" pulls", pulls, err)
		for _, p := range pulls.Items {
			what := fmt.Sprintf("%s#%d", repo, p.Number)
			one, err := r.Pull(ctx, v, repo, p.Number)
			say(what, one, err)
			one, err = r.PullByID(ctx, v, p.ID)
			say(what+" by ID", one, err)
			reviews, err := r.Reviews(ctx, v, p.ID, prdb.ReviewQuery{Page: page})
			say(what+" reviews", reviews, err)
			commits, err := r.Commits(ctx, v, p.ID, page)
			say(what+" commits", commits, err)
			head, err := r.Commit(ctx, v, p.RepoID, p.HeadSHA)
			say(what+" head", head, err)
			parents, err := r.Parents(ctx, v, p.RepoID, p.HeadSHA, page)
			say(what+" head's parents", parents, err)
			if p.TestMergeSHA != "" {
				authors, err := r.Authors(ctx, v, p.RepoID, p.TestMergeSHA, page)
				say(what+" test merge's authors", authors, err)
			}
			threads, err := r.Threads(ctx, v, p.ID, page)
			say(what+" threads", threads, err)
			for _, th := range threads.Items {
				c, err := r.ReviewCommentByID(ctx, v, th.ID)
				say(fmt.Sprintf("comment %d", th.ID), c, err)
			}
			suites, err := r.CheckSuitesForRef(ctx, v, p.RepoID, p.HeadSHA, prdb.CheckSuiteFilter{})
			say(what+" suites", suites, err)
		}
	}
	return out
}

// twoReaders make every read with a Memo and without.
type twoReaders struct {
	t           *testing.T
	r           *prdb.Reader
	memo, fresh context.Context //nolint:containedctx // the two that are compared
	was         []read
}

// same fails unless with the Memo each read gives what one without gives, however often it is
// made and whoever asks in between, and says whether any gives another answer than last time.
func (two *twoReaders) same(label string) (changed bool) {
	two.t.Helper()
	var all []read
	for _, v := range []prdb.Viewer{world.Owner, world.Erin, world.Owner, ""} {
		want := everyRead(two.fresh, two.r, v)
		for range 2 {
			got := everyRead(two.memo, two.r, v)
			for i := range min(len(got), len(want)) {
				if !reflect.DeepEqual(got[i], want[i]) {
					two.t.Fatalf("%s, as %q: with a memo\n%s\nand without\n%s", label, v, got[i], want[i])
				}
			}
			if len(got) != len(want) {
				two.t.Fatalf("%s, as %q: %d reads with a memo, %d without", label, v, len(got), len(want))
			}
		}
		all = append(all, want...)
	}
	changed = !reflect.DeepEqual(all, two.was)
	two.was = all
	return changed
}

// TestMemoAnswersAsAFreshRead: a Memo keeps nothing too long: inside a write that is then
// rolled back, after that, after one that is refused, after one that is taken, and once the
// clock has moved. The writes are all of one second, so that only the state's number tells
// them apart.
func TestMemoAnswersAsAFreshRead(t *testing.T) {
	t.Parallel()
	r, w := reader(t)
	two := &twoReaders{t: t, r: r, memo: prdb.WithMemo(t.Context()), fresh: t.Context()}
	if prdb.WithMemo(two.memo) != two.memo {
		t.Error("a context that has a Memo is given another")
	}
	c := firstReviewComment(t, r, world.Owner, world.RepoOps)
	edit := func(body string) write.Payload {
		return prdomain.ReviewCommentEdited{Repo: world.RepoOps, Number: c.Number, Comment: c.ID, Body: body}
	}
	two.same("the same state")

	last := w.last()
	err := w.Rows.Atomically(func(tx statedb.Tx) error {
		wr := write.Write{Seq: w.Rows.Applied() + 1, At: last, Actor: c.Author.Login, Payload: edit("undone")}
		if err := w.Rows.Do(tx, wr, nil); err != nil {
			return err
		}
		if !two.same("inside a write") {
			t.Error("the write that is rolled back changed nothing")
		}
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if !two.same("after a write was rolled back") {
		t.Error("the write that was rolled back is still read")
	}
	if _, err := w.tell(world.Erin, last, edit("refused")); err == nil {
		t.Fatal("a stranger edited a comment")
	}
	if two.same("after a write was refused") {
		t.Error("a refused write changed something")
	}
	if _, err := w.tell(orgdomain.HarnessActor, last, consistency.ConsistencySet{UpdatedAtDelay: new(60)}); err != nil {
		t.Fatal(err)
	}
	for _, did := range []write.Draft{
		write.By(c.Author.Login, edit("edited for the memo")),
		write.By(c.Author.Login, prdomain.ReviewSubmitted{Repo: world.RepoOps, Number: c.Number, State: prdomain.Commented, Body: "reviewed for the memo"}),
		write.By(c.Author.Login, orgdomain.UserProfileChanged{Login: c.Author.Login, Name: new("Another name")}),
		write.By(world.Owner, orgdomain.RepoSettingsChanged{Repo: world.RepoOps, Description: new("Another description")}),
	} {
		what := string(did.Payload.WriteType())
		if _, err := w.tell(did.Actor, last, did.Payload); err != nil {
			t.Fatal(err)
		}
		if !two.same("after a " + what) {
			t.Errorf("a %s changed nothing", what)
		}
	}
	w.Now = last.Add(48 * time.Hour)
	if !two.same("after the clock moves") {
		t.Error("the delayed updatedAt of a reviewed pull request didn't come")
	}
	if _, err := r.ReviewCommentByID(two.memo, world.Erin, c.ID); !errors.Is(err, prdb.ErrNotFound) {
		t.Errorf("a non-member read a private repository's comment the owner had read: %v", err)
	}
}

// firstReviewComment is the first review comment of the first pull request
// in repo that has one.
func firstReviewComment(t *testing.T, r *prdb.Reader, v prdb.Viewer, repo string) prdb.ReviewComment {
	t.Helper()
	page := statedb.PageArgs{Size: 100}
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
	return prdb.ReviewComment{}
}

// TestPreloadedCommitsAreAsRead: what PreloadCommits leaves for Commit is what Commit
// reads, for the heads of every workflow run, and is another viewer's to read for
// themselves.
func TestPreloadedCommitsAreAsRead(t *testing.T) {
	t.Parallel()
	r, w := reader(t)
	repo := repoID(t, w, world.RepoAPI)
	runs, err := r.WorkflowRuns(t.Context(), world.Owner, repo, prdb.WorkflowRunFilter{}, false, statedb.PageArgs{Size: 100})
	if err != nil || len(runs.Items) == 0 {
		t.Fatalf("%d runs: %v", len(runs.Items), err)
	}
	memo := prdb.WithMemo(t.Context())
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
