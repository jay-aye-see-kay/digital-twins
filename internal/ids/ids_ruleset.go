package ids

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// Ruleset is the node ID prefix of a ruleset (card 227).
const Ruleset Kind = "RRS"

// The node ID prefixes of what is in a ruleset (card 231), inferred from
// GraphQL's type names and Ruleset's: no document and no capture has one
// (docs/rulesets.md R92).
const (
	RepositoryRule     Kind = "RRU"
	RulesetBypassActor Kind = "RRBA"
)

// rulesetOwner is what a repository's ruleset names as its source.
const rulesetOwner = "Repository"

// NodeRuleset is the node ID of a repository's ruleset: [0, "Repository",
// repositoryID, rulesetID]. Believed: the example in GitHub's REST description,
// RRS_lACkVXNlcgQB, is [0, "User", 4, 1], so the array names the kind of its
// source, which for these is a repository.
func NodeRuleset(repoID, rulesetID int64) string {
	return nodeIn(Ruleset, msgpack.Array4, 0, rulesetOwner, repoID, rulesetID)
}

// ParseRulesetNode is the inverse of NodeRuleset. One whose source isn't a
// repository is well formed and names no repository's: both IDs are 0, which
// find nothing.
func ParseRulesetNode(id string) (repoID, rulesetID int64, err error) {
	rest, err := rulesetParts(id, Ruleset)
	if err != nil {
		return 0, 0, err
	}
	owner, rest, err := msgpack.ReadString(rest)
	if err != nil {
		return 0, 0, malformedRuleset(id)
	}
	if repoID, rulesetID, rest, err = twoIDs(id, rest); err != nil {
		return 0, 0, err
	}
	if len(rest) != 0 {
		return 0, 0, malformedRuleset(id)
	}
	if owner != rulesetOwner {
		return 0, 0, nil
	}
	return repoID, rulesetID, nil
}

// InRuleset is what the node ID of a rule or a bypass actor names: the ruleset
// it is in, and which of its own it is. GitHub's have a database ID there,
// which nothing the twin knows gives them, so Key is the twin's: a rule's type,
// of which a ruleset has one, or who a bypass actor is. So an edit that keeps
// it keeps the ID.
type InRuleset struct {
	Kind              Kind
	RepoID, RulesetID int64
	Key               string
}

// Node is its node ID: the MessagePack array [0, repositoryID, rulesetID, key].
func (n InRuleset) Node() string {
	return nodeIn(n.Kind, msgpack.Array4, 0, n.RepoID, n.RulesetID, n.Key)
}

// ParseInRuleset is the inverse of InRuleset.Node, for an ID of the kind.
func ParseInRuleset(id string, kind Kind) (InRuleset, error) {
	out := InRuleset{Kind: kind}
	rest, err := rulesetParts(id, kind)
	if err != nil {
		return InRuleset{}, err
	}
	if out.RepoID, out.RulesetID, rest, err = twoIDs(id, rest); err != nil {
		return InRuleset{}, err
	}
	if out.Key, rest, err = msgpack.ReadString(rest); err != nil || len(rest) != 0 {
		return InRuleset{}, malformedRuleset(id)
	}
	return out, nil
}

// rulesetParts are the bytes of a node ID of the kind after its [0.
func rulesetParts(id string, kind Kind) ([]byte, error) {
	body, ok := strings.CutPrefix(id, string(kind)+"_")
	if !ok {
		return nil, fmt.Errorf("%w: %q isn't a %s_ ID", ErrNodeID, id, kind)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) < 3 || raw[0] != msgpack.Array4 || raw[1] != 0x00 {
		return nil, malformedRuleset(id)
	}
	return raw[2:], nil
}

func malformedRuleset(id string) error {
	return fmt.Errorf("%w: %w: %q is not a ruleset's MessagePack array", ErrNodeID, ErrNodeTemplate, id)
}

func twoIDs(id string, b []byte) (first, second int64, rest []byte, err error) {
	x, b, err := msgpack.ReadUint(b)
	if err != nil {
		return 0, 0, nil, malformedRuleset(id)
	}
	y, b, err := msgpack.ReadUint(b)
	if err != nil || x > math.MaxInt64 || y > math.MaxInt64 {
		return 0, 0, nil, malformedRuleset(id)
	}
	return int64(x), int64(y), b, nil
}
