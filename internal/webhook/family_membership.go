package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// AboutMembership is what a membership payload is about: a user, by login, and
// the team they are now in, or no longer in, by its ID.
type AboutMembership struct {
	Login string
	Team  int64
}

const seatMoved = "whether a team's members are announced as added or removed when they come or go with something else, the team made or deleted, an invitation accepted, a member removed, isn't documented (open question W145)"

// membership is the membership event: a member added to a team or removed from
// it. Another role in the team is neither.
func membership() Family {
	return Family{Event: "membership", Causes: map[eventlog.Type]Rule{
		orgdomain.TypeTeamMemberAdded: before(func(ctx context.Context, t *Tick, p orgdomain.TeamMemberAdded) (After, error) {
			team, err := t.teamOf(ctx, p.Org, p.Team)
			if err != nil {
				return nil, err
			}
			user, err := t.Orgs.User(ctx, p.Member)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			seats, err := t.Orgs.TeamSeats(ctx, p.Org)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", t.event, err)
			}
			if slices.Contains(seats, orgproj.TeamSeat{Team: team.ID, User: user.ID}) {
				return nil, nil // another role
			}
			return func(ctx context.Context) error {
				return t.Owe(ctx, Notice{Action: wasAdded, To: Owner(p.Org), About: AboutMembership{Login: p.Member, Team: team.ID}})
			}, nil
		}),
		orgdomain.TypeTeamMemberRemoved: after(func(ctx context.Context, t *Tick, p orgdomain.TeamMemberRemoved) error {
			team, err := t.teamOf(ctx, p.Org, p.Team)
			if err != nil {
				return err
			}
			return t.Owe(ctx, Notice{Action: wasRemoved, To: Owner(p.Org), About: AboutMembership{Login: p.Member, Team: team.ID}})
		}),
		orgdomain.TypeTeamCreated:        seatsMoved(func(p orgdomain.TeamCreated) string { return p.Org }),
		orgdomain.TypeTeamDeleted:        seatsMoved(func(p orgdomain.TeamDeleted) string { return p.Org }),
		orgdomain.TypeInvitationAccepted: seatsMoved(func(p orgdomain.InvitationAccepted) string { return p.Org }),
		orgdomain.TypeMemberRemoved:      seatsMoved(func(p orgdomain.MemberRemoved) string { return p.Org }),
		orgdomain.TypeMemberConvertedToOutsideCollaborator: seatsMoved(
			func(p orgdomain.MemberConvertedToOutsideCollaborator) string { return p.Org }),
	}}
}

// seatsMoved withholds a notice for each member that the event puts in a team,
// or takes out of one, besides doing something else.
func seatsMoved[P eventlog.Payload](of func(P) string) Rule {
	return before(func(ctx context.Context, t *Tick, p P) (After, error) {
		org := of(p)
		was, err := t.Orgs.TeamSeats(ctx, org)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", t.event, err)
		}
		return func(ctx context.Context) error {
			now, err := t.Orgs.TeamSeats(ctx, org)
			if err != nil {
				return fmt.Errorf("%s: %w", t.event, err)
			}
			for _, moved := range []struct {
				action  string
				in, out []orgproj.TeamSeat
			}{{wasRemoved, was, now}, {wasAdded, now, was}} {
				for _, seat := range moved.in {
					if slices.Contains(moved.out, seat) {
						continue
					}
					if err := t.Owe(ctx, Notice{Action: moved.action, To: Owner(org), Withheld: seatMoved}); err != nil {
						return err
					}
				}
			}
			return nil
		}, nil
	})
}
