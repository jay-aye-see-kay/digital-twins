package prdomain

import (
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who gets past a branch's layers (card 169,
// docs/domain-branch-protection.md#who-gets-past, docs/rulesets.md#who-gets-past). A setting's own code
// decides whether it holds a merge or an update; if it does, WhoPasses says
// what that means for the one asking. It is the only place that knows about
// admins, enforce_admins and the lists that let their actors through.

// Block is one thing a rule holds a merge, an update or a deletion for.
type Block string

// The blocks. The first eleven, with BlockUpdate after the lock, are in the order
// a layer refuses a merge for them (mergeGates).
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
	// BlockUpdate and BlockCreation are a ruleset's alone: nobody moves the
	// branch, or makes it.
	BlockUpdate   Block = "update"
	BlockCreation Block = "creation"
	// BlockMergeQueue is before all the others: nobody moves the branch but its merge
	// queue. A ruleset's holds its creation too; of protection's that isn't known (Q110).
	BlockMergeQueue Block = "merge queue"
)

// Passage is what a block that holds does to someone.
type Passage int

const (
	// Applies is a block that holds them, like anyone.
	Applies Passage = iota
	// Skipped is a block they get past, or of a ruleset that doesn't apply to them,
	// being exempt (Evaluated).
	Skipped
	// AdminApp is a block an admin gets past, asked about an App with
	// administration:write: whether GitHub counts it as one isn't known
	// (B13).
	AdminApp
	// EnforcedBypasser is a block the bypass list lifts, under a rule that
	// includes admins: whether the list still counts isn't known (B12).
	EnforcedBypasser
	// HigherRole is a ruleset that lets past a role below the actor's: whether
	// that covers them isn't known (R4).
	HigherRole
	// RoleApp is a ruleset that lets past a role, asked about an App with as much
	// access: whether it has the role isn't known (R40).
	RoleApp
)

// unknown is ErrProtectionUnmodelled, naming the case, where GitHub's answer
// for a block that holds isn't known.
func (p Passage) unknown(b Block) error {
	switch p {
	case AdminApp:
		return unmodelledRule("getting past a rule as an App with administration:write (%s)", b)
	case EnforcedBypasser:
		return unmodelledRule("getting past a rule by its bypass list with admins included (enforce_admins) (%s)", b)
	case HigherRole:
		return unmodelledRule("getting past a ruleset whose bypass actor is a role below theirs (%s, R4)", b)
	case RoleApp:
		return unmodelledRule("getting past a ruleset whose bypass actor is a role, as an App with as much access (%s, R40)", b)
	case Applies, Skipped:
	}
	return nil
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
	// OrgOwner says they own the organisation the repository is in.
	OrgOwner bool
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

// WhoPasses is whether a layer's block, if it holds, holds the actor. atMerge
// says they are merging a pull request, not changing a branch some other way:
// protection makes no difference of it.
//
// A ruleset holds everyone but the actors its own bypass names, whatever the
// block: an admin too, and whoever protection lets past.
func WhoPasses(a RuleActor, l Layer, b Block, atMerge bool) Passage {
	if x := l.Ruleset; x != nil {
		return bypassOf(a, x.Bypass).passage(a, atMerge)
	}
	r := l.Rule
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
	case BlockLock, BlockConversations, BlockChecks, BlockSignatures, BlockBehind, BlockLinearHistory, BlockUpdate, BlockCreation, BlockMergeQueue:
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

// ruleActor is the event's actor, whose access is a, as a rule sees them.
func (d *Domain) ruleActor(ev eventlog.Event, a access) RuleActor {
	owner, _, _ := orgdomain.SplitRepo(a.info.FullName)
	slug, _ := strings.CutSuffix(ev.Actor, orgdomain.BotSuffix)
	return RuleActor{Login: slug, Bot: d.org.IsBot(ev.Actor), Role: a.perm, OrgOwner: d.org.IsOwner(owner, ev.Actor), Teams: d.org.TeamsOf(owner, ev.Actor)}
}

// RuleActor is an actor as the rules of a repository see them, for tests that
// compare them with the projection's.
func (d *Domain) RuleActor(repo, login string) RuleActor {
	info, _ := d.org.Repo(repo)
	perm, _ := d.org.Permission(login, repo)
	return d.ruleActor(eventlog.Event{Actor: login}, access{info: info, perm: perm})
}

// held is what a block of a layer does to a merge by the event's actor. refusal
// is what the block refuses it with, nil where it doesn't hold. The answer is
// that refusal, nil for one who gets past the layer, or
// ErrProtectionUnmodelled where that isn't known.
//
// Auto-merge gets its enabler past nothing but the list of who may push: it
// waits for every requirement ("when all merge requirements are met", GitHub's
// docs).
func (d *Domain) held(ev eventlog.Event, a access, l Layer, b Block, refusal error) error {
	if m, ok := ev.Payload.(PRMerged); refusal == nil || ok && m.Auto && b != BlockRestricted {
		return refusal
	}
	switch p := WhoPasses(d.ruleActor(ev, a), l, b, true); p {
	case Skipped:
		return nil
	case AdminApp, EnforcedBypasser, HigherRole, RoleApp:
		return p.unknown(b)
	case Applies:
	}
	return refusal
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
