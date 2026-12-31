package lab

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// orgReads is captures/20261202T041114Z-org-reads: organisation reads by
// each viewer, then charlie (who isn't a member) invited to private-collab
// as a read outside collaborator, accepting, and removed. charlie is also a
// pending invitee of the organisation (setup), as on GitHub.
func orgReads() []act {
	return []act{
		{dec2(4, 11, 44), func(w *story.World) {
			w.Do(Admin, orgdomain.CollaboratorInvited{Repo: PrivateCollab, User: Charlie, Permission: orgdomain.Read})
		}},
		{dec2(4, 11, 51), func(w *story.World) {
			w.Do(Charlie, orgdomain.CollaboratorInvitationAccepted{Repo: PrivateCollab, User: Charlie})
		}},
		{dec2(4, 12, 2), func(w *story.World) {
			w.Do(Admin, orgdomain.CollaboratorRemoved{Repo: PrivateCollab, User: Charlie})
		}},
	}
}
