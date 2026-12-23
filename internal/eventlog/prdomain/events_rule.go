package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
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
	// ErrProtectionUnmodelled is a rule the twin doesn't model: a setting
	// whose effect isn't built (ProtectionRule.unbuilt), or a case no
	// document settles. It is wrapped with eventlog.ErrInvalid, and is the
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

func (p BranchProtectionRuleCreated) check(d *Domain, ev eventlog.Event) error {
	a, err := d.ruleAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	if err := a.rs.checkNewPattern(p.Pattern); err != nil {
		return err
	}
	return d.checkRule(a.info, p.Rule, nil)
}

func (p BranchProtectionRuleCreated) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	r := &protection{id: ev.Seq, pattern: p.Pattern}
	d.setRule(rs, r, p.Rule)
	rs.rules = append(rs.rules, r)
}

func (p BranchProtectionRuleEdited) check(d *Domain, ev eventlog.Event) error {
	a, err := d.ruleAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	if err := a.rs.checkHasRule(p.Pattern); err != nil {
		return err
	}
	was := a.rs.ruleFor(p.Pattern)
	if p.NewPattern != "" {
		if err := a.rs.checkNewPattern(p.NewPattern); err != nil {
			return err
		}
	}
	return d.checkRule(a.info, p.Rule, was)
}

func (p BranchProtectionRuleEdited) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	r := rs.ruleFor(p.Pattern)
	if p.NewPattern != "" {
		r.pattern = p.NewPattern
	}
	d.setRule(rs, r, p.Rule)
}

func (p BranchProtectionRuleDeleted) check(d *Domain, ev eventlog.Event) error {
	a, err := d.ruleAccess(ev, p.Repo)
	if err != nil {
		return err
	}
	return a.rs.checkHasRule(p.Pattern)
}

func (p BranchProtectionRuleDeleted) apply(d *Domain, _ eventlog.Event) {
	rs := d.state(p.Repo)
	rs.rules = slices.DeleteFunc(rs.rules, func(r *protection) bool { return r.pattern == p.Pattern })
}

// ruleAccess is repoAccess for a rule event: admin, on a repository whose
// plan has protected branches.
func (d *Domain) ruleAccess(ev eventlog.Event, repo string) (access, error) {
	a, err := d.repoAccess(ev, repo, orgdomain.Admin)
	if err != nil {
		return access{}, err
	}
	return a, CheckPlan(a.info)
}

// checkNewPattern checks a pattern a rule is to take: one a branch's name can
// match, that no rule of the repository has. Case counts (B2).
func (rs *repoState) checkNewPattern(pattern string) error {
	if err := validPattern(pattern); err != nil {
		return err
	}
	if rs.ruleFor(pattern) != nil {
		return fmt.Errorf("%w: a rule for %q in %s", eventlog.ErrExists, pattern, rs.fullName)
	}
	return nil
}

func (rs *repoState) checkHasRule(pattern string) error {
	if rs.ruleFor(pattern) == nil {
		return fmt.Errorf("%w: a rule for %q in %s", eventlog.ErrReference, pattern, rs.fullName)
	}
	return nil
}

// patternChars are what a pattern may have that a branch's name may not:
// fnmatch's special characters, and braces and commas, which it takes as they
// are.
const patternChars = `*?[]\!^{},`

// validPattern refuses a pattern that no branch's name could match because it
// isn't one, whatever its special characters stand for.
func validPattern(pattern string) error {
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

// protection is one of a repository's rules.
type protection struct {
	id      int64 // its database ID: its created event's sequence
	pattern string
	// set is its settings; its actor lists are in listed, by name, and nil
	// here.
	set    ProtectionRule
	listed map[string]actorIDs
}

func (d *Domain) setRule(rs *repoState, r *protection, set ProtectionRule) {
	info, _ := d.org.Repo(rs.fullName)
	set = set.Kept()
	r.set, r.listed = withLists(set, nil), map[string]actorIDs{}
	for _, l := range set.ActorLists() {
		if l.Who != nil {
			r.listed[l.Name], _ = d.resolve(info, *l.Who) // Check passed, so everyone is there
		}
	}
}

// withLists is a copy of a rule, sharing nothing, with other actor lists.
func withLists(r ProtectionRule, lists map[string]*ActorList) ProtectionRule {
	r.Pushers, r.ForcePushers = lists[ListPushers], lists[ListForcePushers]
	if r.Reviews != nil {
		rv := *r.Reviews
		rv.Dismissers, rv.Bypassers = lists[ListDismissers], lists[ListBypassers]
		r.Reviews = &rv
	}
	if r.Checks != nil {
		c := *r.Checks
		c.Required = slices.Clone(c.Required)
		r.Checks = &c
	}
	return r
}

// ruleFor is the rule with exactly this pattern, or nil.
func (rs *repoState) ruleFor(pattern string) *protection {
	for _, r := range rs.rules {
		if r.pattern == pattern {
			return r
		}
	}
	return nil
}

// effectiveRule is the one rule that applies to a branch, existing or not, or
// nil: what every question about a branch's protection is asked of. rules are
// in the order they were made, as EffectivePattern needs.
func (rs *repoState) effectiveRule(branch string) *protection {
	patterns := make([]string, len(rs.rules))
	for i, r := range rs.rules {
		patterns[i] = r.pattern
	}
	if i := EffectivePattern(patterns, branch); i >= 0 {
		return rs.rules[i]
	}
	return nil
}

// protected says whether a branch has a rule (GitHub's protected branch).
func (rs *repoState) protected(branch string) bool { return rs.effectiveRule(branch) != nil }

// reviewRule is what a branch's effective rule asks of reviews, zero for
// nothing.
func (rs *repoState) reviewRule(branch string) ReviewRule {
	if r := rs.effectiveRule(branch); r != nil {
		return r.set.reviews()
	}
	return ReviewRule{}
}

// checksRule is what a branch's effective rule asks of status checks,
// nothing without one.
func (rs *repoState) checksRule(branch string) ChecksRule {
	r := rs.effectiveRule(branch)
	if r == nil || r.set.Checks == nil {
		return ChecksRule{}
	}
	return *r.set.Checks
}

// RuleInfo is a rule as the index has it, its actors as they are called now:
// what a command that changes part of a rule starts from, and what tests
// compare with the projection.
type RuleInfo struct {
	ID      int64
	Pattern string
	Rule    ProtectionRule
}

func (d *Domain) ruleInfo(r *protection) RuleInfo {
	lists := map[string]*ActorList{}
	for name, ids := range r.listed {
		lists[name] = d.named(ids)
	}
	// Those two let their actors through, so one left with nobody is off.
	lists[ListBypassers], lists[ListForcePushers] = lists[ListBypassers].Granted(), lists[ListForcePushers].Granted()
	return RuleInfo{ID: r.id, Pattern: r.pattern, Rule: withLists(r.set, lists)}
}

// Rules are a repository's rules, in the order they were made.
func (d *Domain) Rules(repo string) []RuleInfo {
	rs := d.current(repo)
	if rs == nil {
		return nil
	}
	out := make([]RuleInfo, len(rs.rules))
	for i, r := range rs.rules {
		out[i] = d.ruleInfo(r)
	}
	return out
}

// EffectiveRule is the rule that applies to a branch of a repository,
// existing or not, and whether one does.
func (d *Domain) EffectiveRule(repo, branch string) (RuleInfo, bool) {
	rs := d.current(repo)
	if rs == nil {
		return RuleInfo{}, false
	}
	r := rs.effectiveRule(branch)
	if r == nil {
		return RuleInfo{}, false
	}
	return d.ruleInfo(r), true
}
