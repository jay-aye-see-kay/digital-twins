package prdomain

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Which branches a ruleset is about (docs/rulesets.md#the-ruleset).

// The two names a condition may have in a pattern's place.
const (
	RefDefaultBranch = "~DEFAULT_BRANCH"
	RefAll           = "~ALL"
)

// RulesetMatches says whether a ruleset's condition matches a branch, existing
// or not: one include must, and no exclude may. A pattern is asked of the full
// ref, and defaultBranch is what the repository's is now. It is the one rule,
// which the domain and the projection share.
func RulesetMatches(include, exclude []string, defaultBranch, branch string) bool {
	matches := func(p string) bool {
		switch p {
		case RefAll:
			return true
		case RefDefaultBranch:
			return branch == defaultBranch
		}
		return MatchesBranch(p, gitmodel.HeadsPrefix+branch)
	}
	return slices.ContainsFunc(include, matches) && !slices.ContainsFunc(exclude, matches)
}

// AppliesTo says whether the ruleset is in force on a branch, existing or not:
// active, and its condition matches. defaultBranch is what the repository's is
// now.
func (r Ruleset) AppliesTo(defaultBranch, branch string) bool {
	return r.Enforcement == EnforcementActive && r.Kept().Target == TargetBranch && RulesetMatches(r.Include, r.Exclude, defaultBranch, branch)
}

// checkConditions refuses by name a condition whose meaning no document gives
// (R1): none at all, a pattern of anything but branches, and the "\" and "[^a]"
// that GitHub lists as unsupported.
func (r Ruleset) checkConditions() error {
	if r.Include == nil {
		return unmodelledRuleset("no include condition (R1)")
	}
	for _, p := range slices.Concat(r.Include, r.Exclude) {
		if p == RefAll || p == RefDefaultBranch {
			continue
		}
		name, ok := strings.CutPrefix(p, gitmodel.HeadsPrefix)
		switch {
		case !ok:
			return unmodelledRuleset("the condition %q, which doesn't start with %s and isn't %s or %s (R1)", p, gitmodel.HeadsPrefix, RefDefaultBranch, RefAll)
		case strings.Contains(name, `\`):
			return unmodelledRuleset(`the condition %q, with a "\" (R1)`, p)
		case strings.Contains(name, "[^"):
			return unmodelledRuleset(`the condition %q, with a "[^" (R1)`, p)
		case validPattern(name) != nil:
			return unmodelledRuleset("the condition %q, which no branch's name can match (R5)", p)
		}
	}
	return nil
}
