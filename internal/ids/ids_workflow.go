package ids

// Node ID prefixes of GitHub Actions' workflows and workflow runs (card 146),
// believed from GitHub's next-generation IDs: no capture read one
// (docs/domain-checks.md C11). Both are in their repository, [0,
// repositoryID, id], as a check suite's.
const (
	WorkflowRun Kind = "WFR"
	Workflow    Kind = "W"
)
