package lab

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// Causes the twin can't express yet are left out of the chapters, each named
// where it would be, and their effects are declared divergences
// (internal/fidelity declared.go): a review body edit. A second identical reaction and the author approving
// their own pull request (a 422) change nothing on GitHub, so nothing stands
// for them.

const (
	bumpsBranch  = "capture/bumps-20261129T034738Z"
	bumpsFile    = bumpsBranch + ".txt"
	bumpsLabel   = "capture-20261129T034738Z"
	reviewBranch = "capture/review-20261129T035127Z"
	reviewFile   = reviewBranch + ".txt"
	timingBranch = "capture/timing-20261129T035539Z"
	timingFile   = timingBranch + ".txt"
	tiesBranch   = "capture/ties-20261129T040123Z-"
	dismissal    = "Dismissed by the capture script."
)

// prBumps is captures/20261129T034738Z-pr-bumps: sandbox-a #1 taken through
// every cause in the bump table, then squash-merged.
//
//nolint:funlen // one capture's timeline, act by act, read top to bottom
func prBumps() []act {
	a := func(w *story.World) *story.RepoRef { return w.Repo(SandboxA) }
	pr := func(w *story.World, who string) *story.PR { return w.Repo(SandboxA).PR(1).By(who) }
	title, body := "Capture: bump rules (edited)", "Opened by the capture script. Edited."
	renamed := bumpsLabel + "-renamed"
	var (
		comment                   *story.IssueComment
		review, reply, rc         *story.Review
		approval                  *story.Review
		thread                    int64
		sixSHA, old2021, old2020  string
		reactOnComment, unreactPR = prdomain.ThumbsUp, prdomain.Rocket
	)
	return []act{
		branchMade(SandboxA, Alpha, bumpsBranch, at29(3, 47, 40)),
		{at29(3, 47, 41), func(w *story.World) {
			contentsPush(w, SandboxA, Alpha, bumpsBranch, "", "Add the bumps file", bumpsFile, "one\ntwo\nthree\nfour\nfive\n", at29(3, 47, 40))
		}},
		{at29(3, 47, 42), func(w *story.World) { a(w).By(Admin).Milestone("capture 20261129T034738Z") }},
		{at29(3, 47, 42), func(w *story.World) { a(w).By(Admin).Label(bumpsLabel, "ededed", "") }},
		{at29(3, 47, 45), func(w *story.World) {
			a(w).OpenPR(Alpha, "Capture: bump rules").Head(bumpsBranch).Body("Opened by the capture script.").Number()
		}},
		{at29(3, 48, 11), func(w *story.World) { pr(w, Alpha).Edit(&title, nil, nil) }},
		{at29(3, 48, 19), func(w *story.World) { pr(w, Alpha).Edit(nil, &body, nil) }},
		{at29(3, 48, 26), func(w *story.World) { pr(w, Alpha).Label(bumpsLabel).Label("bug") }},
		{at29(3, 48, 33), func(w *story.World) { pr(w, Alpha).Unlabel("bug") }},
		{at29(3, 48, 40), func(w *story.World) { a(w).By(Admin).RenameLabel(bumpsLabel, renamed) }},
		{at29(3, 48, 46), func(w *story.World) { a(w).By(Admin).DeleteLabel(renamed) }},
		{at29(3, 48, 53), func(w *story.World) { pr(w, Alpha).Milestone(1) }},
		{at29(3, 49, 0), func(w *story.World) { pr(w, Alpha).Demilestone() }},
		{at29(3, 49, 8), func(w *story.World) { pr(w, Alpha).Assign(Bravo) }},
		{at29(3, 49, 15), func(w *story.World) { pr(w, Alpha).Unassign(Bravo) }},
		{at29(3, 49, 22), func(w *story.World) { pr(w, Alpha).RequestReview(Bravo) }},
		{at29(3, 49, 29), func(w *story.World) { pr(w, Alpha).WithdrawReviewRequest(Bravo) }},
		{at29(3, 49, 36), func(w *story.World) { pr(w, Alpha).ConvertToDraft() }},
		{at29(3, 49, 43), func(w *story.World) { pr(w, Alpha).Ready() }},
		{at29(3, 49, 49), func(w *story.World) { pr(w, Alpha).Lock("resolved") }},
		{at29(3, 49, 56), func(w *story.World) { pr(w, Alpha).Unlock() }},
		{at29(3, 50, 3), func(w *story.World) {
			contentsPush(w, SandboxA, Alpha, bumpsBranch, "", "Add six", bumpsFile, "one\ntwo\nthree\nfour\nfive\nsix\n", at29(3, 50, 3))
		}},
		// The old-dated commits are made through the Git Data API, each a
		// commit of "Add six"'s tree on it, and the branch moved to it: a
		// fast-forward, then a force push over the first.
		{at29(3, 50, 29), func(w *story.World) {
			sixSHA = a(w).RefSHA(bumpsBranch)
			old2021 = a(w).By(Alpha).Recommit(sixSHA, "Old dates, same tree", date(2021, time.March, 4, 5, 6, 7), date(2021, time.March, 4, 5, 6, 8))
		}},
		{at29(3, 50, 30), func(w *story.World) { a(w).By(Alpha).PointRef("refs/heads/"+bumpsBranch, old2021, false) }},
		{at29(3, 50, 36), func(w *story.World) {
			old2020 = a(w).By(Alpha).Recommit(sixSHA, "Rewritten with old dates", date(2020, time.January, 2, 3, 4, 5), date(2020, time.January, 2, 3, 4, 6))
		}},
		{at29(3, 50, 37), func(w *story.World) { a(w).By(Alpha).PointRef("refs/heads/"+bumpsBranch, old2020, true) }},
		{at29(3, 50, 43), func(w *story.World) { comment = pr(w, Bravo).Comment("A comment from bravo.") }},
		{at29(3, 50, 50), func(w *story.World) { comment.Edit("A comment from bravo, edited.") }},
		{at29(3, 50, 56), func(w *story.World) { comment.By(Alpha).React(reactOnComment) }},
		// 03:51:02 the same reaction again: GitHub answers 200 with the first.
		{at29(3, 51, 9), func(w *story.World) { pr(w, Alpha).Unreact(prdomain.OnIssueComment, comment.ID(), reactOnComment) }},
		{at29(3, 51, 16), func(w *story.World) { pr(w, Bravo).React(unreactPR) }},
		{at29(3, 51, 22), func(w *story.World) { pr(w, Bravo).Unreact(prdomain.OnIssue, 0, unreactPR) }},
		{at29(3, 51, 28), func(w *story.World) {
			review = pr(w, Bravo).ReviewComment("Review body.",
				story.Inline(bumpsFile, 3, "On line three."), story.Inline(bumpsFile, 5, "On line five."))
			thread = review.Comment(0)
		}},
		{at29(3, 51, 35), func(w *story.World) { reply = pr(w, Alpha).Reply(thread, "A reply from alpha.") }},
		{at29(3, 51, 43), func(w *story.World) { pr(w, Alpha).ReactToReviewComment(thread, prdomain.Heart) }},
		{at29(3, 51, 51), func(w *story.World) { pr(w, Alpha).Unreact(prdomain.OnReviewComment, thread, prdomain.Heart) }},
		{at29(3, 51, 57), func(w *story.World) { pr(w, Bravo).EditReviewComment(thread, "On line three, edited.") }},
		{at29(3, 52, 4), func(w *story.World) { review.Edit("Review body, edited.") }},
		{at29(3, 52, 10), func(w *story.World) { pr(w, Alpha).Resolve(thread) }},
		{at29(3, 52, 17), func(w *story.World) { pr(w, Alpha).Unresolve(thread) }},
		{at29(3, 52, 24), func(w *story.World) { pr(w, Alpha).DeleteReviewComment(reply.Comment(0)) }},
		{at29(3, 52, 32), func(w *story.World) { approval = pr(w, Bravo).Approve("") }},
		// 03:52:38 alpha approves their own pull request: a 422.
		{at29(3, 52, 45), func(w *story.World) { approval.By(Alpha).React(prdomain.Hooray) }},
		{at29(3, 52, 52), func(w *story.World) { rc = pr(w, Admin).RequestChanges("Changes, please.") }},
		{at29(3, 52, 59), func(w *story.World) { pr(w, Admin).Review(prdomain.Commented, "Just a comment.") }},
		{at29(3, 53, 6), func(w *story.World) { rc.By(Admin).Dismiss(dismissal) }},
		{at29(3, 53, 13), func(w *story.World) { comment.By(Bravo).Delete() }},
		{at29(3, 53, 19), func(w *story.World) { pr(w, Alpha).Close() }},
		{at29(3, 53, 27), func(w *story.World) { pr(w, Alpha).Reopen() }},
		// At the merge response's Date, a second after merged_at, where the
		// replay sends the recorded PUT (card 120): later chapters name the
		// squash's SHA.
		{at29(3, 53, 55), func(w *story.World) { pr(w, Alpha).Merge(gitmodel.Squash) }},
		{at29(3, 54, 2), func(w *story.World) { pr(w, Alpha).DeleteHeadBranch() }},
		{at29(3, 54, 8), func(w *story.World) { pr(w, Bravo).Comment("A comment after the merge.") }},
		// 03:54:13 the milestone is deleted (card 095): the replay of this
		// capture sends it, and the issues capture (a different one, which
		// the lab world must agree with) finds it gone.
		{at29(3, 54, 13), func(w *story.World) { a(w).By(Admin).DeleteMilestone(1) }},
	}
}

func date(year int, month time.Month, day, hour, minute, second int) time.Time {
	return time.Date(year, month, day, hour, minute, second, 0, time.UTC)
}
