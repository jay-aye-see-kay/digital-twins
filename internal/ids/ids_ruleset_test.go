package ids

import (
	"errors"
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

func TestParseRulesetNode(t *testing.T) {
	t.Parallel()
	if repo, id, err := ParseRulesetNode(NodeRuleset(70000, 9)); err != nil || repo != 70000 || id != 9 {
		t.Errorf("a repository's: %d, %d, %v", repo, id, err)
	}
	// Another source's is well formed, and no repository's.
	if repo, id, err := ParseRulesetNode("RRS_lACkVXNlcgQB"); err != nil || repo != 0 || id != 0 {
		t.Errorf("a user's: %d, %d, %v", repo, id, err)
	}
	for _, x := range []InRuleset{{RepositoryRule, 4, 1, "deletion"}, {RulesetBypassActor, 70000, 9, "team:12"}} {
		if got, err := ParseInRuleset(x.Node(), x.Kind); err != nil || got != x {
			t.Errorf("%s: %+v, %v", x.Node(), got, err)
		}
	}
	for id, template := range map[string]bool{
		"RRS_!": false, "BPR_kwAEAQ": false, "RRS": false,
		NodeInRepo(Ruleset, 4, 1):                                true, // three elements
		"RRS_" + InRuleset{RepositoryRule, 4, 1, "x"}.Node()[4:]: true, // no source
		nodeIn(Ruleset, msgpack.Array4, 0, "Repository", 4):      true, // cut short
		NodeRuleset(4, 1) + "AA":                                 true, // too long
	} {
		_, _, err := ParseRulesetNode(id)
		if !errors.Is(err, ErrNodeID) || errors.Is(err, ErrNodeTemplate) != template {
			t.Errorf("%s: %v", id, err)
		}
	}
	for _, id := range []string{NodeInRepo(RepositoryRule, 4, 1), nodeIn(RepositoryRule, msgpack.Array4, 0, 4, 1), nodeIn(RepositoryRule, msgpack.Array4, 0, 4, "x", "y"), nodeIn(RepositoryRule, msgpack.Array4, 0, "x", 4, "y"), nodeIn(RepositoryRule, msgpack.Array4, 0, 4, 1, 1)} {
		if _, err := ParseInRuleset(id, RepositoryRule); !errors.Is(err, ErrNodeTemplate) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := ParseInRuleset(NodeRuleset(4, 1), RepositoryRule); !errors.Is(err, ErrNodeID) {
		t.Errorf("another kind's: %v", err)
	}
}
