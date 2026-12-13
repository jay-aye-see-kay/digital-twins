package lab

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const (
	reviewExtrasBranch = "capture/review-extras-20261202T040836Z"
	reviewExtrasFile   = reviewExtrasBranch + ".txt"
)

// reviewExtras is captures/20261202T040836Z-review-extras: sandbox-a #10
// with a pending review submitted later, a file-level and a multi-line
// comment, a pending review deleted, and a change request dismissed (card
// 034). bravo's review is started at 04:08:49 (its comment's created_at) and
// submitted at 04:09:11 (its submitted_at); admin's pending review is started
// when GitHub answered, 04:09:51, and deleted at 04:10:01.
func reviewExtras() []act {
	pr := func(w *story.World, who string) *story.PR { return w.Repo(SandboxA).PR(10).By(who) }
	var pending, adminPending, rc *story.Review
	acts := []act{branchMade(SandboxA, Alpha, reviewExtrasBranch, dec2(4, 8, 38)), {dec2(4, 8, 39), func(w *story.World) {
		contentsPush(w, SandboxA, Alpha, reviewExtrasBranch, "", "Add the file", reviewExtrasFile, "1\n2\n3\n4\n5\n6\n7\n8\n", dec2(4, 8, 38))
	}}}
	acts = append(acts, openPR(SandboxA, Alpha, "Capture: review extras", reviewExtrasBranch, 10, dec2(4, 8, 40))...)
	return append(acts,
		act{dec2(4, 8, 49), func(w *story.World) {
			pending = pr(w, Bravo).StartReview("Pending body", story.Inline(reviewExtrasFile, 2, "Pending line"))
		}},
		act{dec2(4, 9, 11), func(w *story.World) { pending.Submit(prdomain.Commented, "Submitted body") }},
		act{dec2(4, 9, 25), func(w *story.World) {
			pr(w, Admin).ReviewComment("", story.FileComment(reviewExtrasFile, "About the whole file"))
		}},
		act{dec2(4, 9, 38), func(w *story.World) {
			pr(w, Admin).ReviewComment("", story.InlineRange(reviewExtrasFile, 3, 5, "Three lines"))
		}},
		act{dec2(4, 9, 51), func(w *story.World) {
			adminPending = pr(w, Admin).StartReview("", story.Inline(reviewExtrasFile, 7, "Never sent"))
		}},
		act{dec2(4, 10, 1), func(*story.World) { adminPending.Delete() }},
		act{dec2(4, 10, 13), func(w *story.World) { rc = pr(w, Bravo).RequestChanges("Change it") }},
		act{dec2(4, 10, 26), func(w *story.World) { rc.By(Admin).Dismiss("Not needed") }},
		act{dec2(4, 10, 38), func(w *story.World) { pr(w, Alpha).Close() }},
		act{dec2(4, 10, 39), func(w *story.World) { pr(w, Alpha).DeleteHeadBranch() }},
	)
}
