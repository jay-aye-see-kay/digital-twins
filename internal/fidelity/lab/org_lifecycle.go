package lab

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/story"
)

// orgLifecycle is captures/20261209T020633Z-org-lifecycle's writes, each at
// its answer's Date. The scenario is skipped (to be recaptured), but what it
// did happened: twice over, charlie's invitation cancelled and made again,
// cancelled through his membership and made again (the last at 02:08:20,
// the invitation org-writes reads on 2026-12-10 and 2026-12-13), then bravo
// made an outside collaborator, removed, invited back with his write grants
// on the three repositories (told at the first PUT; the others came 2 and
// 5 s later), removed as a member and invited back again. GitHub removes a
// member asynchronously: bravo read as active just after the 204 (047 to
// 049), which may be what went wrong with the cascade.
// A DELETE that found the invitation already gone (010, 069) is no event.
func orgLifecycle() []act {
	at := func(m, s int) time.Time { return time.Date(2026, time.December, 9, 2, m, s, 0, time.UTC) }
	do := func(actor string, p eventlog.Payload) func(w *story.World) {
		return func(w *story.World) { w.Do(actor, p) }
	}
	rejoin := func(asked, accepted, granted int) []act {
		acts := make([]act, 0, 3)
		acts = append(acts,
			act{at(asked/100, asked%100), invite(Bravo)},
			act{at(accepted/100, accepted%100), do(Bravo, orgdomain.InvitationAccepted{Org: Org, Invitee: Bravo})},
		)
		if granted == 0 {
			return acts
		}
		return append(acts, act{at(granted/100, granted%100), func(w *story.World) {
			for _, r := range []string{SandboxA, SandboxB, PrivateSandbox} {
				w.Do(Admin, orgdomain.CollaboratorAdded{Repo: r, User: Bravo, Permission: orgdomain.Write})
			}
		}})
	}
	acts := make([]act, 0, 30)
	for _, c := range []struct{ cancel, invite1, remove, invite2, convert, outRemove, ri, ra, rg, memRemove, mi, ma int }{
		{649, 656, 702, 706, 712, 721, 725, 729, 732, 742, 748, 752},
		{806, 812, 817, 820, 824, 832, 835, 838, 841, 849, 853, 857},
	} {
		m := func(v int) time.Time { return at(v/100, v%100) }
		acts = append(acts,
			act{m(c.cancel), do(Admin, orgdomain.OrgInvitationCancelled{Org: Org, Invitee: Charlie})},
			act{m(c.invite1), invite(Charlie)},
			act{m(c.remove), do(Admin, orgdomain.MemberRemoved{Org: Org, Member: Charlie})},
			act{m(c.invite2), invite(Charlie)},
			act{m(c.convert), do(Admin, orgdomain.MemberConvertedToOutsideCollaborator{Org: Org, Member: Bravo})},
			act{m(c.outRemove), do(Admin, orgdomain.OutsideCollaboratorRemoved{Org: Org, User: Bravo})},
		)
		acts = append(acts, rejoin(c.ri, c.ra, c.rg)...)
		acts = append(acts, act{m(c.memRemove), do(Admin, orgdomain.MemberRemoved{Org: Org, Member: Bravo})})
		// The twin keeps a removed member's direct grants (believed,
		// docs/domain.md), so the PUTs that restored them on GitHub
		// change nothing in the lab: told as nothing.
		acts = append(acts, rejoin(c.mi, c.ma, 0)...)
	}
	return acts
}
