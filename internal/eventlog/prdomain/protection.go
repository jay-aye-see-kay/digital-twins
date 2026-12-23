package prdomain

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// What a branch protection rule may say, and which of it the twin takes
// (docs/domain-branch-protection.md#causes). The events that carry a rule
// are in events_rule.go, and which branch gets it in pattern.go.

// ProtectionRule is a rule's settings: what is on. One left out is off.
type ProtectionRule struct {
	// Reviews is a pull request required, nil for not.
	Reviews *ReviewRule `json:"reviews,omitempty"`
	// Checks is status checks required, nil for not.
	Checks *ChecksRule `json:"checks,omitempty"`
	// Conversations is every review thread resolved before a merge
	// (ConversationsOpen).
	Conversations bool `json:"conversations,omitempty"`
	// Signatures is every commit brought in signed and verified
	// (SignaturesOf), and LinearHistory no merge commit brought in or made.
	Signatures    bool `json:"signatures,omitempty"`
	LinearHistory bool `json:"linear_history,omitempty"`
	// EnforceAdmins holds admins to the rule too (WhoPasses).
	EnforceAdmins bool `json:"enforce_admins,omitempty"`
	// Lock makes the branch read-only. ForkSyncing, a fork's locked branch
	// taking its upstream's commits, is kept and shown alone: merge-upstream,
	// the one operation it would let through, isn't served.
	Lock        bool `json:"lock,omitempty"`
	ForkSyncing bool `json:"fork_syncing,omitempty"`
	// Pushers is who may push, nil for no restriction. A list that names
	// nobody lets nobody in but those WhoPasses always does. BlockCreations
	// keeps everyone else from making a branch the rule matches too, and is
	// off without a restriction (Kept).
	Pushers        *ActorList `json:"pushers,omitempty"`
	BlockCreations bool       `json:"block_creations,omitempty"`
	// ForcePushes and Deletions let everyone who can push do it (Violations);
	// a rule without them stops admins too.
	ForcePushes bool `json:"force_pushes,omitempty"`
	// ForcePushers is who may force push where ForcePushes doesn't let
	// everyone, nil for nobody.
	ForcePushers *ActorList `json:"force_pushers,omitempty"`
	Deletions    bool       `json:"deletions,omitempty"`
}

// ReviewRule is what a rule that requires a pull request asks of its reviews.
type ReviewRule struct {
	// Approvals is how many approving reviews a merge needs, 0 to 6. 0 asks
	// for a pull request but no review of it.
	Approvals int `json:"approvals"`
	// DismissStale dismisses the approvals a move of the head makes stale.
	DismissStale bool `json:"dismiss_stale,omitempty"`
	CodeOwners   bool `json:"code_owners,omitempty"`
	LastPush     bool `json:"last_push,omitempty"`
	// Dismissers is who may dismiss a review, nil for no restriction, and
	// Bypassers who may skip the pull request, nil for nobody (WhoPasses).
	Dismissers *ActorList `json:"dismissers,omitempty"`
	Bypassers  *ActorList `json:"bypassers,omitempty"`
}

// ChecksRule is what a rule that requires status checks asks: the contexts,
// in order, and whether the head must have the base's tip.
type ChecksRule struct {
	Strict   bool            `json:"strict,omitempty"`
	Required []RequiredCheck `json:"required,omitempty"`
}

// RequiredCheck is one context a rule requires: a status's context or a
// check run's name, and, when AppID is set, the App whose check run (or
// whose bot's status) must report it. Left out, any source satisfies it:
// GitHub's "any". Which App GitHub's API picks when given none is the API's
// to settle before it records the rule (B22).
type RequiredCheck struct {
	Context string `json:"context"`
	AppID   *int64 `json:"app_id,omitempty"`
}

// ActorList is who a setting names: users by login, and teams of the
// repository's organisation and Apps by slug.
type ActorList struct {
	Users []string `json:"users,omitempty"`
	Teams []string `json:"teams,omitempty"`
	Apps  []string `json:"apps,omitempty"`
}

// Granted is the list of a setting that lets its actors through: nil, the
// setting off, when it names nobody.
func (l *ActorList) Granted() *ActorList {
	if l == nil || len(l.Users)+len(l.Teams)+len(l.Apps) == 0 {
		return nil
	}
	return l
}

// NamedList is one of a rule's actor lists, by its setting's name. Who is
// nil where the setting is off.
type NamedList struct {
	Name string
	Who  *ActorList
}

// The names of a rule's actor lists, as setting names them.
const (
	ListPushers      = "pushers"
	ListForcePushers = "force_pushers"
	ListDismissers   = "reviews.dismissers"
	ListBypassers    = "reviews.bypassers"
)

// ActorLists are the rule's actor lists, always all of them and in the same
// order.
func (r ProtectionRule) ActorLists() []NamedList {
	rv := r.reviews()
	return []NamedList{
		{ListPushers, r.Pushers}, {ListForcePushers, r.ForcePushers},
		{ListDismissers, rv.Dismissers}, {ListBypassers, rv.Bypassers},
	}
}

// Kept is the rule as GitHub keeps it once written: block_creations without a
// restriction of who may push is accepted and reads back off (a third party's
// tests). Everything that stores or compares a rule asks it.
func (r ProtectionRule) Kept() ProtectionRule {
	r.BlockCreations = r.BlockCreations && r.Pushers != nil
	return r
}

// reviews is the rule's review part, zero without one.
func (r ProtectionRule) reviews() ReviewRule {
	if r.Reviews == nil {
		return ReviewRule{}
	}
	return *r.Reviews
}

// unbuilt are the settings in the rule whose effect the twin doesn't have
// yet, by name. This is the one list of them: a rule with one is refused
// whole, from every source, because storing it without its effect would lie.
// The card that builds a setting's effect takes its line out.
func (r ProtectionRule) unbuilt() []string {
	rv := r.reviews()
	var on []string
	for _, s := range []struct {
		name string
		on   bool
	}{
		{"reviews.code_owners", rv.CodeOwners},
		{"reviews.last_push", rv.LastPush},
		{ListDismissers, rv.Dismissers != nil},
	} {
		if s.on {
			on = append(on, s.name)
		}
	}
	return on
}

const (
	// MaxRequiredApprovals is GitHub's cap on required approving reviews.
	MaxRequiredApprovals = 6
	// MaxRequiredChecks is how many contexts one rule may require. GitHub
	// documents no cap the twin can cite, so more are refused by name.
	MaxRequiredChecks = 100
	// maxRequiredContext is the longest context a rule may name, in
	// characters: a status's own context cap.
	maxRequiredContext = 255
)

// checkRule checks a rule's settings for a repository: what it names exists,
// then that the twin builds all of it, so a mistake in a setting that isn't
// built is still called one. was is the rule it changes, nil for a new one.
func (d *Domain) checkRule(info orgdomain.RepoInfo, r ProtectionRule, was *protection) error {
	if n := r.reviews().Approvals; n < 0 || n > MaxRequiredApprovals {
		return fmt.Errorf("%w: required approving reviews %d (want 0 to %d)", eventlog.ErrInvalid, n, MaxRequiredApprovals)
	}
	if r.Checks != nil {
		if err := d.checkRequired(r.Checks.Required); err != nil {
			return err
		}
	}
	for _, l := range r.ActorLists() {
		if l.Who == nil {
			continue
		}
		if !info.OwnerIsOrg {
			return unmodelledRule("%s on %s, which isn't an organisation's", l.Name, info.FullName)
		}
		ids, err := d.resolve(info, *l.Who)
		if err != nil {
			return fmt.Errorf("%s: %w", l.Name, err)
		}
		if l.Name != ListPushers {
			continue
		}
		var had actorIDs
		if was != nil {
			had = was.listed[ListPushers]
		}
		if err := d.checkPushers(info, *l.Who, ids, had); err != nil {
			return err
		}
	}
	if r.LinearHistory && !allowsLinear(info.Settings) {
		return unmodelledRule("linear_history where %s allows neither squash nor rebase merges", info.FullName) // B3
	}
	if on := r.unbuilt(); len(on) > 0 {
		return unmodelledRule("%s", strings.Join(on, ", "))
	}
	return nil
}

// allowsLinear says the repository allows a merge method that makes no merge
// commit, which a rule for a linear history needs.
func allowsLinear(s orgdomain.RepoSettings) bool { return s.AllowSquashMerge || s.AllowRebaseMerge }

func (d *Domain) checkRequired(required []RequiredCheck) error {
	if len(required) > MaxRequiredChecks {
		return unmodelledRule("%d required checks (the twin allows %d)", len(required), MaxRequiredChecks)
	}
	seen := map[string]bool{}
	for _, c := range required {
		if strings.TrimSpace(c.Context) == "" || utf8.RuneCountInString(c.Context) > maxRequiredContext {
			return fmt.Errorf("%w: required check context %q", eventlog.ErrInvalid, c.Context)
		}
		if c.AppID != nil {
			if _, ok := d.org.AppSlug(*c.AppID); !ok {
				return fmt.Errorf("%w: App %d", eventlog.ErrReference, *c.AppID)
			}
		}
		if seen[c.Context] {
			return unmodelledRule("context %q required twice", c.Context)
		}
		seen[c.Context] = true
	}
	return nil
}

// CheckPlan checks that the repository's plan has protected branches: a
// public repository's always does, and a private one's when its organisation
// is on Team or Enterprise (GitHub's docs, "GitHub's plans").
func CheckPlan(info orgdomain.RepoInfo) error {
	switch {
	case !info.Private, info.OwnerIsOrg && orgdomain.PlanProtectsPrivate(info.Plan):
		return nil
	case !info.OwnerIsOrg:
		return unmodelledRule("%s is private and a user's, whose plan the twin doesn't know", info.FullName)
	case info.Plan == orgdomain.PlanFree:
		return fmt.Errorf("%w: %w: %s is private and its organisation is on %q", eventlog.ErrNotAllowed, ErrProtectionPlan, info.FullName, info.Plan)
	}
	return unmodelledRule("%s is private and its organisation's plan is %q (org_plan_set sets it)", info.FullName, info.Plan)
}

func unmodelledRule(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrProtectionUnmodelled, fmt.Sprintf(format, args...))
}

// actorIDs is an actor list as the index keeps it, so a team renamed stays on
// its list and one deleted leaves it.
type actorIDs struct{ users, teams, apps []int64 }

// resolve is the IDs of who a list names, refusing one who isn't there and
// one named twice.
func (d *Domain) resolve(info orgdomain.RepoInfo, who ActorList) (actorIDs, error) {
	owner, _, _ := orgdomain.SplitRepo(info.FullName)
	var out actorIDs
	for _, l := range []struct {
		kind  string
		names []string
		find  func(string) (int64, bool)
		ids   *[]int64
	}{
		{"user", who.Users, d.org.UserID, &out.users},
		{"team", who.Teams, func(slug string) (int64, bool) { return d.org.TeamID(owner, slug) }, &out.teams},
		{"App", who.Apps, d.org.AppID, &out.apps},
	} {
		seen := map[int64]bool{}
		for _, name := range l.names {
			id, ok := l.find(name)
			if !ok {
				return actorIDs{}, fmt.Errorf("%w: %s %q", eventlog.ErrReference, l.kind, name)
			}
			if seen[id] {
				return actorIDs{}, unmodelledRule("%s %q listed twice", l.kind, name)
			}
			seen[id] = true
			*l.ids = append(*l.ids, id)
		}
	}
	return out, nil
}

// named is a list as the actors are called now.
func (d *Domain) named(ids actorIDs) *ActorList {
	names := func(ids []int64, name func(int64) (string, bool)) []string {
		var out []string
		for _, id := range ids {
			if n, ok := name(id); ok {
				out = append(out, n)
			}
		}
		return out
	}
	return &ActorList{
		Users: names(ids.users, d.org.UserLogin),
		Teams: names(ids.teams, d.org.TeamSlug),
		Apps:  names(ids.apps, d.org.AppSlug),
	}
}
