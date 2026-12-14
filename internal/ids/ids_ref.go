package ids

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// Ref is a git ref's node ID prefix (card 107).
const Ref Kind = "REF"

// NodeRef is a ref's node ID: "REF_" and the MessagePack array [0,
// repositoryID, "<full ref name>"] (captured: git-rest's refs/heads/main).
func NodeRef(repoID int64, name string) string {
	return nodeIn(Ref, msgpack.Array3, 0, repoID, name)
}

// ParseRefNode is the inverse of NodeRef.
func ParseRefNode(id string) (repoID int64, name string, err error) {
	return parseRepoString(id, Ref, "ref", "name", "name")
}
