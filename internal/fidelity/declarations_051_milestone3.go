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
// card 107 (refs): the setup, the 404s and 422s that read no object, the
// lists of every ref, and the ref reads and writes on commits the lab
// world has. The rest read or name objects made with the Data API (card 108)
// or the contents API (card 111).
func gitRESTDone() []int {
	return slices.Concat(
		stepRange(2, 7), stepRange(30, 31), stepRange(34, 35), stepRange(38, 39), stepRange(47, 59), stepRange(176, 177), stepRange(203, 204), stepRange(241, 242), stepRange(246, 247), stepRange(361, 362), stepRange(365, 366), stepRange(369, 370), stepRange(383, 386), stepRange(388, 389), stepRange(503, 504), stepRange(530, 531), stepRange(568, 569), stepRange(573, 574),
		[]int{10, 13, 17, 21, 25, 42, 74, 184, 251, 265, 340, 373, 404, 511, 578, 592, 667},
	)
}
