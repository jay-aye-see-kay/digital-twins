package webhook

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// AboutOrganization is what an organization payload is about: an invitation by
// its ID, or the membership of the user with the login.
type AboutOrganization struct {
	Invitation int64
	Member     string
}

const memberGone = "which state and role the membership of someone removed has isn't documented (open question W143)"

// organization is the organization event: who is invited to an organisation,
// joins it and leaves it. No event renames or deletes one.
func organization() Family {
	return Family{Event: "organization", Causes: map[write.Type]Rule{
		orgdomain.TypeMemberInvited: after(func(ctx context.Context, c *Cause, p orgdomain.MemberInvited) error {
			return c.Owe(ctx, Notice{Action: "member_invited", To: Owner(p.Org), About: AboutOrganization{Invitation: ids.Database(c.Write.Seq)}})
		}),
		orgdomain.TypeInvitationAccepted: after(func(ctx context.Context, c *Cause, p orgdomain.InvitationAccepted) error {
			return c.Owe(ctx, Notice{Action: "member_added", To: Owner(p.Org), About: AboutOrganization{Member: p.Invitee}})
		}),
		orgdomain.TypeMemberRemoved: memberLeaves(func(p orgdomain.MemberRemoved) (org, login string) { return p.Org, p.Member }),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: memberLeaves(
			func(p orgdomain.MemberConvertedToOutsideCollaborator) (org, login string) { return p.Org, p.Member }),
	}}
}

// memberLeaves withholds member_removed for an active member. Someone only
// invited isn't one, and the docs have no action for an invitation cancelled
// or declined.
func memberLeaves[P write.Payload](of func(P) (org, login string)) Rule {
	return before(func(ctx context.Context, c *Cause, p P) (After, error) {
		org, login := of(p)
		user, err := c.Orgs.User(ctx, login)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		m, err := c.Orgs.OwnMembership(ctx, user, org)
		if errors.Is(err, orgdb.ErrNotFound) || err == nil && m.State != orgdb.StateActive {
			return nil, nil // an invitation, expired or not
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.event, err)
		}
		return func(ctx context.Context) error {
			return c.Owe(ctx, Notice{Action: "member_removed", To: Owner(org), Withheld: memberGone})
		}, nil
	})
}
