package ids

import (
	"testing"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// The shape is that of the one example there is, in GitHub's REST description
// (repository-ruleset), whose source is a user.
func TestNodeRuleset(t *testing.T) {
	t.Parallel()
	if got := nodeIn(Ruleset, msgpack.Array4, 0, "User", 4, 1); got != "RRS_lACkVXNlcgQB" {
		t.Errorf("GitHub's example: %s", got)
	}
	if a, b := NodeRuleset(4, 1), NodeRuleset(4, 2); a != "RRS_lACqUmVwb3NpdG9yeQQB" || a == b {
		t.Errorf("a repository's: %s, %s", a, b)
	}
}
