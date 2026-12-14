package fidelity

import "slices"

// Card 051's captures (milestone 3: the git database). The twin serves git
// objects only as the commits of the pull request world it models, so every
// read of a blob, tree, tag, ref or commit the captures made in a throwaway
// repository, every write that made them, and the state a write left behind,
// diverges until the cards implementing milestone 3 land. Declared per
// scenario as one cause: the implementing cards narrow it by step as they go,
// and a stale line fails.

const causeM3 = "milestone 3 not implemented yet (card 051's captures; the implementing cards fix these)"

func milestone3Declarations() []Declared {
	const gitdb = "the twin has no git database writes, refs, tags or contents of a repository created in the capture (milestone 3); the throwaway repository's reads and writes differ from GitHub's"
	return []Declared{
		{Cause: causeM3, Reason: gitdb, Scenario: scGitREST, NotSteps: gitRESTDone()},
	}
}

// gitRESTDone are git-rest's steps the twin replays as GitHub answered since
// cards 107 (refs) and 108 (objects): the setup, the 404s and 422s that
// read no object, the lists of every ref, the ref reads and writes, and the
// blobs, trees, commits and tags made and read with the Data API, in both
// passes; and since card 110 the branch reads, renames and merges but those
// of contents-a and contents-b; and since card 111 the contents API's reads,
// writes and archives, but for a directory's Last-Modified in [b] (605, 608,
// 609, 613), which is the repository's updated_at, which GitHub had moved
// before 344 and the twin hasn't. [b]'s merge of main into contents-b (660)
// is a merge commit on GitHub, whose tree holds the contents API's files.
func gitRESTDone() []int {
	return slices.Concat(
		stepRange(2, 7), stepRange(30, 31), stepRange(34, 35), stepRange(38, 39), stepRange(47, 251), stepRange(361, 362), stepRange(365, 366), stepRange(369, 370), stepRange(383, 386), stepRange(388, 389), stepRange(391, 448), stepRange(453, 511), stepRange(513, 516), stepRange(518, 575), stepRange(577, 578),
		[]int{10, 13, 17, 21, 25, 42, 340, 373, 667},
		[]int{299, 300, 302, 626, 627, 629}, stepRange(327, 337), stepRange(654, 659), stepRange(661, 664),
		stepRange(264, 296), stepRange(591, 604), []int{606, 607, 610, 611, 612, 614, 615, 616, 617, 618}, stepRange(619, 623),
		[]int{303, 305, 306, 307, 308, 309, 310, 312, 313, 316, 319, 320, 322, 323, 634, 635, 640, 643, 646, 649, 650},
	)
}
