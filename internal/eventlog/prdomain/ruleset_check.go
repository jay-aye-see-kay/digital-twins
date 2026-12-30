package prdomain

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// What a ruleset may say (docs/rulesets.md#the-ruleset). A value the documents
// rule out is refused as GitHub would; one they leave open, by name.

const (
	// MaxRulesets is GitHub's cap on a repository's rulesets.
	MaxRulesets = 75
	// MaxRulesetApprovals is GitHub's cap on the approving reviews a ruleset
	// requires, higher than a protection rule's.
	MaxRulesetApprovals = 10
)

var (
	// ErrTooManyRulesets is a repository's 76th ruleset. It is wrapped with
	// eventlog.ErrInvalid.
	ErrTooManyRulesets = errors.New("a repository has at most 75 rulesets")
	// ErrBypassAppNotInstalled is a bypass actor that is an App the
	// repository's organisation hasn't installed. It is wrapped with
	// eventlog.ErrInvalid.
	ErrBypassAppNotInstalled = errors.New("the bypass App isn't installed on the repository's owner")
)

// Valid is what is wrong with what the ruleset says it is about, whoever asks, and wherever.
func (r Ruleset) Valid() error {
	if strings.TrimSpace(r.Name) == "" {
		return fmt.Errorf("%w: a ruleset needs a name", eventlog.ErrInvalid)
	}
	r = r.Kept()
	if !slices.Contains([]RulesetTarget{TargetBranch, TargetTag, TargetPush, TargetRepository}, r.Target) {
		return fmt.Errorf("%w: ruleset target %q", eventlog.ErrInvalid, r.Target)
	}
	if !slices.Contains([]Enforcement{EnforcementActive, EnforcementDisabled, EnforcementEvaluate}, r.Enforcement) {
		return fmt.Errorf("%w: ruleset enforcement %q", eventlog.ErrInvalid, r.Enforcement)
	}
	if err := r.checkConditions(); err != nil {
		return err
	}
	return r.checkForTags()
}

// Valid is what is wrong with what the rule asks, but for whom it lets dismiss a review.
func (p PullRequestRule) Valid() error {
	if n := p.Reviews.Approvals; n < 0 || n > MaxRulesetApprovals {
		return fmt.Errorf("%w: required approving reviews %d (want 0 to %d)", eventlog.ErrInvalid, n, MaxRulesetApprovals)
	}
	if p.Reviews.Bypassers != nil {
		return fmt.Errorf("%w: a ruleset's pull request rule has no bypassers of its own", eventlog.ErrInvalid)
	}
	if p.Methods != nil && len(p.Methods) == 0 {
		return UnmodelledRuleset("no merge method allowed (R5)")
	}
	for i, m := range p.Methods {
		if m != gitmodel.MergeCommit && m != gitmodel.Squash && m != gitmodel.Rebase {
			return fmt.Errorf("%w: merge method %q", eventlog.ErrInvalid, m)
		}
		if slices.Contains(p.Methods[:i], m) {
			return UnmodelledRuleset("the merge method %q given twice (R5)", m)
		}
	}
	return nil
}

// checkForTags refuses by name what a ruleset about tags may not say, or whose
// effect on a tag no document gives.
func (r Ruleset) checkForTags() error {
	if r.Target != TargetTag {
		return nil
	}
	for _, x := range []struct {
		on   bool
		what string
	}{
		{r.Rules.PullRequest != nil, "pull_request"},
		{r.Rules.Checks != nil, "required_status_checks"},
		{r.Rules.LinearHistory, "required_linear_history"},
		{r.Rules.MergeQueue != nil, "merge_queue"},
	} {
		if x.on {
			return UnmodelledRuleset("the rule %s in a ruleset about tags (R151)", x.what)
		}
	}
	if slices.ContainsFunc(r.Bypass, func(b BypassActor) bool { return b.Mode == BypassPullRequest }) {
		return UnmodelledRuleset("the bypass mode pull_request in a ruleset about tags (R152)")
	}
	return nil
}

// Valid refuses a bypass actor that is nobody or several, or with no such mode.
func (b BypassActor) Valid() error {
	if !slices.Contains([]BypassMode{BypassAlways, BypassPullRequest, BypassExempt}, b.Mode) {
		return fmt.Errorf("%w: bypass mode %q", eventlog.ErrInvalid, b.Mode)
	}
	set := 0
	for _, on := range []bool{b.Role != "", b.OrgAdmins, b.Team != "", b.App != "", b.User != "", b.DeployKeys} {
		if on {
			set++
		}
	}
	if set != 1 {
		return fmt.Errorf("%w: a bypass actor is one of a role, the organisation's owners, a team, an App, a user and the deploy keys, not %d", eventlog.ErrInvalid, set)
	}
	return nil
}

// AsRuleset is a refusal made by protection's code, of a ruleset: the same
// case, as ErrRulesetUnmodelled.
func AsRuleset(err error) error {
	if !errors.Is(err, ErrProtectionUnmodelled) {
		return err
	}
	_, what, _ := strings.Cut(ProtectionCase(err), ": ")
	return UnmodelledRuleset("%s", what)
}

// bypassKey is who a bypass actor is, whatever they are called: one field set.
type bypassKey struct {
	role                  orgdomain.Permission
	team, app, user       int64
	orgAdmins, deployKeys bool
}

// bypassKey is who b is.
func (d *Domain) bypassKey(info orgdomain.RepoInfo, b BypassActor) bypassKey {
	k := bypassKey{role: b.Role, orgAdmins: b.OrgAdmins, deployKeys: b.DeployKeys}
	owner, _, _ := orgdomain.SplitRepo(info.FullName)
	switch { // Check passed, so everyone is there
	case b.Team != "":
		k.team, _ = d.org.TeamID(owner, b.Team)
	case b.App != "":
		k.app, _ = d.org.AppID(b.App)
	case b.User != "":
		k.user, _ = d.org.UserID(b.User)
	}
	return k
}
