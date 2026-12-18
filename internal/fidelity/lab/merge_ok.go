package lab

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const mergeOKBranch = "capture/merge-ok-20261202T040527Z-"

// mergeOK is captures/20261202T040527Z-merge-ok: sandbox-b #3 to #5 under a
// rule requiring one approval, each merged a different way, at the merge
// response's Date (a second after GitHub's merged_at): the replay sends each
// recorded PUT at its Date in the act's place (card 120), and the merge
// commit's SHA, which later acts name, depends on its second.
//
// #3 is merged with the commit title GitHub was sent. Merging #3 a second
// time (04:06:03) answered the first merge again and changed nothing, so
// nothing stands for it (prdomain.ErrAlreadyMerged).
func mergeOK() []act {
	b := func(w *story.World) *story.RepoRef { return w.Repo(SandboxB) }
	one := func(n int, name string, made, committed, pushed, opened time.Time) []act {
		branch := mergeOKBranch + name
		acts := make([]act, 0, 4)
		acts = append(acts, branchMade(SandboxB, Alpha, branch, made), act{pushed, func(w *story.World) {
			contentsPush(w, SandboxB, Alpha, branch, "", "Add a file", branch+".txt", name+"\n", committed)
		}})
		return append(acts, openPR(SandboxB, Alpha, "Capture: merge "+name, branch, n, opened)...)
	}
	pr := func(w *story.World, n int, who string) *story.PR { return w.Repo(SandboxB).PR(n).By(who) }
	acts := []act{{dec2(4, 5, 28), func(w *story.World) { b(w).By(Admin).RequireReviews("main", 1, false) }}}
	acts = append(acts, one(3, "one", dec2(4, 5, 29), dec2(4, 5, 30), dec2(4, 5, 31), dec2(4, 5, 32))...)
	acts = append(acts,
		act{dec2(4, 5, 44), func(w *story.World) { pr(w, 3, Bravo).Approve("") }},
		act{dec2(4, 5, 56), func(w *story.World) {
			pr(w, 3, Bravo).MergeAs(prdomain.PRMerged{Method: gitmodel.MergeCommit, CommitTitle: "Capture merge one"})
		}},
	)
	acts = append(acts, one(4, "two", dec2(4, 6, 5), dec2(4, 6, 6), dec2(4, 6, 6), dec2(4, 6, 7))...)
	acts = append(acts, act{dec2(4, 6, 21), func(w *story.World) { pr(w, 4, Admin).Merge(gitmodel.Squash) }})
	acts = append(acts, one(5, "three", dec2(4, 6, 31), dec2(4, 6, 31), dec2(4, 6, 32), dec2(4, 6, 33))...)
	return append(acts,
		act{dec2(4, 6, 41), func(w *story.World) { pr(w, 5, Bravo).Approve("") }},
		act{dec2(4, 6, 48), func(w *story.World) { pr(w, 5, Bravo).Merge(gitmodel.Rebase) }},
		act{dec2(4, 6, 57), func(w *story.World) { b(w).By(Admin).RequireReviews("main", 0, false) }},
		act{dec2(4, 6, 59), func(w *story.World) { pr(w, 3, Alpha).DeleteHeadBranch() }},
		act{dec2(4, 7, 0), func(w *story.World) { pr(w, 4, Alpha).DeleteHeadBranch() }},
		act{dec2(4, 7, 1), func(w *story.World) { pr(w, 5, Alpha).DeleteHeadBranch() }},
	)
}
