package ids

// Node ID prefixes of GitHub Actions' workflows and workflow runs (card 146). A
// run's is observed, in 721 of public repositories (docs/public-ci.md): [2,
// repositoryID, id], where a check suite's starts with 0. A workflow's is believed,
// from GitHub's next-generation IDs, to be as a check suite's.
const (
	WorkflowRun Kind = "WFR"
	Workflow    Kind = "W"
)

// firstInRepo is the first element of the array in a kind's node ID.
func firstInRepo(kind Kind) byte {
	if kind == WorkflowRun {
		return 2
	}
	return 0
}
