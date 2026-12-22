package orgproj

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// profileBumpRules are card 080's rules. Believed: the email
// visibility is a setting of the account, as its addresses are
// (user_email_set), and a status has times of its own (UserStatus's
// createdAt and updatedAt), not the profile's.
func profileBumpRules() map[eventlog.Type]rule {
	return map[eventlog.Type]rule{
		orgdomain.TypeUserEmailVisibilitySet: none("the addresses are the account's settings, not its profile (believed)"),
		orgdomain.TypeUserStatusChanged:      none("a status has its own updatedAt, not the profile's (believed)"),
	}
}
