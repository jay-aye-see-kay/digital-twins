package ids

import "github.com/jay-aye-see-kay/digital-twins/internal/msgpack"

// Git object node ID prefixes (card 108). Blob and Tag are captured
// (git-rest: the blob reads' B_ and the tag objects' TA_, each [0,
// repositoryID, "<sha>"], as a commit's C_); Tree's is believed from
// GitHub's "migrating global node IDs" doc: no capture read a tree's ID.
const (
	Blob Kind = "B"
	Tree Kind = "TR"
	Tag  Kind = "TA"
)

// NodeGitObject is a blob's, tree's or tag's node ID: the kind and the
// MessagePack array [0, repositoryID, "<sha>"].
func NodeGitObject(kind Kind, repoID int64, sha string) string {
	return nodeIn(kind, msgpack.Array3, 0, repoID, sha)
}
