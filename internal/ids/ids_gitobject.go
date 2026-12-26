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

// RepoOfGitNode is the ID of the repository that the node ID of a commit, a blob, a
// tree, a tag object or a ref names; ok is false for any other ID.
func RepoOfGitNode(id string) (repoID int64, ok bool) {
	if repoID, _, err := ParseCommitNode(id); err == nil {
		return repoID, true
	}
	for _, kind := range []Kind{Blob, Tree, Tag, Ref} {
		if repoID, _, err := parseRepoString(id, kind, "git object", "sha", "SHA"); err == nil {
			return repoID, true
		}
	}
	return 0, false
}
