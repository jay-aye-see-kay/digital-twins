package ids

import (
	"encoding/base64"
	"fmt"
	"math"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/msgpack"
)

// Node ID prefixes of who a branch protection rule's lists name (card 176),
// believed from GraphQL's type names: no capture read one
// (docs/domain-branch-protection.md B4).
const (
	PushAllowance              Kind = "PA"
	BypassForcePushAllowance   Kind = "BFPA"
	BypassPullRequestAllowance Kind = "BPRA"
	ReviewDismissalAllowance   Kind = "RDA"
)

// NodeAllowance is an allowance's node ID: the kind, which says what list, and
// the MessagePack array [0, repositoryID, ruleID, actorID], the actor being a
// user, an App or a team. So an edit of the rule that keeps someone keeps the
// ID.
func NodeAllowance(kind Kind, repoID, ruleID, actorID int64) string {
	return nodeIn(kind, msgpack.Array4, 0, repoID, ruleID, actorID)
}

// Allowance is what an allowance's node ID names.
type Allowance struct {
	Kind                    Kind
	RepoID, RuleID, ActorID int64
}

// ParseAllowanceNode is the inverse of NodeAllowance.
func ParseAllowanceNode(id string) (Allowance, error) {
	prefix, body, ok := strings.Cut(id, "_")
	if !ok || prefix == "" {
		return Allowance{}, fmt.Errorf("%w: %q has no kind prefix", ErrNodeID, id)
	}
	raw, err := base64.RawURLEncoding.DecodeString(body)
	if err != nil {
		return Allowance{}, fmt.Errorf("%w: %q: %w", ErrNodeID, id, err)
	}
	if len(raw) < 3 || raw[0] != msgpack.Array4 || raw[1] != 0x00 {
		return Allowance{}, fmt.Errorf("%w: %w: %q is not a [0, repository, rule, actor] MessagePack array", ErrNodeID, ErrNodeTemplate, id)
	}
	var parts [3]int64
	rest := raw[2:]
	for i := range parts {
		var n uint64
		if n, rest, err = msgpack.ReadUint(rest); err != nil || n > math.MaxInt64 {
			return Allowance{}, fmt.Errorf("%w: %w: %q has a malformed integer", ErrNodeID, ErrNodeTemplate, id)
		}
		parts[i] = int64(n)
	}
	if len(rest) != 0 {
		return Allowance{}, fmt.Errorf("%w: %w: %q has more than four elements", ErrNodeID, ErrNodeTemplate, id)
	}
	return Allowance{Kind: Kind(prefix), RepoID: parts[0], RuleID: parts[1], ActorID: parts[2]}, nil
}
