package fidelity

// Card 110's divergences: a renamed branch's old name, read straight after
// the rename.
func branchDeclarations() []Declared {
	const renamed = "a branch's rename leaves its old name redirecting to the new one (git-rest 657: a 301 to the new name), but in [a] GitHub read the old name straight after the rename and answered the branch, as it was before (330): the redirect follows the rename asynchronously. The twin makes it in the rename's tick, as [b] read it"
	return []Declared{
		{Cause: causeAsync, Reason: renamed, Scenario: scGitREST, Steps: []int{330}},
	}
}
