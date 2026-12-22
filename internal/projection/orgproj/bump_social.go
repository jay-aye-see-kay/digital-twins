package orgproj

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// socialBumpRules are card 068's rules.
func socialBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		// Card 068. A follow changes counts, not the profile; keys are
		// settings. Social accounts are edited with the profile, on its form.
		orgdomain.TypeUserFollowed:   none("the follow counts are derived, not the profile (believed)"),
		orgdomain.TypeUserUnfollowed: none("the follow counts are derived, not the profile (believed)"),
		orgdomain.TypeSSHKeyAdded:    none("the account's settings, not its profile (believed)"),
		orgdomain.TypeSSHKeyRemoved:  none("the account's settings, not its profile (believed)"),
		orgdomain.TypeSocialAccountAdded: on("the user", "domain.md Actor: part of the profile (believed)",
			func(p orgdomain.SocialAccountAdded) bump { return actorBump(p.Login) }),
		orgdomain.TypeSocialAccountRemoved: on("the user", "domain.md Actor: part of the profile (believed)",
			func(p orgdomain.SocialAccountRemoved) bump { return actorBump(p.Login) }),
	}
}
