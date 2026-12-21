package ids

// Node ID prefixes of check runs and suites (card 140), believed from
// GitHub's next-generation IDs: no capture read one (docs/domain-checks.md
// C11). Both are in their repository, [0, repositoryID, id], as a commit
// status's.
const (
	CheckRun   Kind = "CR"
	CheckSuite Kind = "CS"
)
