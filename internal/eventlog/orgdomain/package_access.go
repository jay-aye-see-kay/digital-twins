package orgdomain

import (
	"maps"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// What the package domain asks of this one (card 203,
// docs/packages.md#who-may-do-what): what a user has been given on a repository,
// the teams they are in, and what an App's installation holds.

// GrantedTo is the user's permission on a repository without what its visibility
// gives anyone (Access.Granted): None for no such repository.
func (d *Domain) GrantedTo(login, fullName string) Permission {
	r := d.repos[fold(fullName)]
	if r == nil {
		return None
	}
	return d.access(login, through{}, r).Granted()
}

// TeamIDsOf are the IDs of the teams of an organisation that login is a member
// of, and of every team above those (TeamsOf), in order.
func (d *Domain) TeamIDsOf(orgLogin, login string) []int64 {
	in := map[int64]bool{}
	for _, t := range d.orgTeams(orgLogin) {
		if _, member := t.members[fold(login)]; !member {
			continue
		}
		for a := t; a != nil; a = a.parent {
			in[a.id] = true
		}
	}
	return slices.Sorted(maps.Keys(in))
}

// IsOrg is whether login is an organisation's.
func (d *Domain) IsOrg(login string) bool { return d.orgs[fold(login)] != nil }

// OrgGrant is the level of one of the App permissions that the event's actor, an
// App's bot, holds in an organisation through its installation there, whichever
// repositories that covers: "" for none, or for an actor that isn't a bot.
// BotGrant is for one repository.
func (d *Domain) OrgGrant(ev eventlog.Event, orgLogin, permission string) string {
	slug, ok := strings.CutSuffix(ev.Actor, BotSuffix)
	if !ok {
		return ""
	}
	inst := d.installations[installKey(orgLogin, slug)]
	if inst == nil || (ev.Installation != 0 && inst.id != ev.Installation) {
		return ""
	}
	return inst.permissions[permission]
}
