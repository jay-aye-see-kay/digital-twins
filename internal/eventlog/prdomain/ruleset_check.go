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

// checkRulesetModel checks what a ruleset says, whether or not its effects are
// built. was is the ruleset it changes, nil for a new one.
func (d *Domain) checkRulesetModel(info orgdomain.RepoInfo, r Ruleset, was *ruleset) error {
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
	if err := r.checkForTags(); err != nil {
		return err
	}
	if err := d.checkRulesetRules(info, r.Rules, was); err != nil {
		return err
	}
	if err := r.checkMergeQueue(info); err != nil {
		return err
	}
	return d.checkBypass(info, r.Bypass, was)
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
			return unmodelledRuleset("the rule %s in a ruleset about tags (R151)", x.what)
		}
	}
	if slices.ContainsFunc(r.Bypass, func(b BypassActor) bool { return b.Mode == BypassPullRequest }) {
		return unmodelledRuleset("the bypass mode pull_request in a ruleset about tags (R152)")
	}
	return nil
}

func (d *Domain) checkRulesetRules(info orgdomain.RepoInfo, r RulesetRules, was *ruleset) error {
	if p := r.PullRequest; p != nil {
		if err := d.checkPullRequestRule(info, *p, was); err != nil {
			return err
		}
	}
	if r.Checks != nil {
		if err := asRuleset(d.checkRequired(r.Checks.Required)); err != nil {
			return err
		}
	}
	if r.LinearHistory && !allowsLinear(info.Settings) {
		return unmodelledRuleset("required_linear_history where %s allows neither squash nor rebase merges (R20)", info.FullName)
	}
	return nil
}

func (d *Domain) checkPullRequestRule(info orgdomain.RepoInfo, p PullRequestRule, was *ruleset) error {
	if n := p.Reviews.Approvals; n < 0 || n > MaxRulesetApprovals {
		return fmt.Errorf("%w: required approving reviews %d (want 0 to %d)", eventlog.ErrInvalid, n, MaxRulesetApprovals)
	}
	if p.Reviews.Bypassers != nil {
		return fmt.Errorf("%w: a ruleset's pull request rule has no bypassers of its own", eventlog.ErrInvalid)
	}
	if p.Methods != nil && len(p.Methods) == 0 {
		return unmodelledRuleset("no merge method allowed (R5)")
	}
	for i, m := range p.Methods {
		if m != gitmodel.MergeCommit && m != gitmodel.Squash && m != gitmodel.Rebase {
			return fmt.Errorf("%w: merge method %q", eventlog.ErrInvalid, m)
		}
		if slices.Contains(p.Methods[:i], m) {
			return unmodelledRuleset("the merge method %q given twice (R5)", m)
		}
	}
	who := p.Reviews.Dismissers
	if who == nil {
		return nil
	}
	if !info.OwnerIsOrg {
		return unmodelledRuleset("who may dismiss reviews of %s, which isn't an organisation's (R5)", info.FullName)
	}
	ids, err := d.resolve(info, *who)
	if err != nil {
		return asRuleset(fmt.Errorf("%s: %w", ListDismissers, err))
	}
	var had actorIDs
	if was != nil {
		had = was.dismissers
	}
	return asRuleset(d.checkWriters(info, ListDismissers, *who, ids, had))
}

// asRuleset is a refusal made by protection's code, of a ruleset: the same
// case, as ErrRulesetUnmodelled.
func asRuleset(err error) error {
	if !errors.Is(err, ErrProtectionUnmodelled) {
		return err
	}
	_, what, _ := strings.Cut(ProtectionCase(err), ": ")
	return unmodelledRuleset("%s", what)
}

// checkBypass checks who a ruleset lets past: each there, able to be listed,
// and listed once. Someone already on it stays whatever they have lost since,
// as on a protection rule's lists (inferred).
func (d *Domain) checkBypass(info orgdomain.RepoInfo, actors []BypassActor, was *ruleset) error {
	seen := map[bypassKey]bool{}
	for _, b := range actors {
		if !slices.Contains([]BypassMode{BypassAlways, BypassPullRequest, BypassExempt}, b.Mode) {
			return fmt.Errorf("%w: bypass mode %q", eventlog.ErrInvalid, b.Mode)
		}
		k, err := d.bypassKey(info, b)
		if err != nil {
			return err
		}
		if seen[k] {
			return unmodelledRuleset("the same bypass actor twice (R5)")
		}
		seen[k] = true
		if was != nil && slices.ContainsFunc(was.bypass, func(l listedBypass) bool { return l.key == k }) {
			continue
		}
		if err := d.mayBypass(info, b); err != nil {
			return err
		}
	}
	return nil
}

// bypassKey is who a bypass actor is, whatever they are called: one field set.
type bypassKey struct {
	role                  orgdomain.Permission
	team, app, user       int64
	orgAdmins, deployKeys bool
}

// bypassKey is who b is, refusing one who isn't there, and one that is nobody
// or several.
func (d *Domain) bypassKey(info orgdomain.RepoInfo, b BypassActor) (bypassKey, error) {
	set := 0
	for _, on := range []bool{b.Role != "", b.OrgAdmins, b.Team != "", b.App != "", b.User != "", b.DeployKeys} {
		if on {
			set++
		}
	}
	if set != 1 {
		return bypassKey{}, fmt.Errorf("%w: a bypass actor is one of a role, the organisation's owners, a team, an App, a user and the deploy keys, not %d", eventlog.ErrInvalid, set)
	}
	k := bypassKey{role: b.Role, orgAdmins: b.OrgAdmins, deployKeys: b.DeployKeys}
	owner, _, _ := orgdomain.SplitRepo(info.FullName)
	ok := true
	switch {
	case b.Team != "":
		k.team, ok = d.org.TeamID(owner, b.Team)
	case b.App != "":
		k.app, ok = d.org.AppID(b.App)
	case b.User != "":
		k.user, ok = d.org.UserID(b.User)
	}
	if !ok {
		return bypassKey{}, fmt.Errorf("%w: bypass actor %q", eventlog.ErrReference, b.Team+b.App+b.User) // one of them
	}
	return k, nil
}

// mayBypass refuses someone GitHub wouldn't list, by name where its answer
// isn't known (R5).
func (d *Domain) mayBypass(info orgdomain.RepoInfo, b BypassActor) error {
	owner, _, _ := orgdomain.SplitRepo(info.FullName)
	switch {
	case b.Role != "" && b.Role != orgdomain.Admin && b.Role != orgdomain.Maintain && b.Role != orgdomain.Write:
		return unmodelledRuleset("the role %q as a bypass actor (R5)", b.Role)
	case b.OrgAdmins && !info.OwnerIsOrg:
		return unmodelledRuleset("organisation owners as bypass actors of %s, which isn't an organisation's (R5)", info.FullName)
	case b.Team != "":
		if t, _ := d.org.OwnerTeam(info.FullName, owner, b.Team); t.Privacy != orgdomain.TeamClosed {
			return unmodelledRuleset("the secret team %q as a bypass actor (R5)", b.Team)
		}
	case b.App != "" && !d.org.AppInstalledOn(owner, b.App):
		return fmt.Errorf("%w: %w: %q on %s", eventlog.ErrInvalid, ErrBypassAppNotInstalled, b.App, owner)
	case b.User != "" && d.org.GrantedTo(b.User, info.FullName) == orgdomain.None:
		return unmodelledRuleset("the user %q, who has been given nothing on %s, as a bypass actor (R5)", b.User, info.FullName)
	}
	return nil
}
