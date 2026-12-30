package prproj_test

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/consistproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/faultproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj/prtest"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// mini is alice (owner) and bob (writer) with an empty-history acme/api and one
// branch "feature" with a commit, no pull request yet.
func mini(step time.Duration) *story.World {
	w := story.New(prtest.Start(), story.WithStep(step))
	w.User("alice")
	w.User("bob")
	w.User("erin")
	acme := w.Org("acme", "alice")
	acme.Member("bob")
	acme.Repo("api").AutoInit().Collaborator("bob", orgdomain.Write)
	w.Wait(orgdomain.SetupTime) // nothing can push before GitHub sets it up
	w.Repo("acme/api").Branch("feature").From("main").By("bob").
		Push(story.Commit("Add a").File("a.txt", "one\ntwo\nthree\n"))
	return w
}

func load(t *testing.T, w *story.World) *twin {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events, nil)
	return tw
}

func (w *twin) value(query string, args ...any) string {
	w.t.Helper()
	got := w.strings(query, args...)
	if len(got) != 1 {
		w.t.Fatalf("%s: %d rows", query, len(got))
	}
	return got[0]
}

const pullCol = `SELECT %s FROM pulls p JOIN issues i ON i.pull_id = p.id JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = 'acme/api' AND p.number = 1`

// pull reads a column of acme/api#1, the pull request these tests make.
func (w *twin) pull(col string) string { return w.value(fmt.Sprintf(pullCol, col)) }

func TestReactionsBumpNothing(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	comment := pr.By("alice").Comment("hi")
	review := pr.By("alice").Review(prdomain.Commented, "ok", story.Inline("a.txt", 1, "first"))
	tw := load(t, w)
	before := tw.pull(`i.updated_at`)
	if before == tw.pull(`i.created_at`) {
		t.Fatal("comment and review didn't bump the pull request")
	}
	// More events, after the first load: reactions on every kind of subject.
	events, _ := w.Events()
	last := events[len(events)-1].At
	for i, p := range []prdomain.ReactionAdded{
		{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssue, Content: prdomain.Heart},
		{Repo: "acme/api", Number: 1, Subject: prdomain.OnIssueComment, ID: comment.ID(), Content: prdomain.Heart},
		{Repo: "acme/api", Number: 1, Subject: prdomain.OnReview, ID: review.ID(), Content: prdomain.Heart},
		{Repo: "acme/api", Number: 1, Subject: prdomain.OnReviewComment, ID: review.Comment(0), Content: prdomain.Heart},
	} {
		if _, err := tw.log.Append(eventlog.Draft{Actor: "erin", At: last.Add(time.Duration(i+1) * time.Hour), Payload: p}); err != nil {
			t.Fatal(err)
		}
		if got := tw.pull(`i.updated_at`); got != before {
			t.Errorf("a reaction on a %s moved updated_at from %s to %s (observed: no reaction does)", p.Subject, before, got)
		}
		if got := tw.value(`SELECT updated_at FROM issue_comments WHERE id = ?`, comment.ID()); got != before && got != tw.value(`SELECT created_at FROM issue_comments WHERE id = ?`, comment.ID()) {
			t.Errorf("a reaction moved the comment's updated_at to %s", got)
		}
	}
	if got := tw.value(`SELECT count(*) FROM reactions`); got != "4" {
		t.Errorf("%s reactions", got)
	}
	// And a comment after them does bump.
	at := last.Add(10 * time.Hour)
	if _, err := tw.log.Append(eventlog.Draft{Actor: "erin", At: at, Payload: prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "later"}}); err != nil {
		t.Fatal(err)
	}
	if got := tw.pull(`i.updated_at`); got != projection.FormatTime(at) {
		t.Errorf("a comment: updated_at %s, want %s", got, projection.FormatTime(at))
	}
}

func TestChangedFilesFollowThePushesAndFreezeOnClose(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	tw := load(t, w)
	files := func() string {
		return strings.Join(tw.strings(`SELECT f.path || ':' || f.status || ':+' || f.additions || '-' || f.deletions FROM pull_files f JOIN pulls p ON p.id = f.pull_id
			JOIN repos r ON r.id = p.repo_id WHERE r.full_name_key = 'acme/api' AND p.number = 1 ORDER BY f.path`), " ")
	}
	if got := files(); got != "a.txt:added:+3-0" {
		t.Fatalf("files = %q", got)
	}
	if got := tw.pull(`p.commit_count || ' ' || p.additions || ' ' || p.deletions || ' ' || p.changed_files`); got != "1 3 0 1" {
		t.Errorf("counts = %q", got)
	}
	push := func(branch string, c *story.CommitSpec) {
		t.Helper()
		last := tw.log.Events()[tw.log.Len()-1].At
		if _, err := tw.log.Append(eventlog.Draft{Actor: "bob", At: last, Payload: pushOf(branch, c)}); err != nil {
			t.Fatal(err)
		}
	}
	push("feature", story.Commit("Edit a").File("a.txt", "one\nTWO\nthree\n").File("b.txt", "b\n"))
	if got := files(); got != "a.txt:added:+3-0 b.txt:added:+1-0" {
		t.Errorf("after a push: %q", got)
	}
	if got := tw.pull(`p.commit_count`); got != "2" {
		t.Errorf("commits after a push: %s", got)
	}
	// Closing freezes the pull request: later pushes, to the head or the base,
	// change nothing about it.
	if _, err := tw.log.Append(eventlog.Draft{Actor: "bob", At: tw.log.Events()[tw.log.Len()-1].At, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 1}}); err != nil {
		t.Fatal(err)
	}
	frozen := files()
	headAtClose := tw.pull(`p.head_sha`)
	push("feature", story.Commit("More").File("c.txt", "c\n"))
	push("main", story.Commit("Base moves").File("m.txt", "m\n"))
	if got := files(); got != frozen {
		t.Errorf("a closed pull request's files changed after a push: %q", got)
	}
	if got := tw.pull(`p.head_sha`); got != headAtClose {
		t.Errorf("a closed pull request's head moved to %s", got)
	}
	// Reopening makes it follow the branches again.
	if _, err := tw.log.Append(eventlog.Draft{Actor: "bob", At: tw.log.Events()[tw.log.Len()-1].At, Payload: prdomain.PRReopened{Repo: "acme/api", Number: 1}}); err != nil {
		t.Fatal(err)
	}
	if got := files(); got != "a.txt:added:+3-0 b.txt:added:+1-0 c.txt:added:+1-0" {
		t.Errorf("after reopening: %q", got)
	}
}

func pushOf(branch string, c *story.CommitSpec) prdomain.CommitsPushed {
	return prdomain.CommitsPushed{Repo: "acme/api", Branch: branch, Commits: []prdomain.PushedCommit{c.Pushed()}}
}

func TestMergeMovesTheBaseAndKeepsTheFiles(t *testing.T) {
	t.Parallel()

	for _, method := range []gitmodel.MergeMethod{gitmodel.MergeCommit, gitmodel.Squash, gitmodel.Rebase} {
		w := mini(time.Second)
		api := w.Repo("acme/api").By("bob")
		pr := api.OpenPR("bob", "Add a").Head("feature").Body("the body")
		pr.Number()
		pr.By("alice").Merge(method)
		tw := load(t, w)
		tip := tw.value(`SELECT b.tip_sha FROM git_branches b JOIN repos r ON r.id = b.repo_id WHERE r.full_name_key = 'acme/api' AND b.name = 'main'`)
		if got := tw.pull(`p.merge_commit_sha`); got != tip {
			t.Errorf("%s: merge commit %s, main is at %s", method, got, tip)
		}
		if got := tw.pull(`i.state || ' ' || (p.merged_at = i.closed_at) || ' ' || p.merge_method || ' ' || (SELECT login FROM actors WHERE id = p.merged_by_id)`); got != fmt.Sprintf("merged 1 %s alice", method) {
			t.Errorf("%s: %q", method, got)
		}
		if got := tw.value(`SELECT content FROM git_blobs b JOIN git_files f ON f.blob_sha = b.sha JOIN git_branches br ON br.tip_sha = f.sha AND br.repo_id = f.repo_id WHERE br.name = 'main' AND f.path = 'a.txt'`); got != "one\ntwo\nthree\n" {
			t.Errorf("%s: a.txt on main is %q", method, got)
		}
		// The merged pull request still shows its file, though main now has it.
		if got := tw.value(`SELECT count(*) FROM pull_files`); got != "1" {
			t.Errorf("%s: a merged pull request's files: %s", method, got)
		}
		if got := tw.value(`SELECT pushed_at FROM repos WHERE full_name_key = 'acme/api'`); got != tw.pull(`p.merged_at`) {
			t.Errorf("%s: pushed_at %s, want the merge's time", method, got)
		}
	}
}

func TestFirstPushToAnEmptyRepositoryEndsIsEmpty(t *testing.T) {
	t.Parallel()

	w := story.New(prtest.Start())
	w.User("bob").Repo("empty")
	w.Wait(orgdomain.SetupTime)
	w.Repo("bob/empty").By("bob").Branch("main").Push(story.Commit("First").File("README.md", "hi\n"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	tw.replay(events[:len(events)-1], nil)
	// GitHub sets an empty repository's pushed_at when it finishes creating
	// it, with no push (captured 2026-12-02): a read takes set_up_at from then.
	if got, want := tw.value(`SELECT is_empty || ' ' || COALESCE(set_up_at, 'never') FROM repos`), "1 "+projection.FormatTime(events[len(events)-2].At.Add(orgdomain.SetupTime)); got != want {
		t.Fatalf("before the push: %q, want %q", got, want)
	}
	tw.replay(events[len(events)-1:], nil)
	if got := tw.value(`SELECT is_empty FROM repos`); got != "0" {
		t.Errorf("after the push is_empty = %s", got)
	}
	if got := tw.value(`SELECT pushed_at FROM repos`); got != projection.FormatTime(events[len(events)-1].At) {
		t.Errorf("pushed_at = %s, want the push's time", got)
	}
}

// A repository's pushed_at starts when GitHub finishes creating it
// (orgdomain.SetupTime after created_at) and never goes back: a push can't
// come before then (the domain refuses it), and one at that moment leaves it
// where it is.
func TestPushedAtNeverGoesBack(t *testing.T) {
	t.Parallel()

	w := story.New(prtest.Start())
	w.User("alice")
	w.Org("acme", "alice").Repo("api").AutoInit()
	created := w.Now().Add(-time.Second)
	push := func() {
		w.Repo("acme/api").Branch("feature").From("main").By("alice").Push(story.Commit("Add a").File("a.txt", "one\n"))
	}
	push() // a second after the creation
	if err := w.Err(); !errors.Is(err, eventlog.ErrInvalid) {
		t.Fatalf("a push before the set-up: %v, want ErrInvalid", err)
	}

	w = story.New(prtest.Start())
	w.User("alice")
	w.Org("acme", "alice").Repo("api").AutoInit()
	w.At(created.Add(orgdomain.SetupTime))
	push()
	w.Repo("acme/api").Branch("feature").By("alice").Push(story.Commit("Add b").File("b.txt", "two\n"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw := newTwin(t)
	last := ""
	tw.replay(events, func(i int, ev eventlog.Event) {
		got := tw.strings(`SELECT pushed_at FROM repos`)
		if len(got) == 0 {
			return
		}
		if got[0] < last {
			t.Errorf("after event %d (%s): pushed_at %s, before %s", i+1, ev.Type(), got[0], last)
		}
		last = got[0]
	})
	if want := projection.FormatTime(events[len(events)-1].At); last != want {
		t.Errorf("pushed_at %s, want the last push's %s", last, want)
	}
}

func TestApplyFailsWhenItHitsNoRow(t *testing.T) {
	t.Parallel()

	for _, p := range []eventlog.Payload{
		prdomain.PRClosed{Repo: "acme/api", Number: 1},
		prdomain.IssueCommentPosted{Repo: "acme/api", Number: 1, Body: "x"},
		prdomain.LabelChanged{Repo: "acme/api", Label: "bug", Name: new("x")},
		prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 1, Comment: 5},
	} {
		proj, err := projection.New(orgproj.New(), consistproj.New(), prproj.New(), faultproj.New())
		if err != nil {
			t.Fatal(err)
		}
		err = proj.Observe(eventlog.Event{Seq: 1, At: prtest.Start(), Actor: "alice", Payload: p})
		if cerr := proj.Close(); cerr != nil {
			t.Error(cerr)
		}
		if !errors.Is(err, projection.ErrFault) {
			t.Errorf("%T on an empty projection: %v, want ErrApply", p, err)
		}
	}
}

// TestSameSecondEventsKeepTheirOrder: with the clock still, every event has the
// same time, and what orders them is the ID.
func TestSameSecondEventsKeepTheirOrder(t *testing.T) {
	t.Parallel()

	w := mini(0)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	pr.By("alice").Comment("one")
	pr.By("alice").Comment("two")
	pr.By("alice").Comment("three")
	tw := load(t, w)
	if got := tw.value(`SELECT count(DISTINCT created_at) FROM issue_comments`); got != "1" {
		t.Fatalf("the comments should share one second, got %s", got)
	}
	if got := strings.Join(tw.strings(`SELECT body FROM issue_comments ORDER BY created_at, id`), ","); got != "one,two,three" {
		t.Errorf("order by (time, id) = %s", got)
	}
	if got := tw.pull(`i.updated_at = i.created_at`); got != "1" {
		t.Errorf("updated_at should tie with created_at: %s", got)
	}
}

func TestDeletingTheLastCommentOfAThreadRemovesIt(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	review := pr.By("alice").Review(prdomain.Commented, "", story.Inline("a.txt", 2, "hm"))
	pr.By("alice").ReactToReviewComment(review.Comment(0), prdomain.Eyes)
	tw := load(t, w)
	if got := tw.value(`SELECT count(*) FROM review_threads`); got != "1" {
		t.Fatalf("threads = %s", got)
	}
	del := prdomain.ReviewCommentDeleted{Repo: "acme/api", Number: 1, Comment: review.Comment(0)}
	if _, err := tw.log.Append(eventlog.Draft{Actor: "alice", At: tw.log.Events()[tw.log.Len()-1].At, Payload: del}); err != nil {
		t.Fatal(err)
	}
	if got := tw.value(`SELECT (SELECT count(*) FROM review_threads) || ' ' || (SELECT count(*) FROM review_comments) || ' ' || (SELECT count(*) FROM reactions)`); got != "0 0 0" {
		t.Errorf("threads, comments and reactions left: %s", got)
	}
}

// A comment-only review with no body goes with its last comment, as a
// deleted reply's review does on GitHub (observed 2026-11-29, found by the
// fidelity replay); one with a body, or another verdict, stays.
func TestDeletingTheLastCommentOfAnEmptyReviewRemovesIt(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	bodied := pr.By("alice").Review(prdomain.Commented, "Some thoughts.", story.Inline("a.txt", 1, "one"))
	reply := pr.By("bob").Reply(bodied.Comment(0), "A reply.")
	reply.By("alice").React(prdomain.Heart)
	pr.By("bob").DeleteReviewComment(reply.Comment(0))
	pr.By("alice").DeleteReviewComment(bodied.Comment(0))
	tw := load(t, w)
	if got := tw.value(`SELECT group_concat(id) FROM reviews`); got != strconv.FormatInt(bodied.ID(), 10) {
		t.Errorf("reviews left = %s, want only the one with a body (%d)", got, bodied.ID())
	}
	if got := tw.value(`SELECT count(*) FROM reactions`); got != "0" {
		t.Errorf("the deleted review's reactions are left: %s", got)
	}
}

func TestThreadsFollowTheCodeUnderThem(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	review := pr.By("alice").Review(prdomain.Commented, "",
		story.Inline("a.txt", 1, "first"), story.Inline("a.txt", 2, "second"), story.InlineRange("a.txt", 2, 3, "range"), story.Inline("a.txt", 3, "third"))
	// The head gains a line at the top, changes the third line and keeps the rest.
	api.Branch("feature").Push(story.Commit("Edit").File("a.txt", "zero\none\ntwo\nTHREE\n"))
	tw := load(t, w)
	got := tw.strings(`SELECT id || ':' || is_outdated || ':' || COALESCE(current_line, 'null') || ':' || COALESCE(current_start_line, 'null') FROM review_threads ORDER BY id`)
	want := []string{
		fmt.Sprintf("%d:0:2:null", review.Comment(0)), // moved down one line
		fmt.Sprintf("%d:0:3:null", review.Comment(1)),
		fmt.Sprintf("%d:1:null:null", review.Comment(2)), // the range touches the changed line
		fmt.Sprintf("%d:1:null:null", review.Comment(3)), // the line changed
	}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Errorf("threads\n got %v\nwant %v", got, want)
	}
	// A thread on a closed pull request is left as it was.
	if _, err := tw.log.Append(eventlog.Draft{Actor: "bob", At: tw.log.Events()[tw.log.Len()-1].At, Payload: prdomain.PRClosed{Repo: "acme/api", Number: 1}}); err != nil {
		t.Fatal(err)
	}
	if got2 := tw.strings(`SELECT id || ':' || is_outdated || ':' || COALESCE(current_line, 'null') || ':' || COALESCE(current_start_line, 'null') FROM review_threads ORDER BY id`); strings.Join(got2, " ") != strings.Join(want, " ") {
		t.Errorf("closing changed the threads: %v", got2)
	}
}

// A range across the diff's sides follows each end on its own side: the
// old side's start stays where it is, the new side's end moves with the
// code, and the thread is outdated once the code under the end changes
// (card 134; believed, as for a range on one side).
func TestARangeAcrossTheSidesFollowsEachEnd(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	api.Branch("main").Push(story.Commit("Add a").File("a.txt", "one\ntwo\nthree\nfour\n"))
	api.Branch("edit").From("main").Push(story.Commit("Shout two").File("a.txt", "one\nTWO\nthree\nfour\n"))
	pr := api.OpenPR("bob", "Shout two").Head("edit")
	pr.Number()
	// @@ -1,4 +1,4 @@: one (1), -two (2), +TWO (3), three (4), four (5).
	review := pr.By("alice").Review(prdomain.Commented, "",
		prdomain.InlineComment{Path: "a.txt", StartLine: 2, StartSide: prdomain.Left, Line: 3, Side: prdomain.Right, Body: "across"})
	thread := func(tw *twin) string {
		return tw.value(`SELECT is_outdated || ':' || COALESCE(current_start_line, 'null') || ':' || COALESCE(current_line, 'null') || ':' || start_side || ':' || side FROM review_threads WHERE id = ?`, review.Comment(0))
	}
	if got := thread(load(t, w)); got != "0:2:3:LEFT:RIGHT" {
		t.Errorf("the thread: %s", got)
	}
	api.Branch("edit").Push(story.Commit("Add zero").File("a.txt", "zero\none\nTWO\nthree\nfour\n"))
	if got := thread(load(t, w)); got != "0:2:4:LEFT:RIGHT" {
		t.Errorf("after a line above: %s", got)
	}
	api.Branch("edit").Push(story.Commit("Shout three").File("a.txt", "zero\none\nTWO\nTHREE\nfour\n"))
	if got := thread(load(t, w)); got != "1:null:null:LEFT:RIGHT" {
		t.Errorf("after the end's line changed: %s", got)
	}
}

func TestPushedAtAndTheRootCommit(t *testing.T) {
	t.Parallel()

	tw := load(t, mini(time.Second))
	// acme/api was auto-initialised, so it has a root commit on main, made by its
	// creator when it was created, with the README from its name.
	if got := tw.value(`SELECT c.message || ' ' || c.author_name || ' ' || c.authored_at || ' ' || count(f.path)
		FROM git_commits c JOIN git_files f ON f.sha = c.sha AND f.repo_id = c.repo_id JOIN repos r ON r.id = c.repo_id
		WHERE r.full_name_key = 'acme/api' AND NOT EXISTS (SELECT 1 FROM git_parents p WHERE p.sha = c.sha AND p.repo_id = c.repo_id)`); !strings.HasPrefix(got, "Initial commit alice 2026-01-05T") || !strings.HasSuffix(got, " 1") {
		t.Errorf("root commit: %q", got)
	}
	// The push set pushed_at to its own time, not the commit's date.
	if got, want := tw.value(`SELECT pushed_at FROM repos WHERE full_name_key = 'acme/api'`), tw.value(`SELECT max(created_at) FROM (SELECT created_at FROM repos WHERE full_name_key = 'acme/api')`); got <= want {
		t.Errorf("pushed_at %s should be after the repository's creation %s", got, want)
	}
}

// totalCommentsCount is recounted only by the events that recount it on
// GitHub (captured: review-decision #1 read 3 against 4 after a change
// request with a body alone, and caught up at the next push).
func TestTotalCommentsRecountOnlyOnSomeEvents(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	steps := []struct {
		do   func()
		want string
	}{
		{func() { pr.By("alice").ReviewComment("Only a body.") }, "0"},                                    // not recounted
		{func() { pr.By("alice").RequestChanges("Changes, please.") }, "0"},                               //
		{func() { pr.By("alice").Approve("") }, "0"},                                                      //
		{func() { pr.By("erin").Comment("hi") }, "3"},                                                     // recounted: the two bodies and the comment
		{func() { pr.By("alice").RequestChanges("Again.") }, "3"},                                         // not recounted
		{func() { pr.By("alice").ReviewComment("", story.Inline("a.txt", 1, "first")) }, "5"},             // a review with a comment recounts
		{func() { pr.By("alice").RequestChanges("And again.") }, "5"},                                     //
		{func() { api.Branch("feature").By("bob").Push(story.Commit("More").File("b.txt", "b\n")) }, "6"}, // a push to the head recounts
	}
	for i, s := range steps {
		s.do()
		if got := load(t, w).pull(`i.total_comment_count`); got != s.want {
			t.Errorf("step %d: total_comment_count %s, want %s", i, got, s.want)
		}
	}
}

// TestModesSurviveTheProjection checks that a pushed file's mode is stored,
// and kept by a later push that edits the file without giving one, which
// plans from the store the projection loads.
func TestModesSurviveTheProjection(t *testing.T) {
	t.Parallel()
	w := mini(time.Second)
	pinned := strings.Repeat("1", 40)
	w.Repo("acme/api").Branch("feature").By("bob").Push(story.Commit("Modes").
		Executable("run.sh", "#!/bin/sh\n").Symlink("latest", "run.sh").Submodule("vendor/lib", pinned))
	tw := load(t, w)
	w.Repo("acme/api").Branch("feature").By("bob").Push(story.Commit("Edit").File("run.sh", "#!/bin/sh\necho\n"))
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	tw.replay(events[len(events)-1:], nil)
	got := tw.strings(`SELECT c.message || ' ' || f.path || ' ' || f.mode FROM git_files f JOIN git_commits c ON c.repo_id = f.repo_id AND c.sha = f.sha
		WHERE f.path IN ('run.sh', 'latest', 'vendor/lib') AND c.message IN ('Modes', 'Edit') ORDER BY c.message, f.path`)
	want := []string{"Edit latest 120000", "Edit run.sh 100755", "Edit vendor/lib 160000", "Modes latest 120000", "Modes run.sh 100755", "Modes vendor/lib 160000"}
	if !slices.Equal(got, want) {
		t.Errorf("modes:\n%v\nwant:\n%v", got, want)
	}
}

// TestChangedFilesOfModes: a pull request's changed files count a symlink's
// target and a submodule's "Subproject commit" line, and a submodule's sha is
// the commit it pins.
func TestChangedFilesOfModes(t *testing.T) {
	t.Parallel()
	w := mini(time.Second)
	pinned := strings.Repeat("1", 40)
	w.Repo("acme/api").Branch("feature").By("bob").Push(story.Commit("Modes").
		Executable("run.sh", "#!/bin/sh\n").Symlink("latest", "run.sh").Submodule("vendor/lib", pinned).
		Executable("a.txt", "one\ntwo\nthree\n"))
	w.Repo("acme/api").By("bob").OpenPR("bob", "Modes").Head("feature").Number()
	tw := load(t, w)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	p, err := r.Pull(t.Context(), "alice", "acme/api", 1)
	if err != nil {
		t.Fatal(err)
	}
	files, err := r.Files(t.Context(), "alice", p.ID, projection.PageArgs{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(files.Items))
	for _, f := range files.Items {
		got = append(got, fmt.Sprintf("%s %s +%d -%d %s", f.Path, f.Status, f.Additions, f.Deletions, f.BlobSHA))
	}
	want := []string{
		"a.txt added +3 -0 " + gitmodel.BlobSHA("one\ntwo\nthree\n"),
		"latest added +1 -0 " + gitmodel.BlobSHA("run.sh"),
		"run.sh added +1 -0 " + gitmodel.BlobSHA("#!/bin/sh\n"),
		"vendor/lib added +1 -0 " + pinned,
	}
	if !slices.Equal(got, want) {
		t.Errorf("files:\n%v\nwant:\n%v", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
