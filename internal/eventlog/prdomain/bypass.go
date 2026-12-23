package prdomain

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who gets past a branch protection rule (card 169,
// docs/domain-branch-protection.md#who-gets-past). A setting's own code
// decides whether it holds a merge or an update; if it does, WhoPasses says
// what that means for the one asking. It is the only place that knows about
// admins, enforce_admins and the lists that let their actors through.

// Block is one thing a rule holds a merge, an update or a deletion for.
type Block string

// The blocks. The first eleven are in the order a merge is refused for them.
const (
	BlockLock Block = "lock"
	// BlockRestricted is a push, or the creation of a branch, by someone not
	// on the list of who may.
	BlockRestricted Block = "restricted"
	// BlockReviews is approvals missing at a merge, and at an update that
	// changes must come through a pull request.
	BlockReviews       Block = "reviews"
	BlockCodeOwners    Block = "code owners"
	BlockLastPush      Block = "last push"
	BlockConversations Block = "conversations"
	BlockChecks        Block = "checks"
	BlockSignatures    Block = "signatures"
	BlockBehind        Block = "behind"
	BlockLinearHistory Block = "linear history"
	BlockForcePush     Block = "force push"
	BlockDeletion      Block = "deletion"
)

// Passage is what a block that holds does to someone.
type Passage int

const (
	// Applies is a block that holds them, like anyone.
	Applies Passage = iota
	// Skipped is a block they get past.
	Skipped
	// AdminApp is a block an admin gets past, asked about an App with
	// administration:write: whether GitHub counts it as one isn't known
	// (B13).
	AdminApp
	// EnforcedBypasser is a block the bypass list lifts, under a rule that
	// includes admins: whether the list still counts isn't known (B12).
	EnforcedBypasser
)

// unmodelled is the case GitHub's answer to isn't known, "" where it is.
func (p Passage) unmodelled() string {
	switch p {
	case AdminApp:
		return "getting past a rule as an App with administration:write"
	case EnforcedBypasser:
		return "getting past a rule by its bypass list with admins included (enforce_admins)"
	case Applies, Skipped:
	}
	return ""
}

// RuleActor is someone a rule is asked about, who has write on the
// repository: a rule's lists never give access.
type RuleActor struct {
	// Login is a person's login, or an App's slug.
	Login string
	// Bot says it is an App.
	Bot bool
	// Role is theirs on the repository. An App's is admin when its
	// installation has administration:write (orgdomain.BotLevel).
	Role orgdomain.Permission
	// Teams are the slugs of the organisation's teams they are a member of,
	// their own teams' parents included.
	Teams []string
}

// on says the actor is on a list, by name or by team. nil is nobody.
func (a RuleActor) on(l *ActorList) bool {
	if l == nil {
		return false
	}
	is := func(login string) bool { return fold(login) == fold(a.Login) }
	if a.Bot {
		return slices.ContainsFunc(l.Apps, is)
	}
	return slices.ContainsFunc(l.Users, is) || slices.ContainsFunc(l.Teams, func(slug string) bool {
		return slices.ContainsFunc(a.Teams, func(t string) bool { return fold(t) == fold(slug) })
	})
}

// WhoPasses is whether a rule's block, if it holds, holds the actor.
func WhoPasses(a RuleActor, r ProtectionRule, b Block) Passage {
	admin := a.Role.AtLeast(orgdomain.Admin)
	switch b {
	case BlockDeletion:
		return Applies // to everyone, admins too
	case BlockForcePush:
		return skippedIf(a.on(r.ForcePushers)) // and to everyone else
	case BlockRestricted:
		// An App that administers too, whatever enforce_admins says.
		return skippedIf(admin || a.on(r.Pushers))
	case BlockReviews, BlockCodeOwners, BlockLastPush:
		if a.on(r.reviews().Bypassers) {
			if r.EnforceAdmins {
				return EnforcedBypasser
			}
			return Skipped
		}
	case BlockLock, BlockConversations, BlockChecks, BlockSignatures, BlockBehind, BlockLinearHistory:
	}
	switch {
	case !admin || r.EnforceAdmins:
		return Applies
	case a.Bot:
		return AdminApp
	}
	return Skipped
}

func skippedIf(past bool) Passage {
	if past {
		return Skipped
	}
	return Applies
}

// CommitsPast says the actor's commit to a branch under the rule, made over
// the contents APIs and not by a pull request, gets past everything that
// could hold it. What holds one, and GitHub's words for it, are card 173's:
// until then whoever doesn't get past is refused by name, under any rule.
func CommitsPast(a RuleActor, r ProtectionRule) bool {
	return WhoPasses(a, r, BlockReviews) == Skipped && (r.Checks == nil || WhoPasses(a, r, BlockChecks) == Skipped)
}

// ruleActor is the event's actor, whose access is a, as a rule sees them.
func (d *Domain) ruleActor(ev eventlog.Event, a access) RuleActor {
	owner, _, _ := orgdomain.SplitRepo(a.info.FullName)
	slug, _ := strings.CutSuffix(ev.Actor, orgdomain.BotSuffix)
	return RuleActor{Login: slug, Bot: d.org.IsBot(ev.Actor), Role: a.perm, Teams: d.org.TeamsOf(owner, ev.Actor)}
}

// held is what a block of the branch's rule that holds does to the event's
// actor: nil for one who gets past it, ErrProtectionUnmodelled where that
// isn't known, and refusal for the rest.
func (d *Domain) held(ev eventlog.Event, a access, branch string, b Block, refusal error) error {
	r := a.rs.effectiveRule(branch)
	if r == nil {
		return nil
	}
	p := WhoPasses(d.ruleActor(ev, a), d.ruleInfo(r).Rule, b)
	if what := p.unmodelled(); what != "" {
		return unmodelledRule("%s (%s)", what, b)
	}
	if p == Skipped {
		return nil
	}
	return refusal
}

// commitsPast is CommitsPast for the event's actor, true on a branch without
// a rule.
func (d *Domain) commitsPast(ev eventlog.Event, a access, branch string) bool {
	r := a.rs.effectiveRule(branch)
	return r == nil || CommitsPast(d.ruleActor(ev, a), d.ruleInfo(r).Rule)
}

// ProtectionCase is what an ErrProtectionUnmodelled is about, in the words of
// whoever refused it: what an API names in its own refusal.
func ProtectionCase(err error) string {
	what := err.Error()
	if _, named, ok := strings.Cut(what, ErrProtectionUnmodelled.Error()+": "); ok {
		what = named
	}
	return "branch protection: " + what
}
