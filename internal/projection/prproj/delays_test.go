package prproj_test

import (
	"testing"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// timeline is a story's events, to be read at any moment as the twin would
// show them then: the events up to that moment applied, read at it.
type timeline struct {
	t      *testing.T
	events []eventlog.Event
}

func newTimeline(t *testing.T, w *story.World) timeline {
	t.Helper()
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	return timeline{t: t, events: events}
}

// twinAt is a twin holding the events up to now, read at now.
func (tl timeline) twinAt(now time.Time) *twin {
	tl.t.Helper()
	n := 0
	for n < len(tl.events) && !tl.events[n].At.After(now) {
		n++
	}
	tw := newTwin(tl.t)
	tw.replay(tl.events[:n], nil)
	tw.now = now
	return tw
}

// first reads acme/api#1 as alice with the clock at now.
func (tl timeline) first(now time.Time) prproj.Pull {
	tl.t.Helper()
	tw := tl.twinAt(now)
	p, err := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj)).Pull(tl.t.Context(), "alice", "acme/api", 1)
	if err != nil {
		tl.t.Fatal(err)
	}
	return p
}

// With updated_at_delay on, a delayed cause's bump is readable that long
// after it, a second one while it is pending is dropped (captured on GitHub,
// docs/domain-pull-requests.md "updatedAt"), a bump at once supersedes a
// pending one, and lists sort on the readable value.
func TestDelayedBumpsWaitAndCoalesce(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{UpdatedAtDelay: 10})
	api := w.Repo("acme/api").By("bob")
	api.Branch("second").From("main").Push(story.Commit("Add b").File("b.txt", "b\n"))
	opened := w.Now()
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	api.OpenPR("bob", "Add b").Head("second").Number()

	review := opened.Add(time.Minute)
	pr.At(review).By("alice").Review(prdomain.Commented, "first")
	pr.At(review.Add(4*time.Second)).By("alice").Review(prdomain.Commented, "dropped")
	again := review.Add(30 * time.Second)
	pr.At(again).By("alice").Review(prdomain.Commented, "pending")
	comment := again.Add(2 * time.Second)
	pr.At(comment).By("alice").Comment("at once")
	tl := newTimeline(t, w)

	for _, c := range []struct {
		now  time.Time
		want time.Time
		why  string
	}{
		{review, opened, "the review's bump isn't readable yet"},
		{review.Add(9 * time.Second), opened, "nor 9 s later"},
		{review.Add(10 * time.Second), review, "10 s later it is"},
		{review.Add(20 * time.Second), review, "the review 4 s after it was dropped"},
		{again.Add(time.Second), review, "the next review is pending"},
		{comment, comment, "a comment bumps at once, over the pending review"},
		{comment.Add(time.Minute), comment, "and the pending review never comes back"},
	} {
		if got := tl.first(c.now).UpdatedAt; !got.Equal(c.want) {
			t.Errorf("at %s: updatedAt %s, want %s: %s", c.now.Format(time.TimeOnly), got.Format(time.TimeOnly), c.want.Format(time.TimeOnly), c.why)
		}
	}

	// Ordered by updated, #1 sorts by its stale value while its bump waits.
	order := func(now time.Time) []int {
		t.Helper()
		tw := tl.twinAt(now)
		r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
		page, err := r.Pulls(t.Context(), "alice", "acme/api", prproj.PullQuery{Sort: prproj.SortUpdated, Descending: true, Page: projection.PageArgs{Size: 10}})
		if err != nil {
			t.Fatal(err)
		}
		out := make([]int, 0, len(page.Items))
		for _, p := range page.Items {
			out = append(out, p.Number)
		}
		return out
	}
	if got := order(review.Add(time.Second)); len(got) != 2 || got[0] != 2 {
		t.Errorf("while #1's bump waits, updated desc = %v, want #2 first", got)
	}
	if got := order(review.Add(10 * time.Second)); len(got) != 2 || got[0] != 1 {
		t.Errorf("once it is readable, updated desc = %v, want #1 first", got)
	}
}

// Off (the default), every delayed cause bumps at once and none is dropped.
func TestDelayedBumpsAreAtOnceByDefault(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	pr := w.Repo("acme/api").By("bob").OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	first := w.Now()
	pr.By("alice").Review(prdomain.Commented, "first")
	second := w.Now()
	pr.By("alice").Review(prdomain.Commented, "second")
	tl := newTimeline(t, w)
	if got := tl.first(first).UpdatedAt; !got.Equal(first) {
		t.Errorf("after the first review: %s, want %s", got, first)
	}
	if got := tl.first(second).UpdatedAt; !got.Equal(second) {
		t.Errorf("after the second review: %s, want %s (not dropped)", got, second)
	}
}

// With mergeable_delay on, mergeable reads null (UNKNOWN) for that long after
// an open or a reopen, and with mergeable_push_delay after a push to the head
// or the base; then the test merge the twin made (docs/domain-pull-requests.md
// "Mergeability"). While hidden, merge_commit_sha is the test merge readable
// before, but a clean base move's new one at once; a conflict has none; and
// a head push that leaves a known conflict hides it too (merge-gate 124).
func TestMergeableFollowsTheTestMerge(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{MergeableDelay: 5, MergeablePushDelay: 7})
	api := w.Repo("acme/api").By("bob")
	opened := w.Now()
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	pushed := opened.Add(time.Minute)
	api.Branch("feature").At(pushed).Push(story.Commit("More").File("a.txt", "one\ntwo\nthree\nfour\n"))
	moved := pushed.Add(time.Minute)
	api.Branch("main").At(moved).Push(story.Commit("Elsewhere").File("b.txt", "b\n"))
	clashed := moved.Add(time.Minute)
	api.Branch("main").At(clashed).Push(story.Commit("Clash").File("a.txt", "ONE\n"))
	stillClashing := clashed.Add(time.Minute)
	api.Branch("feature").At(stillClashing).Push(story.Commit("Still").File("a.txt", "one\ntwo\n"))
	closed := stillClashing.Add(time.Minute)
	pr.At(closed).Close()
	reopened := closed.Add(time.Minute)
	pr.At(reopened).Reopen()
	tl := newTimeline(t, w)

	shas := testMergeNames{}
	for _, c := range []struct {
		now  time.Time
		want int
		sha  string // a name for merge_commit_sha, "" for null
		why  string
	}{
		{opened.Add(4 * time.Second), mergeHidden, "", "4 s after opening: no test merge readable yet"},
		{opened.Add(5 * time.Second), mergeClean, "first", "5 s after opening"},
		{pushed.Add(6 * time.Second), mergeHidden, "first", "6 s after a push to the head"},
		{pushed.Add(7 * time.Second), mergeClean, "pushed", "7 s after the push"},
		{moved.Add(6 * time.Second), mergeHidden, "moved", "6 s after main moved: the new test merge's SHA at once (merge-gate 049)"},
		{moved.Add(7 * time.Second), mergeClean, "moved", "7 s after main moved: a new test merge"},
		{clashed.Add(6 * time.Second), mergeHidden, "moved", "6 s after main moved into a conflict"},
		{clashed.Add(7 * time.Second), mergeConflicting, "", "7 s after: the conflict"},
		{stillClashing.Add(6 * time.Second), mergeHidden, "", "6 s after a push that leaves the conflict"},
		{stillClashing.Add(7 * time.Second), mergeConflicting, "", "7 s after it, the conflict again"},
		{reopened.Add(4 * time.Second), mergeHidden, "", "4 s after a reopen"},
		{reopened.Add(5 * time.Second), mergeConflicting, "", "5 s after the reopen"},
	} {
		shas.check(t, c.why, tl.first(c.now), c.want, c.sha)
	}
}

// What mergeable reads, for TestMergeableFollowsTheTestMerge.
const (
	mergeHidden = iota
	mergeClean
	mergeConflicting
)

// testMergeNames names the merge_commit_sha values a test has seen, so each
// name is one SHA and each SHA one name.
type testMergeNames map[string]string

// check is one read: what mergeable reads, potentialMergeCommit with it, and
// merge_commit_sha by name ("" for null).
func (names testMergeNames) check(t *testing.T, why string, p prproj.Pull, want int, name string) {
	t.Helper()
	known, mergeable := p.Mergeable()
	got := mergeHidden
	switch {
	case known && mergeable:
		got = mergeClean
	case known:
		got = mergeConflicting
	}
	if got != want {
		t.Errorf("%s: known %v mergeable %v, want %d", why, known, mergeable, want)
	}
	if (p.PotentialMergeCommit != nil) != (got == mergeClean) {
		t.Errorf("%s: potentialMergeCommit %v", why, p.PotentialMergeCommit)
	}
	if name == "" {
		if p.TestMergeSHA != "" {
			t.Errorf("%s: merge_commit_sha %s, want null", why, p.TestMergeSHA)
		}
		return
	}
	if prev, ok := names[name]; ok && prev != p.TestMergeSHA {
		t.Errorf("%s: merge_commit_sha %s, want %s's %s", why, p.TestMergeSHA, name, prev)
	}
	for other, sha := range names {
		if other != name && sha == p.TestMergeSHA {
			t.Errorf("%s: merge_commit_sha is %s's", why, other)
		}
	}
	names[name] = p.TestMergeSHA
	if pmc := p.PotentialMergeCommit; pmc != nil && (pmc.SHA != p.TestMergeSHA || len(pmc.ParentSHAs) != 2 || pmc.ParentSHAs[1] != p.HeadSHA) {
		t.Errorf("%s: potentialMergeCommit %+v, merge_commit_sha %s, head %s", why, pmc, p.TestMergeSHA, p.HeadSHA)
	}
}

// A delay is fixed in the tick of the event it delays: turning the setting
// off later doesn't make a pending bump readable early, and a rebuild from
// the log is the same projection.
func TestDelaysAreFixedWhenTheEventHappens(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{UpdatedAtDelay: 10})
	pr := w.Repo("acme/api").By("bob").OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	opened := w.Now().Add(-time.Second)
	review := w.Now()
	pr.By("alice").Review(prdomain.Commented, "delayed")
	w.Delays(consistdomain.Settings{})
	tl := newTimeline(t, w)
	if got := tl.first(review.Add(5 * time.Second)).UpdatedAt; !got.Equal(opened) {
		t.Errorf("5 s after the review, with the delay since turned off: %s, want %s", got, opened)
	}
	if got := tl.first(review.Add(10 * time.Second)).UpdatedAt; !got.Equal(review) {
		t.Errorf("10 s after: %s, want %s", got, review)
	}
	if tw := tl.twinAt(review.Add(time.Hour)); tw.rebuilt() != tw.dump() {
		t.Error("a rebuild differs from the projection built event by event")
	}
}

// pushView is what a read of acme/api#1 shows of a push: the pull request's
// head and counts, its commits and files, updatedAt and mergeable.
type pushView struct {
	head                 string
	commits, files, adds int
	listed               []string // the commits, oldest first
	patch                string   // a.txt's
	diff, wholePatch     string   // the whole diff and patch (REST's media types)
	updated              time.Time
	mergeable            int
}

func (tl timeline) pushView(now time.Time) pushView {
	tl.t.Helper()
	tw := tl.twinAt(now)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	ctx := tl.t.Context()
	p, err := r.Pull(ctx, "alice", "acme/api", 1)
	if err != nil {
		tl.t.Fatal(err)
	}
	v := pushView{head: p.HeadSHA, commits: p.Commits, files: p.ChangedFiles, adds: p.Additions, updated: p.UpdatedAt}
	switch known, ok := p.Mergeable(); {
	case known && ok:
		v.mergeable = mergeClean
	case known:
		v.mergeable = mergeConflicting
	}
	commits, err := r.Commits(ctx, "alice", p.ID, projection.PageArgs{Size: 100})
	if err != nil {
		tl.t.Fatal(err)
	}
	for _, c := range commits.Items {
		v.listed = append(v.listed, c.Commit.SHA)
	}
	files, err := r.Files(ctx, "alice", p.ID, projection.PageArgs{Size: 100})
	if err != nil {
		tl.t.Fatal(err)
	}
	for _, f := range files.Items {
		if f.Path == "a.txt" {
			v.patch = f.Patch
		}
	}
	g, err := r.PullGit(ctx, "alice", p.ID)
	if err != nil {
		tl.t.Fatal(err)
	}
	v.diff = g.Diff()
	if v.wholePatch, err = g.Patch(); err != nil {
		tl.t.Fatal(err)
	}
	return v
}

// With push_visibility_delay on, a push reaches its pull request that long
// after it (captured: push-lag, docs/consistency.md): until then a read has
// the old head, commits, files, counts, updatedAt and mergeable, and then all
// of the new at once, with updatedAt the moment it showed and mergeable null
// for mergeable_push_delay. A comment in between bumps at once and doesn't
// lose the push's bump.
func TestPushLag(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	api := w.Repo("acme/api").By("bob")
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	opened := w.Now().Add(-time.Second)
	pushed := opened.Add(time.Minute)
	api.Branch("feature").At(pushed).Push(story.Commit("More").File("a.txt", "one\ntwo\nthree\nfour\n"))
	commented := pushed.Add(time.Second)
	pr.At(commented).By("alice").Comment("in between")
	tl := newTimeline(t, w)

	before := tl.pushView(pushed.Add(-time.Second))
	if before.commits != 1 || len(before.listed) != 1 || before.mergeable != mergeClean {
		t.Fatalf("before the push: %+v", before)
	}
	same := func(why string, got, want pushView) {
		t.Helper()
		if got.head != want.head || got.commits != want.commits || got.files != want.files || got.adds != want.adds ||
			len(got.listed) != len(want.listed) || got.patch != want.patch || got.diff != want.diff || got.wholePatch != want.wholePatch ||
			got.mergeable != want.mergeable {
			t.Errorf("%s: %+v, want %+v", why, got, want)
		}
	}
	same("at the push", tl.pushView(pushed), before)
	if got := tl.pushView(pushed).updated; !got.Equal(opened) {
		t.Errorf("at the push: updatedAt %s, want the open's %s", got, opened)
	}
	in := tl.pushView(commented)
	same("a second later", in, before)
	if !in.updated.Equal(commented) {
		t.Errorf("a second later: updatedAt %s, want the comment's %s", in.updated, commented)
	}

	arrived := tl.pushView(pushed.Add(2 * time.Second))
	if arrived.head == before.head || arrived.commits != 2 || len(arrived.listed) != 2 || arrived.listed[1] != arrived.head ||
		arrived.adds != 4 || arrived.patch == before.patch || arrived.diff == before.diff || arrived.wholePatch == before.wholePatch ||
		arrived.mergeable != mergeHidden {
		t.Errorf("2 s after the push: %+v", arrived)
	}
	if want := pushed.Add(2 * time.Second); !arrived.updated.Equal(want) {
		t.Errorf("2 s after the push: updatedAt %s, want %s (over the comment's)", arrived.updated, want)
	}
	if got := tl.pushView(pushed.Add(3 * time.Second)); got.mergeable != mergeClean {
		t.Errorf("3 s after the push: mergeable %d, want known", got.mergeable)
	}
}

// A second push while one is on its way keeps the first's before state: the
// first never shows on its own, and the second shows when it arrives.
func TestPushLagKeepsOneStateBack(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	api := w.Repo("acme/api").By("bob")
	api.OpenPR("bob", "Add a").Head("feature").Number()
	again := w.Now().Add(time.Minute)
	api.Branch("feature").At(again).Push(story.Commit("Five").File("a.txt", "one\ntwo\nthree\nfive\n"))
	twice := again.Add(time.Second)
	api.Branch("feature").At(twice).Push(story.Commit("Six").File("a.txt", "one\ntwo\nthree\nfive\nsix\n"))
	tl := newTimeline(t, w)

	same := func(why string, got, want pushView) {
		t.Helper()
		if got.head != want.head || got.commits != want.commits || got.adds != want.adds || len(got.listed) != len(want.listed) || got.patch != want.patch ||
			got.diff != want.diff || got.wholePatch != want.wholePatch {
			t.Errorf("%s: %+v, want %+v", why, got, want)
		}
	}
	settled := tl.pushView(again.Add(-time.Second))
	same("between the two pushes", tl.pushView(twice), settled)
	same("2 s after the first, 1 s after the second", tl.pushView(again.Add(2*time.Second)), settled)
	last := tl.pushView(twice.Add(2 * time.Second))
	if last.commits != 3 || last.adds != 5 || last.mergeable != mergeHidden {
		t.Errorf("2 s after the second push: %+v", last)
	}
	if !last.updated.Equal(twice.Add(2 * time.Second)) {
		t.Errorf("2 s after the second push: updatedAt %s", last.updated)
	}
	if tw := tl.twinAt(twice.Add(time.Hour)); tw.rebuilt() != tw.dump() {
		t.Error("a rebuild differs from the projection built event by event")
	}
}

// A repository deleted while a push is on its way to one of its pull
// requests goes with the state the push holds back (the _before tables
// reference pulls ON DELETE CASCADE).
func TestPushLagThenRepoDeleted(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 2, MergeablePushDelay: 1})
	api := w.Repo("acme/api").By("bob")
	api.OpenPR("bob", "Add a").Head("feature").Number()
	pushed := w.Now().Add(time.Minute)
	api.Branch("feature").At(pushed).Push(story.Commit("More").File("a.txt", "one\ntwo\nthree\nfour\n"))
	w.Repo("acme/api").By("alice").At(pushed.Add(time.Second)).Delete()
	tw := newTimeline(t, w).twinAt(pushed.Add(time.Hour))
	for _, table := range []string{"repos", "pulls", "pull_commits_before", "pull_files_before"} {
		if got := tw.value(`SELECT count(*) FROM ` + table); got != "0" {
			t.Errorf("%s: %s rows after the delete", table, got)
		}
	}
	if tw.rebuilt() != tw.dump() {
		t.Error("a rebuild differs from the projection built event by event")
	}
}

// Off (the default), a push reaches its pull request in its tick.
func TestPushLagIsOffByDefault(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	api := w.Repo("acme/api").By("bob")
	api.OpenPR("bob", "Add a").Head("feature").Number()
	pushed := w.Now().Add(time.Minute)
	api.Branch("feature").At(pushed).Push(story.Commit("More").File("a.txt", "one\ntwo\nthree\nfour\n"))
	got := newTimeline(t, w).pushView(pushed)
	if got.commits != 2 || len(got.listed) != 2 || got.adds != 4 || !got.updated.Equal(pushed) || got.mergeable != mergeClean {
		t.Errorf("at the push: %+v", got)
	}
}

// An approval a push makes stale is dismissed at once, at the moment the push
// reaches the pull request (captured: review-decision). A read before then has
// neither that moment nor, after an edit of the review in between, an updatedAt
// that goes back (card 281).
func TestStaleDismissalIsDatedWhenThePushArrives(t *testing.T) {
	t.Parallel()

	w := mini(time.Second)
	w.Delays(consistdomain.Settings{PushVisibilityDelay: 4})
	api := w.Repo("acme/api")
	api.By("alice").RequireReviews("main", 1, true)
	pr := api.OpenPR("bob", "Add a").Head("feature")
	pr.Number()
	approved := w.Now()
	pr.By("alice").Approve("Good.")
	events, err := w.Events()
	if err != nil {
		t.Fatal(err)
	}
	review := events[len(events)-1].Seq
	pushed := approved.Add(time.Minute)
	api.By("bob").Branch("feature").At(pushed).Push(story.Commit("More").File("a.txt", "one\n"))
	edited := pushed.Add(2 * time.Second)
	w.At(edited).Do("alice", prdomain.ReviewEdited{Repo: "acme/api", Number: 1, Review: review, Body: "It was good."})
	arrived := pushed.Add(4 * time.Second)
	tl := newTimeline(t, w)

	for _, c := range []struct {
		now, updated, dismissed time.Time
	}{
		{approved, approved, time.Time{}},
		{pushed, pushed, pushed},
		{pushed.Add(time.Second), pushed, pushed},
		{edited, edited, pushed},
		{arrived.Add(-time.Second), edited, pushed},
		{arrived, arrived, arrived},
		{arrived.Add(time.Hour), arrived, arrived},
	} {
		if updated, dismissed := tl.onlyReview(c.now); !updated.Equal(c.updated) || !dismissed.Equal(c.dismissed) {
			t.Errorf("at %s: updated at %s and dismissed at %s, want %s and %s", c.now, updated, dismissed, c.updated, c.dismissed)
		}
	}
}

// onlyReview reads acme/api#1's one review with the clock at now: its updatedAt,
// and when its review_dismissed event says it was dismissed, zero for none.
func (tl timeline) onlyReview(now time.Time) (updated, dismissed time.Time) {
	tl.t.Helper()
	tw := tl.twinAt(now)
	r := prproj.NewReader(tw.proj, orgproj.NewReader(tw.proj))
	issue, err := r.Issue(tl.t.Context(), "alice", "acme/api", 1)
	if err != nil {
		tl.t.Fatal(err)
	}
	page := projection.PageArgs{Size: 100}
	reviews, err := r.Reviews(tl.t.Context(), "alice", issue.PullID, prproj.ReviewQuery{Page: page})
	if err != nil {
		tl.t.Fatal(err)
	}
	if len(reviews.Items) != 1 {
		tl.t.Fatalf("at %s: %d reviews", now, len(reviews.Items))
	}
	listed, err := r.IssueEvents(tl.t.Context(), "alice", issue.ID, page)
	if err != nil {
		tl.t.Fatal(err)
	}
	for _, e := range listed.Items {
		if e.Kind == "review_dismissed" {
			dismissed = e.At
		}
	}
	return reviews.Items[0].UpdatedAt, dismissed
}
