package ids

import (
	"errors"
	"testing"
)

func TestRefNodeMatchesCapturedGitHubID(t *testing.T) {
	t.Parallel()
	// git-rest step 007: refs/heads/main of repository 1482332391.
	const github = "REF_kwDOWFqY569yZWZzL2hlYWRzL21haW4"
	if got := NodeRef(1482332391, "refs/heads/main"); got != github {
		t.Errorf("NodeRef = %q, want %q", got, github)
	}
	repo, name, err := ParseRefNode(github)
	if err != nil || repo != 1482332391 || name != "refs/heads/main" {
		t.Errorf("ParseRefNode = %d %q %v", repo, name, err)
	}
	for _, bad := range []string{"", "REF_", "C_" + github[4:], NodeCommit(1, "x"), "REF_!!", github + "AA"} {
		if _, _, err := ParseRefNode(bad); !errors.Is(err, ErrNodeID) {
			t.Errorf("%q: %v; want ErrNodeID", bad, err)
		}
	}
}

// TestNodeGitObject reproduces the captured blob and tag IDs (git-rest 016
// and 224, repository 1482332391).
func TestNodeGitObject(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		kind      Kind
		sha, want string
	}{
		{Blob, "ce836e496d0bc8d6ba541d8adb54c06bd1554e2e", "B_kwDOWFqY59oAKGNlODM2ZTQ5NmQwYmM4ZDZiYTU0MWQ4YWRiNTRjMDZiZDE1NTRlMmU"},
		{Tag, "a9822182f3e889f636e925705b05f32e16e0959a", "TA_kwDOWFqY59oAKGE5ODIyMTgyZjNlODg5ZjYzNmU5MjU3MDViMDVmMzJlMTZlMDk1OWE"},
	} {
		if got := NodeGitObject(c.kind, 1482332391, c.sha); got != c.want {
			t.Errorf("%s %s: %s, want %s", c.kind, c.sha, got, c.want)
		}
	}
}
