package prdomain

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Which branches and tags a ruleset is about (docs/rulesets.md#the-ruleset).

// The two names a condition may have in a pattern's place.
const (
	RefDefaultBranch = "~DEFAULT_BRANCH"
	RefAll           = "~ALL"
)

// RulesetMatches says whether a ruleset's condition matches a ref, named in full,
// existing or not: one include must, and no exclude may. defaultBranch is what the
// repository's is now. It is the one rule, which the domain and the projection
// share.
func RulesetMatches(include, exclude []string, defaultBranch, ref string) bool {
	matches := func(p string) bool {
		switch p {
		case RefAll:
			return true
		case RefDefaultBranch:
			return ref == gitmodel.HeadsPrefix+defaultBranch
		}
		return MatchesBranch(p, ref)
	}
	return slices.ContainsFunc(include, matches) && !slices.ContainsFunc(exclude, matches)
}

// refPrefix is where the refs a ruleset of the target is about live.
func (t RulesetTarget) refPrefix() string {
	if t == TargetTag {
		return gitmodel.TagsPrefix
	}
	return gitmodel.HeadsPrefix
}

// AppliesTo says whether the ruleset is in force on a branch or a tag, named in
// full, existing or not: it is active and about that kind of ref, and its condition
// matches. defaultBranch is what the repository's is now.
func (r Ruleset) AppliesTo(defaultBranch, ref string) bool {
	return r.Enforcement == EnforcementActive && strings.HasPrefix(ref, r.Kept().Target.refPrefix()) && RulesetMatches(r.Include, r.Exclude, defaultBranch, ref)
}

// checkConditions refuses by name a condition whose meaning no document gives
// (R1): none at all, a pattern of anything but the refs it is about, and the "\"
// and "[^a]" that GitHub lists as unsupported; and the default branch in a ruleset
// about tags (R150).
func (r Ruleset) checkConditions() error {
	if r.Include == nil {
		return unmodelledRuleset("no include condition (R1)")
	}
	prefix := r.Kept().Target.refPrefix()
	for _, p := range slices.Concat(r.Include, r.Exclude) {
		if p == RefDefaultBranch && r.Target == TargetTag {
			return unmodelledRuleset("the condition %s in a ruleset about tags (R150)", p)
		}
		if p == RefAll || p == RefDefaultBranch {
			continue
		}
		name, ok := strings.CutPrefix(p, prefix)
		switch {
		case !ok:
			return unmodelledRuleset("the condition %q, which doesn't start with %s and isn't %s or %s (R1)", p, prefix, RefDefaultBranch, RefAll)
		case strings.Contains(name, `\`):
			return unmodelledRuleset(`the condition %q, with a "\" (R1)`, p)
		case strings.Contains(name, "[^"):
			return unmodelledRuleset(`the condition %q, with a "[^" (R1)`, p)
		case validPattern(name) != nil:
			return unmodelledRuleset("the condition %q, which no ref's name can match (R5)", p)
		}
	}
	return nil
}
