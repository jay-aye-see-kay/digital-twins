package ids

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// The node ID prefixes of a merge queue and its entries (card 257), the twin's own:
// no document and no capture has one (docs/merge-queue.md#graphql).
const (
	MergeQueue      Kind = "MQ"
	MergeQueueEntry Kind = "MQE"
)

// NodeMergeQueue is the node ID of a branch's merge queue: the MessagePack array [0,
// repositoryID, "<branch>"], as a ref's is.
func NodeMergeQueue(repoID int64, branch string) string {
	return nodeIn(MergeQueue, msgpack.Array3, 0, repoID, branch)
}

// ParseMergeQueueNode is the inverse of NodeMergeQueue.
func ParseMergeQueueNode(id string) (repoID int64, branch string, err error) {
	return parseRepoString(id, MergeQueue, "merge queue", "branch", "branch")
}

// ParseEventNode is the inverse of NodeEvent, for an ID of the kind.
func ParseEventNode(id string, kind Kind) (repoID, issueID, eventID int64, err error) {
	rest, err := fourParts(id, kind)
	if err != nil {
		return 0, 0, 0, err
	}
	if repoID, issueID, rest, err = twoIDs(id, rest); err != nil {
		return 0, 0, 0, err
	}
	event, rest, err := msgpack.ReadUint(rest)
	if err != nil || len(rest) != 0 || event > 1<<62 {
		return 0, 0, 0, malformedFour(id)
	}
	return repoID, issueID, int64(event), nil
}
