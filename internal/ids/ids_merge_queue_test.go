package ids

import (
	"errors"
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

func TestMergeQueueNodes(t *testing.T) {
	t.Parallel()
	if repo, branch, err := ParseMergeQueueNode(NodeMergeQueue(70000, "release/1")); err != nil || repo != 70000 || branch != "release/1" {
		t.Errorf("a queue's: %d, %q, %v", repo, branch, err)
	}
	if kind, repo, n, err := ParseRepoNode(NodeInRepo(MergeQueueEntry, 4, 12)); err != nil || kind != MergeQueueEntry || repo != 4 || n != 12 {
		t.Errorf("an entry's: %s, %d, %d, %v", kind, repo, n, err)
	}
	if repo, issue, event, err := ParseEventNode(NodeEvent(EventAddedToMergeQueue, 4, 5001, EventID(9, 1)), EventAddedToMergeQueue); err != nil || repo != 4 || issue != 5001 || event != EventID(9, 1) {
		t.Errorf("an event's: %d, %d, %d, %v", repo, issue, event, err)
	}
	for id, template := range map[string]bool{
		"ATMQE_!": false, NodeEvent(EventMerged, 4, 5, 6): false,
		NodeInRepo(EventAddedToMergeQueue, 4, 5):                       true, // three elements
		nodeIn(EventAddedToMergeQueue, msgpack.Array4, 0, "x", 5, 6):   true,
		nodeIn(EventAddedToMergeQueue, msgpack.Array4, 0, 4, 5, "x"):   true,
		nodeIn(EventAddedToMergeQueue, msgpack.Array4, 0, 4, 5, 6, 7):  true,
		nodeIn(EventAddedToMergeQueue, msgpack.Array4, 0, int64(4), 5): true, // cut short
	} {
		if _, _, _, err := ParseEventNode(id, EventAddedToMergeQueue); !errors.Is(err, ErrNodeID) || errors.Is(err, ErrNodeTemplate) != template {
			t.Errorf("%s: %v", id, err)
		}
	}
}
