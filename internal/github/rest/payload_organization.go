package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// The payloads of an organisation's people: organization, membership, team,
// team_add, member and org_block (docs/webhooks.md#payloads). The organisation,
// and for some a repository, are the envelope's.

// payloadUser is the simple-user of a login.
func (s *service) payloadUser(ctx context.Context, x *exchange, login string) (*obj, error) {
	a, err := s.reader.User(ctx, login)
	if err != nil {
		return nil, fmt.Errorf("payload user: %w", err)
	}
	return x.simpleUser(a.Actor), nil
}

// payloadTeam is a team as its GET has it, without what only team-full has.
func (s *service) payloadTeam(ctx context.Context, x *exchange, id int64) (*obj, error) {
	t, err := s.reader.TeamByID(ctx, x.viewer, id)
	if err != nil {
		return nil, fmt.Errorf("payload team: %w", err)
	}
	parent, err := s.parentOf(ctx, x.viewer, t)
	if err != nil {
		return nil, err
	}
	return x.team(t, parent, ""), nil
}

// organizationPayload is an invitation as the organisation's list of them has
// it, with who is invited, or a membership as its own GET has it.
func organizationPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutOrganization)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	if about.Invitation == 0 {
		m, err := s.reader.Membership(ctx, x.viewer, p.Org, about.Member)
		if err != nil {
			return nil, fmt.Errorf("payload membership: %w", err)
		}
		membership := x.membership(m)
		membership.without("organization") // it is beside
		return newObj().set("membership", membership), nil
	}
	org, err := s.reader.Org(ctx, x.viewer, p.Org)
	if err != nil {
		return nil, fmt.Errorf("payload organization: %w", err)
	}
	in, _, err := s.reader.OrgInvitation(ctx, org.ID, about.Invitation)
	if err != nil {
		return nil, fmt.Errorf("payload invitation: %w", err)
	}
	zone, err := s.zoneOf(ctx, auth.Viewer(p.Sender))
	if err != nil {
		return nil, err
	}
	o := newObj().set("invitation", x.invitation(org, in, zone))
	if in.Invitee.ID != 0 { // an address is nobody's yet
		o.set("user", x.simpleUser(in.Invitee.Actor))
	}
	return o, nil
}

// membershipPayload is who was put in a team or taken out of it, and the team.
func membershipPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutMembership)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	who, err := s.payloadUser(ctx, x, about.Login)
	if err != nil {
		return nil, err
	}
	team, err := s.payloadTeam(ctx, x, about.Team)
	if err != nil {
		return nil, err
	}
	return newObj().set("scope", "team").set("member", who).set("team", team), nil
}

// teamPayload is a team, and what an edit changed.
func teamPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutTeam)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	team, err := s.payloadTeam(ctx, x, about.ID)
	if err != nil {
		return nil, err
	}
	o := newObj().set("team", team)
	if p.Action != actionEdited {
		return o, nil
	}
	changes := newObj()
	for _, c := range []struct {
		field string
		from  *string
	}{
		{teamNameField, about.Name}, {"description", about.Description}, {"privacy", about.Privacy}, {"notification_setting", about.Notifications},
	} {
		if c.from != nil {
			changes.set(c.field, newObj().set("from", *c.from))
		}
	}
	if about.Permission != "" && about.Permission != orgdomain.None {
		changes.set("repository", newObj().set("permissions", newObj().set("from", newObj().
			set("admin", about.Permission.AtLeast(orgdomain.Admin)).
			set("push", about.Permission.AtLeast(orgdomain.Write)).
			set("pull", about.Permission.AtLeast(orgdomain.Read)))))
	}
	return o.set("changes", changes), nil
}

// memberPayload is a collaborator, with the permission an invitation or an edit
// gave them.
func memberPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutMember)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	who, err := s.payloadUser(ctx, x, about.Login)
	if err != nil {
		return nil, err
	}
	o := newObj().set("member", who)
	switch p.Action {
	case "added":
		o.set("changes", newObj().
			set("permission", newObj().set("to", legacyPermission(about.Now))).
			set("role_name", newObj().set("to", roleName(about.Now))))
	case actionEdited:
		o.set("changes", newObj().
			set("old_permission", newObj().set("from", string(about.Was))).
			set("permission", newObj().set("from", string(about.Was)).set("to", string(about.Now))))
	}
	return o, nil
}

// orgBlockPayload is the user blocked, or no longer.
func orgBlockPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutBlock)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	who, err := s.payloadUser(ctx, x, about.Login)
	if err != nil {
		return nil, err
	}
	return newObj().set("blocked_user", who), nil
}
