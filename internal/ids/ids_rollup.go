package ids

import "github.com/jay-aye-see-kay/digital-twins/internal/msgpack"

// StatusCheckRollup is the node ID prefix of a commit's status check rollup
// (card 142), believed: no capture read one (docs/domain-checks.md C11). It
// has no database ID, so it is keyed as a commit's Status is:
// [0, repositoryID, "<sha>"].
const StatusCheckRollup Kind = "SCR"

// NodeStatusCheckRollup is the node ID of a commit's status check rollup.
func NodeStatusCheckRollup(repoID int64, sha string) string {
	return nodeIn(StatusCheckRollup, msgpack.Array3, 0, repoID, sha)
}

// ParseStatusCheckRollupNode is the inverse of NodeStatusCheckRollup.
func ParseStatusCheckRollupNode(id string) (repoID int64, sha string, err error) {
	return parseRepoString(id, StatusCheckRollup, "status check rollup", "sha", "SHA")
}
