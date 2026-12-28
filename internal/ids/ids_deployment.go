package ids

// Node ID prefixes of deployments (card 370), believed: no capture read one
// (docs/domain-deployments.md, DP9). Both are in their repository,
// [0, repositoryID, id], as a commit status's.
const (
	Deployment       Kind = "DE"
	DeploymentStatus Kind = "DES"
)

// Node ID prefixes of environments and their name patterns (card 371),
// believed: no capture read one (docs/domain-deployments.md, DP9). GitHub's
// legacy IDs name them Environment, Gate (a protection rule) and
// GateBranchPolicy (the description's examples).
const (
	Environment            Kind = "EN"
	DeploymentBranchPolicy Kind = "GBP"
	DeploymentGate         Kind = "GA"
)
