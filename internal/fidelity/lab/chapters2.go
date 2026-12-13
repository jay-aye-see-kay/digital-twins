package lab

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// mergeableAfter is how long GitHub took to compute a new pull request's
// mergeability in the captures: null 2 s after its created_at (pr-bumps 009,
// merge-gate 008) and known 3 s after (merge-gate 009, bump-timing 008;
// docs/domain-pull-requests.md). It is the lab's mergeable_delay.
const mergeableAfter = 3 * time.Second

// bumpDelay is how many seconds after a review, a reply or a dismissal
// GitHub's bump of the pull request's updatedAt became readable in the
// captures, and the window in which a second one is dropped: about 10 s
// (docs/domain-pull-requests.md "updatedAt").
const bumpDelay = 10

// pushVisibleAfter is how many seconds after a push its pull requests showed it in the
// captures (card 032): a read a second after the push had none of it, one
// two seconds after all of it (push-lag, pr-bumps, merge-gate), with
// updatedAt a second or two after the push (docs/consistency.md). It is the
// lab's push_visibility_delay.
const pushVisibleAfter = 2

// mergeableAfterPush is how many seconds mergeable read null once a push had
// reached its pull requests: about a second after a push to the head
// (push-lag, pr-bumps, merge-gate) or the base (merge-gate). Once it was
// still null 4 to 6 s later (review-decision), a declared divergence.
const mergeableAfterPush = 1

// reviewDecision is captures/20261129T035127Z-review-decision: sandbox-b #1
// under branch protection, through the review decision rules.
func reviewDecision() []act {
	b := func(w *story.World) *story.RepoRef { return w.Repo(SandboxB) }
	pr := func(w *story.World, who string) *story.PR { return w.Repo(SandboxB).PR(1).By(who) }
	rule := func(approvals int, dismiss bool) func(w *story.World) {
		return func(w *story.World) { b(w).By(Admin).RequireReviews("main", approvals, dismiss) }
	}
	push := func(message, content string, at time.Time) func(w *story.World) {
		return func(w *story.World) {
			b(w).By(Alpha).Branch(reviewBranch).Push(story.Commit(message).File(reviewFile, content).AuthoredAt(at))
		}
	}
	var again *story.Review
	opened := at29(3, 51, 33)
	return []act{
		{at29(3, 51, 27), rule(1, true)},
		branchMade(SandboxB, Alpha, reviewBranch, at29(3, 51, 29)),
		{at29(3, 51, 30), push("Add the review file", "a\n", at29(3, 51, 30))},
		{opened, func(w *story.World) { b(w).OpenPR(Alpha, "Capture: review decision").Head(reviewBranch).Number() }},
		{at29(3, 51, 46), func(w *story.World) { pr(w, Bravo).Review(prdomain.Commented, "Only a comment.") }},
		{at29(3, 51, 53), func(w *story.World) { pr(w, Bravo).Approve("") }},
		{at29(3, 52, 0), func(w *story.World) { pr(w, Admin).RequestChanges("Changes, please.") }},
		{at29(3, 52, 7), func(w *story.World) { pr(w, Admin).Review(prdomain.Commented, "Still a comment.") }},
		{at29(3, 52, 14), func(w *story.World) { pr(w, Admin).Approve("") }},
		{at29(3, 52, 21), push("Push", "a\nb\n", at29(3, 52, 21))},
		{at29(3, 52, 33), func(w *story.World) { again = pr(w, Bravo).Approve("") }},
		{at29(3, 52, 40), rule(2, true)},
		{at29(3, 52, 48), func(w *story.World) { pr(w, Admin).Approve("") }},
		{at29(3, 52, 55), func(w *story.World) { again.By(Admin).Dismiss(dismissal) }},
		{at29(3, 53, 2), rule(1, false)},
		{at29(3, 53, 9), push("Push", "a\nb\nc\n", at29(3, 53, 9))},
		{at29(3, 53, 21), func(w *story.World) { pr(w, Bravo).RequestChanges("Changes from bravo.") }},
		{at29(3, 53, 28), func(w *story.World) { pr(w, Bravo).Approve("") }},
		{at29(3, 53, 35), func(w *story.World) { pr(w, Alpha).Close() }},
		// Removing branch protection: the twin's nearest is a rule requiring
		// nothing and dismissing nothing.
		{at29(3, 53, 41), rule(0, false)},
		{at29(3, 53, 42), func(w *story.World) { pr(w, Alpha).DeleteHeadBranch() }},
	}
}

// bumpTiming is captures/20261129T035539Z-bump-timing: sandbox-a #2 and the
// causes whose updatedAt bump GitHub delays. Its recording isn't replayed
// (the delayed path isn't modelled), but sandbox-a's history needs #2.
func bumpTiming() []act {
	pr := func(w *story.World, who string) *story.PR { return w.Repo(SandboxA).PR(2).By(who) }
	var (
		thread int64
		rc     *story.Review
	)
	opened := at29(3, 55, 43)
	gap := func(at time.Time, seconds int) act {
		return act{at, func(w *story.World) {
			pr(w, Admin).Review(prdomain.Commented, fmt.Sprintf("Comment before a %d s gap.", seconds))
		}}
	}
	return []act{
		{at29(3, 55, 42), func(w *story.World) {
			w.Repo(SandboxA).By(Alpha).Branch(timingBranch).From("main").
				Push(story.Commit("Add the timing file").File(timingFile, "one\ntwo\nthree\n").AuthoredAt(at29(3, 55, 42)))
		}},
		{opened, func(w *story.World) {
			w.Repo(SandboxA).OpenPR(Alpha, "Capture: bump timing").Head(timingBranch).Number()
		}},
		{at29(3, 56, 17), func(w *story.World) {
			thread = pr(w, Bravo).ReviewComment("Review with a comment.", story.Inline(timingFile, 2, "On line two.")).Comment(0)
		}},
		{at29(3, 56, 54), func(w *story.World) { pr(w, Alpha).Reply(thread, "A reply.") }},
		{at29(3, 57, 28), func(w *story.World) { pr(w, Bravo).EditReviewComment(thread, "On line two, edited.") }},
		{at29(3, 58, 2), func(w *story.World) { pr(w, Alpha).Resolve(thread) }},
		{at29(3, 58, 35), func(w *story.World) { pr(w, Bravo).Approve("") }},
		gap(at29(3, 59, 5), 3),
		gap(at29(3, 59, 10), 6),
		gap(at29(3, 59, 16), 9),
		gap(at29(3, 59, 29), 12),
		{at29(4, 0, 12), func(w *story.World) { rc = pr(w, Admin).RequestChanges("Changes, please.") }},
		{at29(4, 0, 46), func(w *story.World) { rc.By(Admin).Dismiss(dismissal) }},
		{at29(4, 1, 20), func(w *story.World) { pr(w, Alpha).Close() }},
		{at29(4, 1, 22), func(w *story.World) { pr(w, Alpha).DeleteHeadBranch() }},
	}
}

// ties is captures/20261129T040123Z-ties: sandbox-a #3 to #5, bumped in one
// second, and five comments on #3 in one second. Same-second creations are
// listed in the order of GitHub's IDs for them, so the twin's IDs (its
// sequence) sort the same way.
func ties() []act {
	a := func(w *story.World) *story.RepoRef { return w.Repo(SandboxA) }
	open := func(i int, made, committed, pushed, opened time.Time) []act {
		branch := fmt.Sprintf("%s%d", tiesBranch, i)
		return []act{
			branchMade(SandboxA, Alpha, branch, made),
			{pushed, func(w *story.World) {
				a(w).By(Alpha).Branch(branch).
					Push(story.Commit("Tie file").File(branch+".txt", fmt.Sprintf("tie %d", i)).AuthoredAt(committed))
			}},
			{opened, func(w *story.World) { a(w).OpenPR(Alpha, fmt.Sprintf("Capture: tie %d", i)).Head(branch).Number() }},
		}
	}
	comment := func(n int, body string) func(w *story.World) {
		return func(w *story.World) { a(w).PR(n).By(Bravo).Comment(body) }
	}
	closeAndDelete := func(n int, closed, deleted time.Time) []act {
		return []act{
			{closed, func(w *story.World) { a(w).PR(n).By(Alpha).Close() }},
			{deleted, func(w *story.World) { a(w).PR(n).By(Alpha).DeleteHeadBranch() }},
		}
	}
	var acts []act
	acts = append(acts, open(1, at29(4, 1, 24), at29(4, 1, 25), at29(4, 1, 26), at29(4, 1, 26))...)
	acts = append(acts, open(2, at29(4, 1, 28), at29(4, 1, 29), at29(4, 1, 30), at29(4, 1, 30))...)
	acts = append(acts, open(3, at29(4, 1, 32), at29(4, 1, 33), at29(4, 1, 33), at29(4, 1, 34))...)
	bump, same := at29(4, 1, 39), at29(4, 1, 49)
	for _, n := range []int{4, 3, 5} { // GitHub's IDs: #4's comment first
		acts = append(acts, act{bump, comment(n, "Same-second bump.")})
	}
	for _, i := range []int{2, 3, 5, 4, 1} { // in the order of their IDs
		acts = append(acts, act{same, comment(3, fmt.Sprintf("Same-second comment %d.", i))})
	}
	acts = append(acts, closeAndDelete(3, at29(4, 2, 10), at29(4, 2, 12))...)
	acts = append(acts, closeAndDelete(4, at29(4, 2, 12), at29(4, 2, 14))...)
	return append(acts, closeAndDelete(5, at29(4, 2, 14), at29(4, 2, 16))...)
}

// anonymousCache is how many seconds GitHub's shared cache answers an
// anonymous read with an earlier identical read's answer: its
// cache-control's max-age (captured: org-writes-repo-1 016, the public
// answer of 013 after the repository was made private). It is the lab's
// anonymous_cache.
const anonymousCache = 60
