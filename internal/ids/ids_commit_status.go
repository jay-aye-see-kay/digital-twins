package ids

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// Node ID prefixes of commit statuses (card 139), believed: no capture read
// one (docs/domain-checks.md C11). A status's REST node_id is GitHub's
// StatusContext (its legacy IDs decode as "StatusContext<id>"), so a status
// has one ID over both APIs: "SC_" and [0, repositoryID, statusID], as the
// pull request domain's. A commit's Status, its combined state, has no
// database ID: "S_" and [0, repositoryID, "<sha>"], as a commit's.
const (
	StatusContext Kind = "SC"
	Status        Kind = "S"
)

// NodeStatus is the node ID of a commit's combined status.
func NodeStatus(repoID int64, sha string) string {
	return nodeIn(Status, msgpack.Array3, 0, repoID, sha)
}

// ParseStatusNode is the inverse of NodeStatus.
func ParseStatusNode(id string) (repoID int64, sha string, err error) {
	return parseRepoString(id, Status, "status", "sha", "SHA")
}
