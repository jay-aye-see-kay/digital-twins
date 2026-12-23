package ids

import "github.com/jay-aye-see-kay/digital-twins/internal/msgpack"

// Ruleset is the node ID prefix of a ruleset (card 227).
const Ruleset Kind = "RRS"

// NodeRuleset is the node ID of a repository's ruleset: [0, "Repository",
// repositoryID, rulesetID]. Believed: the example in GitHub's REST description,
// RRS_lACkVXNlcgQB, is [0, "User", 4, 1], so the array names the kind of its
// source, which for these is a repository.
func NodeRuleset(repoID, rulesetID int64) string {
	return nodeIn(Ruleset, msgpack.Array4, 0, "Repository", repoID, rulesetID)
}
