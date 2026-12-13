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
