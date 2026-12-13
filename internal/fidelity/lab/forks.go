package lab

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

const (
	forkBranch = "capture/fork-20261202T041227Z"
	forkFile   = forkBranch + ".txt"
	// Fork is admin's fork of sandbox-a.
	Fork = Admin + "/sandbox-a"
)

// forks is captures/20261202T041227Z-forks: admin forks sandbox-a (its
// default branch only), pushes a branch to the fork, opens sandbox-a #11
// from it with maintainer_can_modify, pushes again, closes it and deletes the
// fork, which leaves #11 with its head and no head repository (card 037).
func forks() []act {
	push := func(w *story.World, from, message, content string, at [3]int) {
		contentsPush(w, Fork, Admin, forkBranch, from, message, forkFile, content, dec2(at[0], at[1], at[2]))
	}
	return []act{
		{dec2(4, 12, 28), func(w *story.World) {
			w.Do(Admin, orgdomain.RepoForked{Source: SandboxA, Owner: Admin, Name: "sandbox-a", DefaultBranchOnly: true})
		}},
		branchMade(Fork, Admin, forkBranch, dec2(4, 12, 41)),
		{dec2(4, 12, 42), func(w *story.World) { push(w, "", "From the fork", "from a fork\n", [3]int{4, 12, 42}) }},
		{dec2(4, 12, 43), func(w *story.World) {
			w.Repo(SandboxA).OpenPR(Admin, "Capture: from a fork").Head(forkBranch).HeadIn(Fork).MaintainerCanModify().Number()
		}},
		{dec2(4, 13, 4), func(w *story.World) { push(w, "", "Again", "from a fork\nagain\n", [3]int{4, 13, 4}) }},
		{dec2(4, 13, 16), func(w *story.World) { w.Repo(SandboxA).PR(11).By(Admin).Close() }},
		{dec2(4, 13, 17), func(w *story.World) { w.Repo(Fork).By(Admin).Delete() }},
	}
}
