package prdomain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Required status checks (card 144, docs/domain-checks.md "Causes"): an
// admin seeds what a branch requires of statuses and check runs. With
// review_rule_set it is the branch's one rule, which BranchProtectionRule
// shows; the API that writes protection is milestone 6's, so this event
// comes from a story or /_twin/events only. Every rule here is believed.

// TypeBranchChecksRuleSet is an admin setting a branch's required status
// checks.
const TypeBranchChecksRuleSet eventlog.Type = "branch_checks_rule_set"

func rulePayloads() []eventlog.Payload {
	return []eventlog.Payload{BranchChecksRuleSet{}}
}

// MaxRequiredChecks is how many contexts one rule may require. GitHub
// documents no cap the twin can cite; it refuses more than this by name
// (ErrBranchRuleUnmodelled) rather than guess one.
const MaxRequiredChecks = 100

// maxRequiredContext is the longest context a rule may name, in characters:
// a status's own context cap.
const maxRequiredContext = 255

var (
	// ErrBranchRulePattern is a rule whose branch is a glob pattern
	// ("release/*"): GitHub's rules match branches by fnmatch pattern, the
	// twin's are per branch. It wraps eventlog.ErrInvalid.
	ErrBranchRulePattern = fmt.Errorf("%w: branch rules are per branch, not patterns", eventlog.ErrInvalid)
	// ErrBranchRuleUnmodelled is a checks rule no document settles: the
	// same context required twice, or more than MaxRequiredChecks. It is
	// wrapped with eventlog.ErrInvalid.
	ErrBranchRuleUnmodelled = errors.New("branch checks rule not modelled")
)

// RequiredCheck is one context a branch requires: a status's context or a
// check run's name, and, when AppID is set, the App whose check run (or
// whose bot's status) must report it. Left out, any source satisfies it:
// GitHub's "any" (believed; GitHub's API, given none, picks the App that
// last set the context, which the twin doesn't model).
type RequiredCheck struct {
	Context string `json:"context"`
	AppID   *int64 `json:"app_id,omitempty"`
}

// BranchChecksRuleSet is a repository admin setting the status checks a
// branch requires before a pull request into it merges. Strict is GitHub's
// "require branches to be up to date before merging". It replaces the
// branch's previous checks rule; no Checks and Strict false clears it,
// leaving the review rule (review_rule_set) as it is. Seeded only: the
// protection API is milestone 6's.
type BranchChecksRuleSet struct {
	Repo   string          `json:"repo"`
	Branch string          `json:"branch"`
	Checks []RequiredCheck `json:"checks,omitempty"`
	Strict bool            `json:"strict,omitempty"`
}

// EventType implements eventlog.Payload.
func (BranchChecksRuleSet) EventType() eventlog.Type { return TypeBranchChecksRuleSet }

// ChecksRule is what a branch requires of checks, from
// branch_checks_rule_set.
type ChecksRule struct {
	Checks []RequiredCheck
	Strict bool
}

// isPattern says whether a branch names a glob pattern, as GitHub's rules
// may (fnmatch's special characters).
func isPattern(branch string) bool { return strings.ContainsAny(branch, "*?[]") }

func (p BranchChecksRuleSet) check(d *Domain, ev eventlog.Event) error {
	a, err := d.repoAccess(ev, p.Repo, orgdomain.Admin)
	if err != nil {
		return err
	}
	if isPattern(p.Branch) {
		return fmt.Errorf("%w: %q", ErrBranchRulePattern, p.Branch)
	}
	if err := validBranch(p.Branch); err != nil {
		return err
	}
	if _, ok := d.git(a.rs).Tip(p.Branch); !ok {
		return fmt.Errorf("%w: branch %q in %s", eventlog.ErrReference, p.Branch, p.Repo)
	}
	if len(p.Checks) > MaxRequiredChecks {
		return fmt.Errorf("%w: %w: %d required checks (the twin allows %d)", eventlog.ErrInvalid, ErrBranchRuleUnmodelled, len(p.Checks), MaxRequiredChecks)
	}
	seen := map[string]bool{}
	for _, c := range p.Checks {
		if strings.TrimSpace(c.Context) == "" || utf8.RuneCountInString(c.Context) > maxRequiredContext {
			return fmt.Errorf("%w: required check context %q", eventlog.ErrInvalid, c.Context)
		}
		if c.AppID != nil {
			if _, ok := d.org.AppSlug(*c.AppID); !ok {
				return fmt.Errorf("%w: App %d", eventlog.ErrReference, *c.AppID)
			}
		}
		if seen[c.Context] {
			return fmt.Errorf("%w: %w: context %q required twice", eventlog.ErrInvalid, ErrBranchRuleUnmodelled, c.Context)
		}
		seen[c.Context] = true
	}
	return nil
}

func (p BranchChecksRuleSet) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	if len(p.Checks) == 0 && !p.Strict {
		delete(rs.checksRules, p.Branch)
		return
	}
	rs.checksRules[p.Branch] = ChecksRule{Checks: append([]RequiredCheck(nil), p.Checks...), Strict: p.Strict}
}
