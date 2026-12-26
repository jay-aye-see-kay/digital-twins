package ids

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

// The observed pairs are real node IDs read from the ghtwin-lab test org on
// 2026-11-29 (GraphQL id, databaseId).
func TestNodeMatchesObservedGitHubIDs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		kind Kind
		db   int64
		want string
	}{
		{Organization, 362307611, "O_kgDOFZhgGw"},
		{User, 362317378, "U_kgDOFZiGQg"},
		{User, 362305765, "U_kgDOFZhY5Q"},
		{Repository, 1475519025, "R_kgDOV_KiMQ"},
		{Repository, 1475568571, "R_kgDOV_Njuw"},
	}
	for _, tt := range tests {
		if got := Node(tt.kind, tt.db); got != tt.want {
			t.Errorf("Node(%s, %d) = %q, want %q", tt.kind, tt.db, got, tt.want)
		}
	}
}

func TestNodeRoundTripsAtEveryWidth(t *testing.T) {
	t.Parallel()

	for _, db := range []int64{0, 1, 127, 128, 255, 256, 65535, 65536, 1<<32 - 1, 1 << 32, 1<<53 + 7} {
		kind, got, err := ParseNode(Node(Bot, db))
		if err != nil {
			t.Fatalf("ParseNode(Node(%d)): %v", db, err)
		}
		if kind != Bot || got != db {
			t.Errorf("round trip of %d gave %s %d", db, kind, got)
		}
	}
}

func TestNodeIsDeterministicAndOrdered(t *testing.T) {
	t.Parallel()

	first, second := Node(User, Database(5)), Node(User, Database(5))
	if first != second {
		t.Error("the same sequence gave different node IDs")
	}
	if Database(5) >= Database(6) {
		t.Error("database IDs must rise with the sequence")
	}
}

func TestParseNodeRejectsMalformedIDs(t *testing.T) {
	t.Parallel()

	for _, id := range []string{"", "nounderscore", "_kgDOFZhgGw", "O_!!!", "O_", "O_kg", "MDExOlB1bGxSZXF1ZXN0MQ==", "O_kgDOFZhgGwAA"} {
		if _, _, err := ParseNode(id); !errors.Is(err, ErrNodeID) {
			t.Errorf("ParseNode(%q) error = %v, want ErrNodeID", id, err)
		}
	}
}

func TestInvitationNodeMatchesObservedGitHubID(t *testing.T) {
	t.Parallel()
	// Observed 2026-11-29: invitation 82956863 of organisation 362307611.
	if got, want := InvitationNode(362307611, 82956863), "OI_kwDOFZhgG84E8dI_"; got != want {
		t.Errorf("InvitationNode = %q, want %q", got, want)
	}
}

func TestChildIDsRiseWithTheSequence(t *testing.T) {
	t.Parallel()

	if Child(9, 1) != 9001 || Child(9, 999) != 9999 {
		t.Errorf("Child(9, 1) = %d, Child(9, 999) = %d", Child(9, 1), Child(9, 999))
	}
	if Child(9, ChildrenPerSequence-1) >= Child(10, 1) {
		t.Error("the last child of one event must come before the first child of the next")
	}
}

func TestRepoNodeRoundTripsAndNamesTheRepository(t *testing.T) {
	t.Parallel()

	for _, kind := range []Kind{PullRequest, PullRequestReview, ReviewComment, ReviewThread, IssueComment, Label, Milestone} {
		id := NodeInRepo(kind, 1475519025, 4622141622)
		gotKind, repo, entity, err := ParseRepoNode(id)
		if err != nil || gotKind != kind || repo != 1475519025 || entity != 4622141622 {
			t.Errorf("%s: parse %q = %s %d %d, %v", kind, id, gotKind, repo, entity, err)
		}
	}
	// The repository's ID is part of the node ID: the same entity in another
	// repository is a different node.
	if NodeInRepo(PullRequest, 1, 5) == NodeInRepo(PullRequest, 2, 5) {
		t.Error("the repository must change the node ID")
	}
	// GitHub's PR node IDs start "PR_kwDO" for a repository ID of this size
	// (observed 2026-11-29): 0x93 0x00 0xce.
	if got := NodeInRepo(PullRequest, 1475519025, 5385641167); got[:7] != "PR_kwDO" {
		t.Errorf("PR node ID %q does not look like GitHub's", got)
	}
}

func TestOtherNodeShapes(t *testing.T) {
	t.Parallel()

	sha := "0123456789abcdef0123456789abcdef01234567"
	for name, id := range map[string]string{
		"reaction on a pull request": NodeReaction(OnPullRequest, 7, 8, 9),
		"reaction on a comment":      NodeReaction(OnReviewComment, 7, 8, 9),
		"pull request commit":        NodePullRequestCommit(7, 8, sha),
		"commit":                     NodeCommit(7, sha),
	} {
		if _, _, _, err := ParseRepoNode(id); err == nil {
			t.Errorf("%s: %q parsed as the three-element shape", name, id)
		}
	}
	if NodeReaction(OnPullRequest, 7, 8, 9) == NodeReaction(OnIssueComment, 7, 8, 9) {
		t.Error("the subject kind must change a reaction's node ID")
	}
	if NodeCommit(7, sha) == NodeCommit(8, sha) || NodePullRequestCommit(7, 8, sha) == NodePullRequestCommit(7, 9, sha) {
		t.Error("the repository and pull request must be part of commit node IDs")
	}
}

// The node IDs of a pull request's commit and of a reaction read back, and
// an ID of another shape or kind doesn't.
func TestParsePullPartNodes(t *testing.T) {
	t.Parallel()

	const sha = "0123456789abcdef0123456789abcdef01234567"
	repo, pull, got, err := ParsePullRequestCommitNode(NodePullRequestCommit(212, 9, sha))
	if err != nil || repo != 212 || pull != 9 || got != sha {
		t.Errorf("pull request commit: %d %d %q %v", repo, pull, got, err)
	}
	for _, bad := range []string{"", "PURC_", "PURC_!!", NodeCommit(1, sha), NodeInRepo(PullRequestCommit, 1, 2), NodePullRequestCommit(1, 2, sha) + "AA"} {
		if _, _, _, err := ParsePullRequestCommitNode(bad); !errors.Is(err, ErrNodeID) {
			t.Errorf("ParsePullRequestCommitNode(%q): %v, want ErrNodeID", bad, err)
		}
	}
	if n, err := ParseReactionNode(NodeReaction(OnReviewComment, 212, 9, 70000)); err != nil || n != 70000 {
		t.Errorf("reaction: %d %v", n, err)
	}
	// GitHub's own (observed 2026-11-29).
	if n, err := ParseReactionNode("REA_lAHODKw3uc6MOSf5zgvJZPU"); err != nil || n <= 0 {
		t.Errorf("GitHub's reaction: %d %v", n, err)
	}
	for _, bad := range []string{"", "REA_", "REA_!!", NodeInRepo(Reaction, 1, 2), NodePullRequestCommit(1, 2, sha), NodeReaction(OnReview, 1, 2, 3) + "AA"} {
		if _, err := ParseReactionNode(bad); !errors.Is(err, ErrNodeID) {
			t.Errorf("ParseReactionNode(%q): %v, want ErrNodeID", bad, err)
		}
	}
}

// A commit's node ID reads back, including GitHub's own (observed
// 2026-11-29: the merge commit of cli/cli#9595).
func TestParseCommitNode(t *testing.T) {
	t.Parallel()

	sha := "0123456789abcdef0123456789abcdef01234567"
	repo, got, err := ParseCommitNode(NodeCommit(212, sha))
	if err != nil || repo != 212 || got != sha {
		t.Errorf("round trip: %d %q %v", repo, got, err)
	}
	const github = "C_kwDODKw3udoAKGM1N2EwNDVkMmQ1NTAzMzhkMjFkMGRjYmQ5YjVjMzhkMjAyNWQ3Mjg"
	if _, got, err := ParseCommitNode(github); err != nil || got != "c57a045d2d550338d21d0dcbd9b5c38d2025d728" {
		t.Errorf("GitHub's: %q %v", got, err)
	}
	if got := NodeCommit(212613049, "c57a045d2d550338d21d0dcbd9b5c38d2025d728"); got != github {
		t.Errorf("NodeCommit: %s, GitHub's is %s", got, github)
	}
	for _, bad := range []string{"", "C_", "PR_" + github[2:], NodeInRepo(PullRequest, 1, 2), "C_!!", NodeCommit(1, sha) + "AA"} {
		if _, _, err := ParseCommitNode(bad); !errors.Is(err, ErrNodeID) {
			t.Errorf("%q: %v; want ErrNodeID", bad, err)
		}
	}
}

func TestRepositoryInvitationNodeMatchesCapturedGitHubID(t *testing.T) {
	t.Parallel()
	// Captured (org-reads): invitation 347869858 to repository 1475568571.
	if got, want := RepositoryInvitationNode(1475568571, 347869858), "RI_kwDOV_Nju84UvBKi"; got != want {
		t.Errorf("RepositoryInvitationNode = %q, want %q", got, want)
	}
}

func TestTeamNode(t *testing.T) {
	// captured, graphql-shape 002: team 20988349 of ghtwin-lab (362307611)
	if got, want := TeamNode(362307611, 20988349), "T_kwDOFZhgG84BQEG9"; got != want {
		t.Fatalf("TeamNode = %q, want %q", got, want)
	}
	kind, org, team, err := ParseRepoNode("T_kwDOFZhgG84BQEG9")
	if err != nil || kind != Team || org != 362307611 || team != 20988349 {
		t.Fatalf("ParseRepoNode = %q %d %d %v", kind, org, team, err)
	}
}

func TestLegacyNodeMatchesObservedGitHubIDs(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		db   int64
		want string
	}{
		{"User", 1, "MDQ6VXNlcjE="},
		{"User", 19864447, "MDQ6VXNlcjE5ODY0NDQ3"},
		{"Organization", 81, "MDEyOk9yZ2FuaXphdGlvbjgx"},
		{"Organization", 3428, "MDEyOk9yZ2FuaXphdGlvbjM0Mjg="},
		{"Repository", 1, "MDEwOlJlcG9zaXRvcnkx"},
	} {
		got := LegacyNode(tt.name, tt.db)
		if got != tt.want {
			t.Errorf("LegacyNode(%s, %d) = %q, want %q", tt.name, tt.db, got, tt.want)
		}
		kind, db, err := ParseNode(got)
		if want, _ := LegacyKind(tt.name); err != nil || kind != want || db != tt.db {
			t.Errorf("ParseNode(%q) = %s %d %v", got, kind, db, err)
		}
	}
}

func TestLegacyAppNode(t *testing.T) {
	t.Parallel()
	// Believed: the built-in GitHub Actions App, see docs/checks.md.
	const id = "MDM6QXBwMTUzNjg="
	if got := LegacyNode("App", 15368); got != id {
		t.Errorf("LegacyNode(App, 15368) = %q, want %q", got, id)
	}
	kind, db, err := ParseNode(id)
	if err != nil || kind != App || db != 15368 {
		t.Errorf("ParseNode(%q) = %q %d %v", id, kind, db, err)
	}
}

func TestParseNodeRejectsOtherLegacyIDs(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"010:Repository", "010:Repository0", "010:Repository01", "010:Repository+1", "10:Repository1", "0010:Repository1", "09:Repository1", "010:Repository1 ", "011:PullRequest1", "04:User", "04:User01", "4:User1", "05:User1", "04:Userx", "06:Commit1:abc"} {
		id := base64.StdEncoding.EncodeToString([]byte(raw))
		if _, _, err := ParseNode(id); !errors.Is(err, ErrNodeID) {
			t.Errorf("ParseNode(%q, %s) error = %v, want ErrNodeID", id, raw, err)
		}
	}
	// Other spellings of 010:Repository1 and 010:Repository12 that Go's base64
	// reads.
	for _, id := range []string{"MDEwOlJlcG9z\naXRvcnkx", "MDEwOlJlcG9zaXRvcnkxMh=="} {
		if _, _, err := ParseNode(id); !errors.Is(err, ErrNodeID) {
			t.Errorf("ParseNode(%q) error = %v, want ErrNodeID", id, err)
		}
	}
}

func TestIssueTypeNode(t *testing.T) {
	t.Parallel()
	if got, want := IssueTypeNode(362307611, 953448203), "IT_kwDOFZhgG8441HcL"; got != want {
		t.Fatalf("IssueTypeNode = %q, want %q", got, want)
	}
	kind, org, id, err := ParseRepoNode("IT_kwDOFZhgG8441HcL")
	if err != nil || kind != IssueType || org != 362307611 || id != 953448203 {
		t.Fatalf("ParseRepoNode = %s, %d, %d, %v", kind, org, id, err)
	}
}

func TestLegacyCommitNode(t *testing.T) {
	t.Parallel()
	sha := "ffeb26edeea9cdcb745af48fc884a27a43571f8a"
	// pr-bumps 165: a commit dated 2021-03-04.
	old := CommitNode(1475519025, sha, time.Date(2021, 3, 4, 5, 6, 8, 0, time.UTC))
	if want := "MDY6Q29tbWl0MTQ3NTUxOTAyNTpmZmViMjZlZGVlYTljZGNiNzQ1YWY0OGZjODg0YTI3YTQzNTcxZjhh"; old != want {
		t.Errorf("CommitNode: %s, GitHub's is %s", old, want)
	}
	if got := CommitNode(7, sha, LegacyCommitsBefore); got != NodeCommit(7, sha) {
		t.Errorf("CommitNode at the line: %s, want the new format", got)
	}
	repo, got, err := ParseCommitNode(old)
	if err != nil || repo != 1475519025 || got != sha {
		t.Errorf("ParseCommitNode(legacy): %d %s %v", repo, got, err)
	}
	for _, bad := range []string{LegacyNode("Commit", 1), LegacyNode("User", 1)} {
		if _, _, err := ParseCommitNode(bad); err == nil {
			t.Errorf("ParseCommitNode(%q) parsed", bad)
		}
	}
}
