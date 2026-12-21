package ids

// Node ID prefixes of check runs and suites (card 140), believed from
// GitHub's next-generation IDs: no capture read one (docs/domain-checks.md
// C11). Both are in their repository, [0, repositoryID, id], as a commit
// status's.
const (
	CheckRun   Kind = "CR"
	CheckSuite Kind = "CS"
)

// BranchProtectionRule is the node ID prefix of a branch's rule (card 144),
// believed like the others: [0, repositoryID, id], id the rule's database ID.
const BranchProtectionRule Kind = "BPR"
