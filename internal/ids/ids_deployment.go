package ids

// Node ID prefixes of deployments (card 370), believed: no capture read one
// (docs/domain-deployments.md, DP9). Both are in their repository,
// [0, repositoryID, id], as a commit status's.
const (
	Deployment       Kind = "DE"
	DeploymentStatus Kind = "DES"
)
