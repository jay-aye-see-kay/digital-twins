package prdomain

import (
	"errors"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// Who may push to a protected branch, and make one (card 175,
// docs/domain-branch-protection.md#who-gets-past): who a rule's list may name,
// and what the list does at a merge. At any other change of a branch it is
// Violations'. All of it is believed: no capture has such a rule.

// ErrMergeRestricted means the base branch's rule says who may push, and the
// merger isn't one of them. It is wrapped with eventlog.ErrNotAllowed.
var ErrMergeRestricted = errors.New("the merger may not push to the base branch")

// MsgRestricted is GitHub's words for someone the rule doesn't let push, at a
// merge, a push and an API write alike, from a third party's report of a push
// (Wikimedia's T282449).
const MsgRestricted = "You're not authorized to push to this branch."

// MaxPushers is how many users, teams and Apps in all may be let push, or
// dismiss reviews (GitHub's description). What it answers to more isn't
// documented (B31).
const MaxPushers = 100

// restricts says the rule says who may push. Who is in listed.
func (r *protection) restricts() bool {
	_, on := r.listed[ListPushers]
	return on
}

// checkWriters refuses by name a list of who may push that GitHub wouldn't
// take: too long, or naming someone new who can't write to the repository. Only
// "users, teams, or installed GitHub Apps with write access" can be let push
// ("About protected branches"), and what GitHub answers to another, or whether
// it leaves them out, isn't documented (B31). Someone listed who has lost write
// since stays (inferred), and still can't push. The list of who may dismiss
// reviews is held to the same, as dismissing one takes write: the description
// says nothing of someone without it (B52). ids are who's, in its order.
func (d *Domain) checkWriters(info orgdomain.RepoInfo, list string, who ActorList, ids, had actorIDs) error {
	if n := len(who.Users) + len(who.Teams) + len(who.Apps); n > MaxPushers {
		return unmodelledRule("%s naming %d users, teams and Apps (GitHub allows %d)", list, n, MaxPushers)
	}
	for _, l := range []struct {
		kind     string
		names    []string
		ids, had []int64
		writes   func(name string) bool
	}{
		{"user", who.Users, ids.users, had.users, func(login string) bool {
			p, _ := d.org.Permission(login, info.FullName)
			return p.AtLeast(orgdomain.Write)
		}},
		{"team", who.Teams, ids.teams, had.teams, func(slug string) bool {
			return d.org.TeamPermission(info.FullName, slug).AtLeast(orgdomain.Write)
		}},
		{"App", who.Apps, ids.apps, had.apps, func(slug string) bool {
			bot := eventlog.Event{Actor: slug + orgdomain.BotSuffix}
			return orgdomain.LevelRank(d.org.BotGrant(bot, info.FullName, permContents)) >= orgdomain.LevelRank("write")
		}},
	} {
		for i, name := range l.names {
			if !slices.Contains(l.had, l.ids[i]) && !l.writes(name) {
				return unmodelledRule("%s naming %s %q, who can't write to %s", list, l.kind, name, info.FullName)
			}
		}
	}
	return nil
}

// restrictedGate refuses a merge into a branch whose rule says who may push, by
// someone it doesn't let: a merge pushes to the base. It says nothing of the
// pull request, so it moves no merge state (B6).
func (d *Domain) restrictedGate(ev eventlog.Event, a access, pr *pull) error {
	if r := a.rs.effectiveRule(pr.base); r == nil || !r.restricts() {
		return nil
	}
	return d.held(ev, a, pr.base, BlockRestricted, fmt.Errorf("%w: %w: #%d into %q", eventlog.ErrNotAllowed, ErrMergeRestricted, pr.number, pr.base))
}
