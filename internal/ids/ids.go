// Package ids derives the twin's identifiers deterministically.
//
// Database IDs come from the event sequence: the entity created by event N has
// database ID N, so ordering by ID is creation order (the tie-break GitHub
// uses). Node IDs are derived from a type and a database ID and never stored.
package ids

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// Kind is the type prefix of a node ID.
type Kind string

// Node ID prefixes. Believed from GitHub's "migrating global node IDs" doc;
// organisation, user and repository are confirmed by observation (see
// docs/domain.md). Bot and App are still believed.
const (
	Organization Kind = "O"
	User         Kind = "U"
	Repository   Kind = "R"
	Bot          Kind = "BOT"
	App          Kind = "A"
	// Team's IDs carry the organisation's: [0, organisationID, teamID]
	// (captured, graphql-shape: "T_kwDOFZhgG84BQEG9" is team 20988349 of the
	// test org, 362307611). TeamNode makes one and ParseRepoNode reads it.
	Team Kind = "T"
)

// Node ID prefixes of topics (card 074), believed: no capture read a topic's
// ID. A Topic is GitHub's and has the [0, ID] shape; a RepositoryTopic is in a
// repository and has [0, repositoryID, ID], like the pull request domain's.
const (
	Topic           Kind = "TO"
	RepositoryTopic Kind = "RT"
)

// Node ID prefixes of the pull request domain. Their shapes carry the
// repository's ID (observed 2026-11-29, docs/domain-pull-requests.md
// "Identifiers"): [0, repositoryID, ID] for all but Reaction, PullRequestCommit
// and Commit, which have their own.
const (
	PullRequest Kind = "PR"
	// Issue is a plain issue's: [0, repositoryID, issueID] (captured
	// 2026-12-02, new-repos: I_kwDOWDolhs8AAAABkYl7zQ is issue 6736673741 of
	// repository 1480205702). A pull request's issue facet has the pull
	// request's node ID instead.
	Issue             Kind = "I"
	PullRequestReview Kind = "PRR"
	ReviewComment     Kind = "PRRC"
	ReviewThread      Kind = "PRRT"
	IssueComment      Kind = "IC"
	Label             Kind = "LA"
	ReviewRequest     Kind = "RR"
	Milestone         Kind = "MI"
	Reaction          Kind = "REA"
	PullRequestCommit Kind = "PURC"
	Commit            Kind = "C"
	// CommitComment is remembered (card 354): GitHub's commit comments read
	// CC_..., and no capture has one; its shape is believed an issue
	// comment's, [0, repositoryID, ID].
	CommitComment Kind = "CC"
	// PinnedIssue is believed (card 097): no capture read a pinned issue's
	// node ID.
	PinnedIssue Kind = "PI"
)

// ReactionSubject is the first element of a reaction's node ID: what the
// reaction is on. Observed 2026-11-29: 1 on a pull request, 2 on an issue
// comment, 4 on a review comment. believed: 3 on a review (never seen).
// (twin): 5 on a commit comment, 6 on a release.
type ReactionSubject int

// Reaction subjects.
const (
	OnPullRequest   ReactionSubject = 1
	OnIssueComment  ReactionSubject = 2
	OnReview        ReactionSubject = 3
	OnReviewComment ReactionSubject = 4
	// OnCommitComment is the twin's own (card 355): no reaction to a commit
	// comment was ever read, and a node ID is opaque to who holds it.
	OnCommitComment ReactionSubject = 5
	// OnRelease is the twin's own too (card 356).
	OnRelease ReactionSubject = 6
)

// ChildrenPerSequence is how many entities one event can create of a kind
// through Child: a review's comments are Child(seq, 1), (seq, 2), ... (the
// review itself takes the sequence), so a review holds up to this many less
// one comments.
const ChildrenPerSequence = 1000

// ErrNodeID is wrapped by every error from ParseNode.
var ErrNodeID = errors.New("invalid node ID")

// ErrNodeTemplate is also wrapped when the ID decodes but isn't a [0, id]
// array, which GitHub answers with "Invalid global ID template" rather than
// the not-found message it gives an ID that doesn't decode at all (observed
// 2026-11-29 for [2, 5], believed for other shapes).
var ErrNodeTemplate = errors.New("invalid global ID template")

// Database returns the database ID of the entity created by the event with the
// given sequence number. It is the single place that decides the mapping, so a
// change (an offset, say) stays in one function.
func Database(seq int64) int64 { return seq }

// Child returns the database ID of the i'th (from 1) child of the event with
// the given sequence, such as a review's comments: a review submitted at
// sequence 9 is review 9, and its comments are 9001, 9002, ... Every child,
// the first included, uses Child, so comments never share the sequence. The
// PR issue ID is Child(seq, 1) too, but it is a separate kind from review
// comments (kinds are separate ID sequences, as on GitHub). IDs of one kind
// still rise with the sequence, so ordering by ID is creation order. i must be
// below ChildrenPerSequence; the PR domain refuses events that need more.
//
// These IDs are about 1000 times the sequence, so a client that stores them in
// an int32 overflows beyond about 2.1 million events (database IDs that big
// are also above GitHub's int32 limit for some kinds); test worlds are far
// smaller.
func Child(seq int64, i int) int64 { return seq*ChildrenPerSequence + int64(i) }

// Node returns the node ID in GitHub's current format: the kind, an
// underscore, then URL-safe unpadded base64 of the MessagePack array
// [0, databaseID]. For example, database ID 362307611 as an organisation is
// "O_kgDOFZhgGw".
func Node(kind Kind, databaseID int64) string {
	// 0x92 is a two-element fixarray; the first element is the integer 0.
	buf := []byte{msgpack.Array2, 0x00}
	buf = msgpack.AppendUint(buf, uint64(databaseID)) //nolint:gosec // database IDs are positive sequence numbers
	return string(kind) + "_" + base64.RawURLEncoding.EncodeToString(buf)
}

// InvitationNode is the node ID of an organisation's invitation: "OI_" and
// URL-safe unpadded base64 of the MessagePack array [0, organisationID,
// invitationID] (observed 2026-11-29: "OI_kwDOFZhgG84E8dI_" is invitation
// 82956863 of the test org, 362307611; one invitation, so believed beyond it).
// ParseRepoNode reads it (card 085: node(id:) of an OrganizationInvitation).
func InvitationNode(orgID, invitationID int64) string {
	buf := []byte{msgpack.Array3, 0x00}
	buf = msgpack.AppendUint(buf, uint64(orgID))        //nolint:gosec // database IDs are positive sequence numbers
	buf = msgpack.AppendUint(buf, uint64(invitationID)) //nolint:gosec // database IDs are positive sequence numbers
	return "OI_" + base64.RawURLEncoding.EncodeToString(buf)
}

// RepositoryInvitationNode is the node ID of a repository invitation: "RI_"
// and the same array as InvitationNode's, with the repository's ID
// (captured: org-reads, "RI_kwDOV_Nju84UvBKi" is invitation 347869858 to
// repository 1475568571; one invitation, so believed beyond it).
func RepositoryInvitationNode(repoID, invitationID int64) string {
	return "RI" + strings.TrimPrefix(InvitationNode(repoID, invitationID), "OI")
}

// LegacyNode is a node ID in the format GitHub gave before 2021: standard
// base64 of "0", the length of the type's name, ":", the name and the
// database ID. For example, user 1 (mojombo) is "MDQ6VXNlcjE=", "04:User1",
// and organisation 81 is "MDEyOk9yZ2FuaXphdGlvbjgx", "012:Organization81"
// (captured, org-users). GitHub's oldest accounts keep them, in both APIs
// (card 086). typeName is GitHub's: "User", "Organization", "Repository",
// "Bot" or "App".
func LegacyNode(typeName string, databaseID int64) string {
	return base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "0%d:%s%d", len(typeName), typeName, databaseID))
}

// LegacyKind is the kind of a legacy account, App or repository type name, ok
// false for types whose legacy IDs the twin doesn't read. Bot ("03:Bot") and
// App ("03:App") are believed.
func LegacyKind(typeName string) (Kind, bool) {
	switch typeName {
	case "User":
		return User, true
	case "Organization":
		return Organization, true
	case "Bot":
		return Bot, true
	case "App":
		return App, true
	case "Repository":
		return Repository, true
	}
	return "", false
}

// parseLegacy reads a legacy account, App or repository ID, ok false if id
// isn't one. A repository's must be written as LegacyNode writes it: nothing
// shows GitHub taking another spelling (base64 with a line break in it, say).
func parseLegacy(id string) (Kind, int64, bool) {
	raw, err := base64.StdEncoding.DecodeString(id)
	if err != nil {
		return "", 0, false
	}
	size, rest, ok := strings.Cut(string(raw), ":")
	n, err := strconv.Atoi(strings.TrimPrefix(size, "0"))
	if !ok || !strings.HasPrefix(size, "0") || err != nil || n <= 0 || n >= len(rest) {
		return "", 0, false
	}
	kind, ok := LegacyKind(rest[:n])
	db, err := strconv.ParseInt(rest[n:], 10, 64)
	if !ok || err != nil || db <= 0 || strconv.FormatInt(db, 10) != rest[n:] {
		return "", 0, false
	}
	if kind == Repository && id != LegacyNode(rest[:n], db) {
		return "", 0, false
	}
	return kind, db, true
}

// ParseNode is the inverse of Node, and of LegacyNode for an account, an App
// or a repository: GitHub resolves these IDs in either format (observed for a
// repository, docs/domain.md "Identifiers"; believed for the others).
func ParseNode(id string) (Kind, int64, error) {
	if kind, n, ok := parseLegacy(id); ok {
		return kind, n, nil
	}
	prefix, body, ok := strings.Cut(id, "_")
	if !ok || prefix == "" {
		return "", 0, fmt.Errorf("%w: %q has no kind prefix", ErrNodeID, id)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", 0, fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) < 3 || raw[0] != msgpack.Array2 || raw[1] != 0x00 {
		return "", 0, fmt.Errorf("%w: %w: %q is not a [0, id] MessagePack array", ErrNodeID, ErrNodeTemplate, id)
	}
	n, rest, err := msgpack.ReadUint(raw[2:])
	if err != nil || len(rest) != 0 {
		return "", 0, fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
	}
	if n > math.MaxInt64 {
		return "", 0, fmt.Errorf("%w: %q is out of range", ErrNodeID, id)
	}
	return Kind(prefix), int64(n), nil
}

// nodeIn builds a node ID from a prefix and the MessagePack array of parts,
// each an unsigned integer or a string.
func nodeIn(kind Kind, header byte, parts ...any) string {
	buf := []byte{header}
	for _, p := range parts {
		switch v := p.(type) {
		case int64:
			buf = msgpack.AppendUint(buf, uint64(v)) //nolint:gosec // database IDs are positive sequence numbers
		case int:
			buf = msgpack.AppendUint(buf, uint64(v)) //nolint:gosec // small non-negative constants
		case string:
			var err error
			if buf, err = msgpack.AppendString(buf, v); err != nil {
				panic(err) // a SHA is 40 bytes; nothing the twin encodes is 64 KiB
			}
		}
	}
	return string(kind) + "_" + base64.RawURLEncoding.EncodeToString(buf)
}

// NodeInRepo is the node ID of an entity of a pull request domain kind
// (PullRequest, PullRequestReview, ReviewComment, ReviewThread, IssueComment,
// Label, Milestone): the kind and the MessagePack array [0, repositoryID,
// ID], or [2, repositoryID, ID] for a workflow run (firstInRepo).
func NodeInRepo(kind Kind, repoID, id int64) string {
	return nodeIn(kind, msgpack.Array3, int(firstInRepo(kind)), repoID, id)
}

// NodeReaction is a reaction's node ID: [subject, repositoryID, subjectID,
// reactionID], where subjectID is the database ID of what it is on.
func NodeReaction(on ReactionSubject, repoID, subjectID, reactionID int64) string {
	return nodeIn(Reaction, msgpack.Array4, int(on), repoID, subjectID, reactionID)
}

// NodePullRequestCommit is the node ID of a commit's entry in a pull
// request's commit list: [0, repositoryID, pullRequestID, "<sha>"].
func NodePullRequestCommit(repoID, pullID int64, sha string) string {
	return nodeIn(PullRequestCommit, msgpack.Array4, 0, repoID, pullID, sha)
}

// ParsePullRequestCommitNode is the inverse of NodePullRequestCommit.
func ParsePullRequestCommitNode(id string) (repoID, pullID int64, sha string, err error) {
	ns, rest, err := parseArray4(id, PullRequestCommit, 3)
	if err != nil {
		return 0, 0, "", err
	}
	sha, rest, err = msgpack.ReadString(rest)
	if err != nil || len(rest) != 0 || ns[0] != 0 {
		return 0, 0, "", fmt.Errorf("%w: %w: %q is not a [0, repository, pull request, sha] MessagePack array", ErrNodeID, ErrNodeTemplate, id)
	}
	return ns[1], ns[2], sha, nil
}

// ParseReactionNode is the reaction's own ID in a NodeReaction. The parts
// before it say what the reaction is on: a reader compares the ID the
// reaction it finds has with the one it was given.
func ParseReactionNode(id string) (reactionID int64, err error) {
	ns, rest, err := parseArray4(id, Reaction, 4)
	if err != nil {
		return 0, err
	}
	if len(rest) != 0 {
		return 0, fmt.Errorf("%w: %w: %q has more than a reaction's ID", ErrNodeID, ErrNodeTemplate, id)
	}
	return ns[3], nil
}

// parseArray4 reads a node ID of kind whose body is a MessagePack array of
// four: its first n parts, integers, and the bytes after them.
func parseArray4(id string, kind Kind, n int) (ns []int64, rest []byte, err error) {
	body, ok := strings.CutPrefix(id, string(kind)+"_")
	if !ok {
		return nil, nil, fmt.Errorf("%w: %q is not a %s ID", ErrNodeID, id, kind)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) == 0 || raw[0] != msgpack.Array4 {
		return nil, nil, fmt.Errorf("%w: %w: %q is not a MessagePack array of four", ErrNodeID, ErrNodeTemplate, id)
	}
	rest = raw[1:]
	for range n {
		var u uint64
		if u, rest, err = msgpack.ReadUint(rest); err != nil || u > math.MaxInt64 {
			return nil, nil, fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
		}
		ns = append(ns, int64(u))
	}
	return ns, rest, nil
}

// NodeCommit is a commit's node ID: [0, repositoryID, "<sha>"].
func NodeCommit(repoID int64, sha string) string {
	return nodeIn(Commit, msgpack.Array3, 0, repoID, sha)
}

// LegacyCommitsBefore is the committer date before which GitHub gives a
// commit its legacy node ID. Believed: every commit the captures show
// committed by 2021-03-04 had one, in every answer that named it (pr-bumps
// 165, git-rest 132 and 656, scopes 123), and every one committed from
// 2026-11-29 on (2099 included, git-rest 138) the new one; GitHub's new
// format came in during 2021, so the line is drawn at 2022, and which of
// the commit's dates decides is believed too.
var LegacyCommitsBefore = time.Date(2022, 1, 1, 0, 0, 0, 0, time.UTC) //nolint:gochecknoglobals // a constant date

// CommitNode is a commit's node ID as GitHub gives it: NodeCommit, or for a
// commit committed before LegacyCommitsBefore the legacy format, base64 of
// "06:Commit", the repository's ID, ":" and the SHA (captured, pr-bumps
// 165: "06:Commit1475519025:ffeb26e...").
func CommitNode(repoID int64, sha string, committed time.Time) string {
	if committed.Before(LegacyCommitsBefore) {
		return base64.StdEncoding.EncodeToString(fmt.Appendf(nil, "06:Commit%d:%s", repoID, sha))
	}
	return NodeCommit(repoID, sha)
}

// TeamNode is a team's node ID: "T_" and the MessagePack array [0,
// organisationID, teamID].
func TeamNode(orgID, teamID int64) string {
	return nodeIn(Team, msgpack.Array3, 0, orgID, teamID)
}

// ParseRepoNode is the inverse of NodeInRepo (and of TeamNode, with the
// organisation's ID in place of the repository's). It accepts only the shape
// NodeInRepo gives the kind; the other prefixes have no parser yet.
func ParseRepoNode(id string) (kind Kind, repoID, entityID int64, err error) {
	prefix, body, ok := strings.Cut(id, "_")
	if !ok || prefix == "" {
		return "", 0, 0, fmt.Errorf("%w: %q has no kind prefix", ErrNodeID, id)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return "", 0, 0, fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) < 3 || raw[0] != msgpack.Array3 || raw[1] != firstInRepo(Kind(prefix)) {
		return "", 0, 0, fmt.Errorf("%w: %w: %q is not a [%d, repository, id] MessagePack array", ErrNodeID, ErrNodeTemplate, id, firstInRepo(Kind(prefix)))
	}
	repo, rest, err := msgpack.ReadUint(raw[2:])
	if err != nil {
		return "", 0, 0, fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
	}
	n, rest, err := msgpack.ReadUint(rest)
	if err != nil || len(rest) != 0 || n > math.MaxInt64 || repo > math.MaxInt64 {
		return "", 0, 0, fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
	}
	return Kind(prefix), int64(repo), int64(n), nil
}

// ParseCommitNode is the inverse of CommitNode: the repository's ID and the
// SHA of a "C_" node ID or a legacy commit ID.
func ParseCommitNode(id string) (repoID int64, sha string, err error) {
	if raw, err := base64.StdEncoding.DecodeString(id); err == nil {
		if rest, ok := strings.CutPrefix(string(raw), "06:Commit"); ok {
			repo, sha, ok := strings.Cut(rest, ":")
			n, err := strconv.ParseInt(repo, 10, 64)
			if !ok || err != nil || n <= 0 || strconv.FormatInt(n, 10) != repo || sha == "" {
				return 0, "", fmt.Errorf("%w: %w: %q is not a legacy commit ID", ErrNodeID, ErrNodeTemplate, id)
			}
			return n, sha, nil
		}
	}
	return parseRepoString(id, Commit, "commit", "sha", "SHA")
}

// parseRepoString parses a node ID of kind whose body is the MessagePack
// array [0, repositoryID, "<what>"]: a commit's SHA, a ref's name. noun
// and label name the ID and the string in its errors.
func parseRepoString(id string, kind Kind, noun, what, label string) (int64, string, error) {
	prefix, body, ok := strings.Cut(id, "_")
	if !ok || prefix != string(kind) {
		return 0, "", fmt.Errorf("%w: %q is not a %s ID", ErrNodeID, id, noun)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return 0, "", fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) < 3 || raw[0] != msgpack.Array3 || raw[1] != 0x00 {
		return 0, "", fmt.Errorf("%w: %w: %q is not a [0, repository, %s] MessagePack array", ErrNodeID, ErrNodeTemplate, id, what)
	}
	repo, rest, err := msgpack.ReadUint(raw[2:])
	if err != nil || repo > math.MaxInt64 {
		return 0, "", fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
	}
	str, rest, err := msgpack.ReadString(rest)
	if err != nil || len(rest) != 0 {
		return 0, "", fmt.Errorf("%w: %w: %q has a malformed %s", ErrNodeID, ErrNodeTemplate, id, label)
	}
	return int64(repo), str, nil
}
