package orgdomain

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What branch protection asks of this domain (card 166,
// docs/domain-branch-protection.md#causes): which plan gives it to private
// repositories, and who the actors a rule lists are. The rules themselves are
// the pull request domain's.

// PlanFree is the name GitHub gives an organisation's Free plan.
const PlanFree = "free"

// PlanProtectsPrivate says whether an organisation on the plan has protected
// branches in its private repositories (GitHub's docs, "GitHub's plans": Team
// and Enterprise). business and business_plus are the schema's names for them
// (OrgCreateAuditEntryBillingPlan). Any other name, one never set included,
// isn't known to.
func PlanProtectsPrivate(plan string) bool {
	switch plan {
	case "team", "enterprise", "business", "business_plus":
		return true
	}
	return false
}

// PlanQueuesPrivate says whether an organisation on the plan can have merge queues
// in its private repositories (GitHub's docs, "Managing a merge queue": Enterprise
// Cloud).
func PlanQueuesPrivate(plan string) bool { return plan == "enterprise" || plan == "business_plus" }

// ErrRulesStranded is a change that would leave a private repository with
// protection rules on a plan that doesn't have them there: what GitHub does
// with the rules isn't known (B5). It is wrapped with eventlog.ErrInvalid, and
// is the twin's refusal, not GitHub's.
var ErrRulesStranded = errors.New("branch protection on a private repository whose plan doesn't have it isn't modelled")

// ErrLinearHistoryStranded is a change that would leave a repository whose
// protection rules ask for a linear history with no merge method that keeps
// one: neither squash nor rebase. What GitHub does isn't known (B3). It is
// wrapped with eventlog.ErrInvalid, and is the twin's refusal, not GitHub's.
var ErrLinearHistoryStranded = errors.New("a linear history required with neither squash nor rebase merges allowed isn't modelled")

// ErrAutoMergeStranded is a change that would turn off auto-merge, or a merge
// method, that an open pull request waits to be merged with. When GitHub disables
// that auto-merge isn't known. It is wrapped with eventlog.ErrInvalid, and is the
// twin's refusal, not GitHub's.
var ErrAutoMergeStranded = errors.New("turning off auto-merge, or its merge method, under a pull request that has it enabled isn't modelled")

// KnowAutoMerges registers strands, which says whether an open pull request of the
// repository has auto-merge enabled that the settings no longer allow
// (prdomain.New registers it).
func (d *Domain) KnowAutoMerges(strands func(repo string, s RepoSettings) bool) {
	d.strandsAutoMerge = strands
}

// ErrQueueStranded is another default branch for a repository with pull requests in
// a merge queue, whose ruleset may be the default branch's, or with a queue and
// auto-merges that could come to wait beside it; or one that the default branch's
// ruleset would give a second queue. What becomes of them isn't known. It is wrapped with eventlog.ErrInvalid, and is the twin's refusal,
// not GitHub's.
var ErrQueueStranded = errors.New("another default branch while pull requests are in a merge queue, or have auto-merge enabled beside one (Q40), or that would give the branch two different queues (Q3), isn't modelled")

// KnowQueues registers has, which says whether a repository has a ruleset or a
// protection rule with a merge queue, and waiting, whether another default branch would
// strand a pull request that is in one or could come to wait beside one, or give the
// branch two (prdomain.New registers it).
func (d *Domain) KnowQueues(has func(repo string) bool, waiting func(repo, branch string) bool) {
	d.hasQueue, d.queueWaiting = has, waiting
}

// strandsQueue says a private repository on the plan has a merge queue, of a ruleset
// or a protection rule, and couldn't.
func (d *Domain) strandsQueue(repo, plan string) bool {
	return d.hasQueue != nil && !PlanQueuesPrivate(plan) && d.hasQueue(repo)
}

// KnowRules registers has, which says whether a repository has protection
// rules, and linear, whether one of them asks for a linear history, so a change
// of plan, visibility or merge methods can refuse to strand them. The
// rules are the pull request domain's (prdomain.New registers it); without
// it no repository has any.
func (d *Domain) KnowRules(has, linear func(repo string) bool) { d.hasRules, d.linear = has, linear }

// checkMethodsKeepRules refuses settings under which nothing could be merged
// into a branch whose rule asks for a linear history, or a pull request couldn't
// be merged as its auto-merge asks.
func (d *Domain) checkMethodsKeepRules(r *repo, s RepoSettings) error {
	if d.strandsAutoMerge != nil && d.strandsAutoMerge(r.fullName(), s) {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrAutoMergeStranded, r.fullName())
	}
	if s.AllowSquashMerge || s.AllowRebaseMerge || d.linear == nil || !d.linear(r.fullName()) {
		return nil
	}
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrLinearHistoryStranded, r.fullName())
}

// checkVisibilityKeepsRules refuses making a repository private over rules
// its plan wouldn't have.
func (d *Domain) checkVisibilityKeepsRules(r *repo, vis Visibility) error {
	plan := ""
	if o := d.orgs[fold(r.owner)]; o != nil && r.ownerIsOrg {
		plan = o.plan
	}
	if vis != Private || !d.strandsQueue(r.fullName(), plan) && (d.hasRules == nil || PlanProtectsPrivate(plan) || !d.hasRules(r.fullName())) {
		return nil
	}
	return fmt.Errorf("%w: %w: %s, on plan %q", eventlog.ErrInvalid, ErrRulesStranded, r.fullName(), plan)
}

// checkPlanKeepsRules refuses a plan that a private repository's rules
// couldn't stay on.
func (d *Domain) checkPlanKeepsRules(p OrgPlanSet) error {
	strands := func(repo string) bool {
		return d.strandsQueue(repo, p.Name) || d.hasRules != nil && !PlanProtectsPrivate(p.Name) && d.hasRules(repo)
	}
	for _, k := range slices.Sorted(maps.Keys(d.repos)) {
		r := d.repos[k]
		if r.ownerIsOrg && fold(r.owner) == fold(p.Org) && r.visibility == Private && strands(r.fullName()) {
			return fmt.Errorf("%w: %w: %s, on plan %q", eventlog.ErrInvalid, ErrRulesStranded, r.fullName(), p.Name)
		}
	}
	return nil
}

// UserID is the ID of the user with the login: not an organisation's or a
// bot's.
func (d *Domain) UserID(login string) (int64, bool) {
	u := d.users[fold(login)]
	if u == nil {
		return 0, false
	}
	return u.id, true
}

// UserLogin is the login of the user with the ID.
func (d *Domain) UserLogin(id int64) (string, bool) {
	for _, u := range d.users {
		if u.id == id {
			return u.login, true
		}
	}
	return "", false
}

// AppID is the ID of the App with the slug.
func (d *Domain) AppID(slug string) (int64, bool) {
	a := d.apps[fold(slug)]
	if a == nil {
		return 0, false
	}
	return a.id, true
}

// TeamsOf are the slugs of an organisation's teams that login is a member of,
// in order. A team's members include its child teams' (teams/list-members-in-org
// in GitHub's description), so a team they are in counts with every team above
// it.
func (d *Domain) TeamsOf(orgLogin, login string) []string {
	in := map[string]bool{}
	for _, t := range d.orgTeams(orgLogin) {
		if _, member := t.members[fold(login)]; !member {
			continue
		}
		for a := t; a != nil; a = a.parent {
			in[a.slug] = true
		}
	}
	return slices.Sorted(maps.Keys(in))
}

// TeamPermission is what an organisation's team gives its members on a
// repository: its own grant or the highest of the teams' above it, None for no
// such team. It isn't what a member has: the organisation's base permission is
// theirs, not the team's.
func (d *Domain) TeamPermission(fullName, slug string) Permission {
	r, ok := d.repos[fold(fullName)]
	if !ok || !r.ownerIsOrg {
		return None
	}
	best := None
	for a := d.teams[teamKey(r.owner, slug)]; a != nil; a = a.parent {
		if p, ok := a.repos[r.id]; ok && p.Rank() > best.Rank() {
			best = p
		}
	}
	return best
}

// TeamSlug is the slug of the team with the ID, as it is now.
func (d *Domain) TeamSlug(id int64) (string, bool) {
	for _, t := range d.teams {
		if t.id == id {
			return t.slug, true
		}
	}
	return "", false
}
