package prdomain

import (
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Branch protection rules (card 166, docs/domain-branch-protection.md): an
// admin making, changing and removing a repository's rules, one per pattern.
// The three events are the three actions of GitHub's branch_protection_rule
// webhook, and each carries the whole rule as it stands after. Every branch
// question is asked of one rule, the branch's effective rule.

// The branch protection rule event types.
const (
	TypeBranchProtectionRuleCreated eventlog.Type = "branch_protection_rule_created"
	TypeBranchProtectionRuleEdited  eventlog.Type = "branch_protection_rule_edited"
	TypeBranchProtectionRuleDeleted eventlog.Type = "branch_protection_rule_deleted"
)

func rulePayloads() []eventlog.Payload {
	return []eventlog.Payload{BranchProtectionRuleCreated{}, BranchProtectionRuleEdited{}, BranchProtectionRuleDeleted{}}
}

var (
	// ErrProtectionUnmodelled is a rule, or something done under one, that the
	// twin doesn't model: a case no document settles. It is wrapped with eventlog.ErrInvalid, and is the
	// twin's refusal, not GitHub's.
	ErrProtectionUnmodelled = errors.New("branch protection not modelled")
	// ErrProtectionPlan is a rule on a private repository whose organisation
	// is on the Free plan, which has no protected branches there. It is
	// wrapped with eventlog.ErrNotAllowed.
	ErrProtectionPlan = errors.New("the plan has no protected branches for a private repository")
)

// BranchProtectionRuleCreated is an admin protecting the branches a pattern
// matches, existing or not. The rule's database ID is this event's sequence.
type BranchProtectionRuleCreated struct {
	Repo string `json:"repo"`
	// Pattern is a branch's name or a wildcard (MatchesBranch).
	Pattern string         `json:"pattern"`
	Rule    ProtectionRule `json:"rule"`
}

// BranchProtectionRuleEdited is an admin changing a rule's settings, its
// pattern or both. The rule keeps its ID, and so its place among wildcards.
type BranchProtectionRuleEdited struct {
	Repo    string `json:"repo"`
	Pattern string `json:"pattern"`
	// NewPattern is what the pattern becomes, "" if it stays.
	NewPattern string `json:"new_pattern,omitempty"`
	// Rule is all of the settings as they stand after, not those that change.
	Rule ProtectionRule `json:"rule"`
}

// BranchProtectionRuleDeleted is an admin removing a rule.
type BranchProtectionRuleDeleted struct {
	Repo    string `json:"repo"`
	Pattern string `json:"pattern"`
}

// EventType implements eventlog.Payload.
func (BranchProtectionRuleCreated) EventType() eventlog.Type { return TypeBranchProtectionRuleCreated }

// EventType implements eventlog.Payload.
func (BranchProtectionRuleEdited) EventType() eventlog.Type { return TypeBranchProtectionRuleEdited }

// EventType implements eventlog.Payload.
func (BranchProtectionRuleDeleted) EventType() eventlog.Type { return TypeBranchProtectionRuleDeleted }

// patternChars are what a pattern may have that a branch's name may not:
// fnmatch's special characters, and braces and commas, which it takes as they
// are.
const patternChars = `*?[]\!^{},`

// ValidPattern refuses a pattern that no branch's name could match because it
// isn't one, whatever its special characters stand for.
func ValidPattern(pattern string) error {
	plain := strings.Map(func(c rune) rune {
		if strings.ContainsRune(patternChars, c) {
			return 'x'
		}
		return c
	}, pattern)
	if validBranch(plain) != nil {
		return fmt.Errorf("%w: %q is not a pattern for branch names", eventlog.ErrInvalid, pattern)
	}
	return nil
}
