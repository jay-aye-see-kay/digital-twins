package orgdomain

import (
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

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
