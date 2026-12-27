package ids

import (
	"encoding/base64"
	"math"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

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

// RepoOfNode is the ID of the repository that a node ID names, of whatever is in one: git's
// objects, a pull request, an issue, a check run and the rest; ok is false for any other
// ID. A team and an issue type have their organisation's ID there.
func RepoOfNode(id string) (repoID int64, ok bool) {
	if repoID, ok := RepoOfGitNode(id); ok {
		return repoID, true
	}
	prefix, body, _ := strings.Cut(id, "_")
	if slices.Contains([]Kind{Team, IssueType}, Kind(prefix)) {
		return 0, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil || len(raw) < 3 || raw[0] != msgpack.Array3 && raw[0] != msgpack.Array4 {
		return 0, false
	}
	_, rest, err := msgpack.ReadUint(raw[1:])
	if err != nil {
		return 0, false
	}
	n, _, err := msgpack.ReadUint(rest)
	return int64(n), err == nil && n <= math.MaxInt64 //nolint:gosec // it fits
}
