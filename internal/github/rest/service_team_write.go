package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Team writes (card 077), as command handlers (write.go): a team created,
// changed and deleted, its members and its repositories. Recorded in
// graphql-shape (2022-11-28): an owner's create (201, with Location), the
// repository permission (204) and the delete (204), and their accepted
// scopes. The rest is believed, from GitHub's descriptions where they say
// and docs/rest-organisation.md#team-writes otherwise; org-writes.sh's
// team_pass records it.

// The refusals' wording. Captured where it says; the rest believed.
const (
	msgTeamCreateNotAllowed = "You must be an organization owner, or a member while members may create teams, to create a team."
	msgTeamNeedsAdmin       = "You must be an organization owner or team maintainer to perform this action."
	// Captured: org-writes teams-1 and teams-2 013, alpha adding itself to a
	// team it isn't in.
	msgTeamMembershipNeedsAdmin = "You must be an organization owner or team maintainer to add a team membership."
	msgTeamInviteNeedsOwner     = "Only organization owners can add someone who is not an organization member to a team."
	msgTeamMemberIsOrg          = "Cannot add an organization as a member."
	msgTeamNameTaken            = "Name must be unique for this org"
	msgTeamSecretNested         = "A secret team cannot have a parent team or child teams."
	// Captured: org-writes teams-1 and teams-2 032, a parent team's PATCH to
	// secret.
	msgTeamSecretParent = "Visibility can't be secret for a parent team"
)

// docsTeamUpdateLegacy is the documentation_url of the edit's refusal of a
// secret parent team: GitHub's older path, not the operation's (captured:
// teams-1 and teams-2 032).
const docsTeamUpdateLegacy = "https://docs.github.com/rest/reference/teams#update-a-team"

// The scopes the team writes accept. Captured: create and delete's
// X-Accepted-OAuth-Scopes, "admin:org, repo" (graphql-shape 002 and 070),
// and a repository permission's, the team reads' five (003). Believed: the
// edit is the delete's (the same path), and the memberships and the
// repository removal are the repository permission's (paths under the
// team). A token with none is answered 404, as card 076's membership writes.
//
// The create, the edit, the delete and the repository permission check what
// their rows in the operations table accept (requireAccepted). The
// memberships and the repository's removal still check the permission's five
// where their rows name admin:org and repo: a disagreement nothing recorded
// settles (tasks/backlog/scope-check-disagreements.md).
var teamMemberScopes = []orgdomain.Scope{scopeAdminOrg, "read:org", scopeRepo, scopeUser, scopeWriteOrg} //nolint:gochecknoglobals // a constant list

// teamNameField is the field a team's name refusal names.
const teamNameField = "name"

// teamInvalid is a team write's 422 "Validation Failed" with one error on
// the field (believed: the shape of GitHub's other 422s).
func (x *exchange) teamInvalid(code, field, message string) error {
	return x.validationFailed(msgValidationFailed, fieldError{Resource: "Team", Code: code, Field: field, Message: message})
}

// teamUnprocessable is the 422 GitHub's team model refuses a write with:
// code unprocessable on the field data, whatever the field (captured:
// org-writes teams-1 and teams-2, 004's name taken and 032's secret
// parent).
func (x *exchange) teamUnprocessable(message string) error {
	return x.teamInvalid(codeUnprocessable, "data", message)
}

// teamRefusals are a team edit's: not allowed is the 403, a name taken
// GitHub's 422 (captured on the create: teams-1 004), and anything else
// invalid a 422 on field.
func (x *exchange) teamRefusals(field string) refusals {
	invalid := func() error { return x.teamInvalid("invalid", field, "") }
	return refusals{
		notAllowed: x.teamNeedsAdmin,
		exists:     func() error { return x.teamUnprocessable(msgTeamNameTaken) },
		invalid:    invalid,
		reference:  invalid,
	}
}

// teamAdmin is the team a write to it names, after the write gate: its 404
// if the viewer can't see it, refuse's answer unless the viewer is an owner
// or one of its maintainers, and the 404 for a token scope refuses.
func (s *service) teamAdmin(ctx context.Context, x *exchange, v auth.Viewer, org, slug string, scope scopeCheck, refuse func() error) (orgproj.Team, error) {
	t, err := s.gatedTeam(ctx, x, v, org, slug, scope)
	if err != nil {
		return orgproj.Team{}, err
	}
	if !t.CanAdminister() {
		return orgproj.Team{}, refuse()
	}
	return t, nil
}

// teamNeedsAdmin is the 403 a team write that isn't the edit, the delete or
// a membership answers someone who may not make it (believed, from GitHub's
// docs on team maintainers).
func (x *exchange) teamNeedsAdmin() error { return x.fail(http.StatusForbidden, msgTeamNeedsAdmin) }

// gatedTeam is the team a write names past the write gate and the token's
// scope, whatever the viewer's role in it: teamAdmin without the 403, for a
// write a member may make of themselves (leaving). GraphQL's
// maintainedTeam is teamAdmin's counterpart, not this.
func (s *service) gatedTeam(ctx context.Context, x *exchange, v auth.Viewer, org, slug string, scope scopeCheck) (orgproj.Team, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Team{}, err
	}
	t, err := s.team(ctx, x, v, org, slug)
	if err != nil {
		return orgproj.Team{}, err
	}
	if err := scope(x.notFound); err != nil {
		return orgproj.Team{}, err
	}
	return t, nil
}

// teamFullBody is a team read back after a write, as GET
// /orgs/{org}/teams/{team_slug} shows it.
func (s *service) teamFullBody(ctx context.Context, x *exchange, v auth.Viewer, org, slug string, out coder) error {
	t, err := s.reader.Team(ctx, v, org, slug)
	if err != nil {
		return fmt.Errorf("team: %w", err)
	}
	o, err := s.teamFull(ctx, x, v, t, map[string]orgproj.Org{})
	if err != nil {
		return err
	}
	x.location = x.teamAPI(t)
	return decodeInto(o, out)
}

// teamDefault is the closing-down permission attribute as the domain's: "the
// permission that new repositories will be added to the team with when none
// is specified" (teams/create's and teams/update-in-org's descriptions).
func teamDefault(sent string) orgdomain.Permission {
	p, _ := addPermission(sent) // one of the enum's: the generated decoder checked it
	return p
}

// parentTeam is the slug of the parent a body names by ID (which wins) or
// by slug: one of the organisation's teams the viewer can see, or the 422
// on the field (believed).
func (s *service) parentTeam(ctx context.Context, x *exchange, v auth.Viewer, o orgproj.Actor, id *int, slug *string) (orgproj.Team, error) {
	var t orgproj.Team
	var err error
	field := "parent_team_id"
	switch {
	case id != nil:
		t, err = s.reader.TeamByID(ctx, v, int64(*id))
	case slug != nil:
		field = "parent_team_slug"
		t, err = s.reader.Team(ctx, v, o.Login, *slug)
	}
	if errors.Is(err, orgproj.ErrNotFound) || err == nil && t.Org.ID != o.ID {
		return orgproj.Team{}, x.teamInvalid("invalid", field, "")
	}
	if err != nil {
		return orgproj.Team{}, fmt.Errorf("parent team: %w", err)
	}
	if t.Privacy == orgdomain.TeamSecret {
		return orgproj.Team{}, x.teamInvalid("custom", field, msgTeamSecretNested)
	}
	return t, nil
}

// TeamsCreate is POST /orgs/{org}/teams: an owner, or a member while the
// organisation lets members create teams, making a team, 201 with it and its
// URL in Location (captured: graphql-shape 002, the owner's). The creator is
// its maintainer (captured: members_count 1), as are the maintainers named,
// each an organisation member; repo_names are given to it at its permission
// attribute, pull unless sent (the description). A name
// whose slug another team has, a parent that isn't a team of the
// organisation, a secret team with a parent, a maintainer who isn't a
// member and a repository that isn't the organisation's are each a 422; a
// viewer who may not create one is 403 (all believed).
func (s *service) TeamsCreate(ctx context.Context, req *oas.TeamsCreateReq, params oas.TeamsCreateParams) (oas.TeamsCreateRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	if err := x.requireAccepted(x.notFound); err != nil {
		return nil, err
	}
	p := orgdomain.TeamCreated{Org: o.Login, Name: req.Name, Description: req.Description.Value}
	if perm, ok := req.Permission.Get(); ok && perm != oas.TeamsCreateReqPermissionPull {
		p.DefaultPermission = teamDefault(string(perm))
	}
	if pr, ok := req.Privacy.Get(); ok {
		p.Privacy = orgdomain.TeamPrivacy(pr)
	}
	if n, ok := req.NotificationSetting.Get(); ok {
		p.NotificationSetting = orgdomain.TeamNotifications(n)
	}
	if req.ParentTeamID.Set || req.ParentTeamSlug.Set {
		var id *int
		if req.ParentTeamID.Set {
			id = &req.ParentTeamID.Value
		}
		parent, err := s.parentTeam(ctx, x, v, o.Actor, id, &req.ParentTeamSlug.Value)
		if err != nil {
			return nil, err
		}
		if p.Privacy == orgdomain.TeamSecret {
			return nil, x.teamInvalid("custom", "privacy", msgTeamSecretNested)
		}
		p.Parent = parent.Slug
	}
	if p.Maintainers, err = s.newMaintainers(ctx, x, req.Maintainers); err != nil {
		return nil, err
	}
	if p.Repos, err = s.newTeamRepos(ctx, x, v, o, req.RepoNames); err != nil {
		return nil, err
	}
	if err := s.command(x, v, p, x.teamCreateRefusals(o)); err != nil {
		return nil, err
	}
	var out oas.TeamFull
	if err := s.teamFullBody(ctx, x, v, o.Login, orgdomain.TeamSlug(p.Name), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// teamCreateRefusals are a create's. The domain refuses a viewer who may
// not create teams before it looks at the maintainers or the repositories,
// so an outsider gets the one 403 whoever they name: a maintainer's
// concealed membership doesn't show. One who may create teams is refused
// for a repository they don't administer, or a parent they don't maintain,
// as a team's admin is. The parent and the repositories were found before,
// so what the domain can't find is a maintainer who isn't an active member.
func (x *exchange) teamCreateRefusals(o orgproj.Org) refusals {
	ref := x.teamRefusals(teamNameField)
	ref.notAllowed = func() error {
		if mayCreateTeams(o) {
			return x.fail(http.StatusForbidden, msgTeamNeedsAdmin)
		}
		return x.fail(http.StatusForbidden, msgTeamCreateNotAllowed)
	}
	ref.reference = func() error { return x.teamInvalid("invalid", "maintainers", "") }
	return ref
}

// mayCreateTeams reports whether the viewer may create a team in the
// organisation: an owner, or a member while members may (TeamCreated's
// rule).
func mayCreateTeams(o orgproj.Org) bool {
	return o.ViewerIsOwner || o.Member != nil && o.Member.Settings.MembersCanCreateTeams
}

// newMaintainers are a create's maintainers, each a user, or the 422
// (believed: "organization members who will become team maintainers", the
// description). That each is an active member is the domain's to check,
// after whether the viewer may create a team at all.
func (s *service) newMaintainers(ctx context.Context, x *exchange, logins []string) ([]string, error) {
	var out []string
	for _, login := range logins {
		u, err := s.reader.User(ctx, login)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, x.teamInvalid("invalid", "maintainers", "")
		}
		if err != nil {
			return nil, fmt.Errorf("maintainer: %w", err)
		}
		if !slices.Contains(out, u.Login) {
			out = append(out, u.Login)
		}
	}
	return out, nil
}

// newTeamRepos are a create's repo_names: each a repository of the
// organisation the viewer can see, by full name, or the 422 (believed).
// That a viewer who isn't an owner administers each is the domain's to
// check (TeamCreated), after whether they may create a team.
func (s *service) newTeamRepos(ctx context.Context, x *exchange, v auth.Viewer, o orgproj.Org, names []string) ([]string, error) {
	var out []string
	for _, name := range names {
		if !strings.Contains(name, "/") {
			name = o.Login + "/" + name // believed: a bare name is the organisation's
		}
		r, err := s.reader.Repo(ctx, v, name)
		if errors.Is(err, orgproj.ErrNotFound) || err == nil && r.Owner.ID != o.ID {
			return nil, x.teamInvalid("invalid", "repo_names", "")
		}
		if err != nil {
			return nil, fmt.Errorf("team repository: %w", err)
		}
		if !slices.Contains(out, r.FullName()) {
			out = append(out, r.FullName())
		}
	}
	return out, nil
}

// TeamsUpdateInOrg is PATCH /orgs/{org}/teams/{team_slug}: an owner or the
// team's maintainer editing its name (and so its slug), description,
// privacy, notification setting, parent or permission attribute;
// parent_team_id null makes it a top-level team. The team, with 201, or 200
// if the edit changed nothing (the description: 200 is "Response when the
// updated information already exists", 201 "Response"; believed, no edit that
// was accepted is captured). A permission left out stays as it is (believed:
// the description gives it a default, pull, and says of privacy and
// notification_setting alone that they stay intact). Only what differs from the team as it
// is changes, and a body that changes nothing appends nothing (the PATCH
// rule, docs/event-log.md). A secret team with a parent or children, a
// parent under the team itself, and a name taken are 422 (believed).
func (s *service) TeamsUpdateInOrg(ctx context.Context, req oas.OptTeamsUpdateInOrgReq, params oas.TeamsUpdateInOrgParams) (oas.TeamsUpdateInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.teamAdmin(ctx, x, v, params.Org, params.TeamSlug, x.requireAccepted, x.notFound) // captured: teams-1 034, a member's 404
	if err != nil {
		return nil, err
	}
	body := req.Or(oas.TeamsUpdateInOrgReq{})
	p, field, err := s.teamChange(ctx, x, v, t, body)
	if err != nil {
		return nil, err
	}
	slug := t.Slug
	if p != nil {
		if err := s.command(x, v, *p, x.teamRefusals(field)); err != nil {
			return nil, err
		}
		if p.Name != nil {
			slug = orgdomain.TeamSlug(*p.Name)
		}
	}
	var out oas.TeamFull
	if err := s.teamFullBody(ctx, x, v, t.Org.Login, slug, &out); err != nil {
		return nil, err
	}
	x.location = "" // captured only on the create
	if p == nil {
		return (*oas.TeamsUpdateInOrgOK)(&out), nil
	}
	return (*oas.TeamsUpdateInOrgCreated)(&out), nil
}

// teamChange is the TeamChanged an edit's body causes, nil for none, and the
// field a refusal names (believed: the last one sent of the parent, the
// privacy and the name).
func (s *service) teamChange(ctx context.Context, x *exchange, v auth.Viewer, t orgproj.Team, body oas.TeamsUpdateInOrgReq) (*orgdomain.TeamChanged, string, error) {
	p := orgdomain.TeamChanged{Org: t.Org.Login, Team: t.Slug}
	field, changed := teamNameField, false
	if n, ok := body.Name.Get(); ok && n != t.Name {
		p.Name, changed = &n, true
	}
	if d, ok := body.Description.Get(); ok && (t.Description == nil || *t.Description != d) {
		p.Description, changed = &d, true
	}
	privacy := t.Privacy
	if pr, ok := body.Privacy.Get(); ok && orgdomain.TeamPrivacy(pr) != t.Privacy {
		privacy = orgdomain.TeamPrivacy(pr)
		p.Privacy, field, changed = &privacy, "privacy", true
	}
	if n, ok := body.NotificationSetting.Get(); ok && orgdomain.TeamNotifications(n) != t.Notifications {
		ns := orgdomain.TeamNotifications(n)
		p.NotificationSetting, changed = &ns, true
	}
	if perm, ok := body.Permission.Get(); ok && teamDefault(string(perm)) != t.DefaultPermission {
		d := teamDefault(string(perm))
		p.DefaultPermission, changed = &d, true
	}
	parent, set, err := s.newParent(ctx, x, v, t, body)
	if err != nil {
		return nil, "", err
	}
	if set {
		p.Parent, field, changed = &parent, "parent_team_id", true
	}
	if !changed {
		return nil, "", nil
	}
	nested := t.ParentID != nil
	if set {
		nested = parent != ""
	}
	if privacy == orgdomain.TeamSecret && nested {
		return nil, "", x.teamInvalid("custom", "privacy", msgTeamSecretNested)
	}
	if p.Privacy != nil && privacy == orgdomain.TeamSecret {
		children, err := s.reader.ChildTeams(ctx, v, t, false, projection.PageArgs{})
		if err != nil {
			return nil, "", fmt.Errorf("child teams: %w", err)
		}
		if children.Total > 0 {
			err := x.teamUnprocessable(msgTeamSecretParent)
			x.problem.docs = docsTeamUpdateLegacy
			return nil, "", err
		}
	}
	return &p, field, nil
}

// newParent is the parent an edit names, by ID (which wins) or slug, as its
// slug ("" for none, from null), and whether it changes the team's.
func (s *service) newParent(ctx context.Context, x *exchange, v auth.Viewer, t orgproj.Team, body oas.TeamsUpdateInOrgReq) (string, bool, error) {
	var id *int
	var slug *string
	switch {
	case body.ParentTeamID.Set && body.ParentTeamID.Null, !body.ParentTeamID.Set && body.ParentTeamSlug.Set && body.ParentTeamSlug.Null:
		return "", t.ParentID != nil, nil
	case body.ParentTeamID.Set:
		id = &body.ParentTeamID.Value
	case body.ParentTeamSlug.Set:
		slug = &body.ParentTeamSlug.Value
	default:
		return "", false, nil
	}
	parent, err := s.parentTeam(ctx, x, v, t.Org, id, slug)
	if err != nil {
		return "", false, err
	}
	return parent.Slug, t.ParentID == nil || *t.ParentID != parent.ID, nil
}

// TeamsDeleteInOrg is DELETE /orgs/{org}/teams/{team_slug}: an owner or the
// team's maintainer deleting it, 204 (captured: graphql-shape 070). An owner
// deletes its child teams with it ("If you are an organization owner,
// deleting a parent team will delete all of its child teams as well", the
// description); a maintainer who isn't an owner is 403 for a team with child
// teams (believed, the conservative reading: TeamDeleted).
func (s *service) TeamsDeleteInOrg(ctx context.Context, params oas.TeamsDeleteInOrgParams) (oas.TeamsDeleteInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.teamAdmin(ctx, x, v, params.Org, params.TeamSlug, x.requireAccepted, x.notFound) // captured: teams-1 042, a non-member's 404
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.TeamDeleted{Org: t.Org.Login, Team: t.Slug}, x.teamRefusals("team")); err != nil {
		return nil, err
	}
	return &oas.TeamsDeleteInOrgNoContent{}, nil
}

// teamMembershipBody is a team membership as GET
// /orgs/{org}/teams/{team_slug}/memberships/{username} shows it.
func (x *exchange) teamMembershipBody(t orgproj.Team, login string, role orgdomain.TeamRole, state string) (*oas.TeamMembership, error) {
	o := newObj().set("url", x.teamAPI(t)+"/memberships/"+login).set("role", string(role)).set("state", state)
	var out oas.TeamMembership
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TeamsAddOrUpdateMembershipForUserInOrg is PUT
// /orgs/{org}/teams/{team_slug}/memberships/{username}: an owner or the
// team's maintainer adding an organisation member to the team, or changing
// their role, 200 with the membership, active (the same role again changes
// nothing). An owner adding someone who isn't a member invites them to the
// organisation with the team, and the membership is pending until they
// accept (GitHub's description; card 076's invitation, under its rate
// limit). Believed: a maintainer who isn't an owner adding a non-member is
// 403, an organisation is 422, and an unknown user 404. A non-member as a
// maintainer, and a pending invitee whose invitation hasn't the team, are
// not implemented (the invitation would need changing).
func (s *service) TeamsAddOrUpdateMembershipForUserInOrg(ctx context.Context, req oas.OptTeamsAddOrUpdateMembershipForUserInOrgReq, params oas.TeamsAddOrUpdateMembershipForUserInOrgParams) (oas.TeamsAddOrUpdateMembershipForUserInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.teamAdmin(ctx, x, v, params.Org, params.TeamSlug, x.scoped(teamMemberScopes...), func() error {
		return x.fail(http.StatusForbidden, msgTeamMembershipNeedsAdmin) // captured: teams-1 013
	})
	if err != nil {
		return nil, err
	}
	role := orgdomain.TeamMember
	if b, ok := req.Get(); ok && b.Role.Or(oas.TeamsAddOrUpdateMembershipForUserInOrgReqRoleMember) == oas.TeamsAddOrUpdateMembershipForUserInOrgReqRoleMaintainer {
		role = orgdomain.TeamMaintainer
	}
	u, err := s.teamTarget(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	m, ok, err := s.standing(ctx, u, t.Org.Login)
	if err != nil {
		return nil, err
	}
	if ok && m.State == orgproj.StateActive {
		return s.addTeamMember(ctx, x, v, t, u, role)
	}
	// ok here is a pending membership on an unexpired invitation: standing
	// reads one whose invitation has expired as none, so that invitee is
	// invited afresh below, as MemberInvited allows.
	_, has, err := s.reader.TeamInvitationTo(ctx, t, u.ID)
	if err != nil {
		return nil, fmt.Errorf("team invitation: %w", err)
	}
	if has && role == orgdomain.TeamMember {
		return x.teamMembershipBody(t, u.Login, role, string(orgproj.StatePending))
	}
	switch {
	case !t.ViewerIsOwner:
		return nil, x.fail(http.StatusForbidden, msgTeamInviteNeedsOwner)
	case has:
		return nil, x.notImplemented("making a pending invitee a team's maintainer (an invitation's teams are joined as a member)")
	case ok:
		return nil, x.notImplemented("adding a pending invitee to another team (their invitation would change)")
	case role == orgdomain.TeamMaintainer:
		return nil, x.notImplemented("inviting a non-member to a team as a maintainer (an invitation's teams are joined as a member)")
	}
	return s.inviteToTeam(ctx, x, v, t, u)
}

// teamTarget is the account a team membership names: a user, the 422 for an
// organisation (GitHub's description), or the 404.
func (s *service) teamTarget(ctx context.Context, x *exchange, login string) (orgproj.Account, error) {
	u, err := s.reader.User(ctx, login)
	if err == nil || !errors.Is(err, orgproj.ErrNotFound) {
		if err != nil {
			return orgproj.Account{}, fmt.Errorf("user: %w", err)
		}
		return u, nil
	}
	if _, err := s.reader.Org(ctx, auth.Viewer(""), login); err == nil {
		return orgproj.Account{}, x.validationFailed(msgTeamMemberIsOrg)
	}
	return orgproj.Account{}, x.notFound()
}

// addTeamMember adds an active member, or changes their role, and answers
// their membership; the role they have already changes nothing.
func (s *service) addTeamMember(ctx context.Context, x *exchange, v auth.Viewer, t orgproj.Team, u orgproj.Account, role orgdomain.TeamRole) (*oas.TeamMembership, error) {
	own, err := s.ownTeamRole(ctx, t, u)
	if err != nil {
		return nil, err
	}
	if own != role {
		if err := s.command(x, v, orgdomain.TeamMemberAdded{Org: t.Org.Login, Team: t.Slug, Member: u.Login, Role: role}, x.teamRefusals(fieldRole)); err != nil {
			return nil, err
		}
	}
	_, got, err := s.reader.TeamMembershipOf(ctx, t, u.Login)
	if err != nil {
		return nil, fmt.Errorf("team membership: %w", err)
	}
	return x.teamMembershipBody(t, u.Login, got, string(orgproj.StateActive))
}

// inviteToTeam invites a non-member to the organisation with the team, as
// a member, and answers the pending membership.
func (s *service) inviteToTeam(ctx context.Context, x *exchange, v auth.Viewer, t orgproj.Team, u orgproj.Account) (*oas.TeamMembership, error) {
	o, err := s.org(ctx, x, v, t.Org.Login)
	if err != nil {
		return nil, err
	}
	over, limit, err := s.overInvitationLimit(ctx, o)
	if err != nil {
		return nil, err
	}
	if over {
		return nil, x.fail(http.StatusForbidden, fmt.Sprintf(msgInvitationLimitFmt, limit))
	}
	ref := x.invitationRefusals()
	ref.exists, ref.reference = nil, nil
	if err := s.command(x, v, orgdomain.MemberInvited{Org: o.Login, Invitee: u.Login, Role: orgdomain.RoleMember, Teams: []string{t.Slug}}, ref); err != nil {
		return nil, err
	}
	return x.teamMembershipBody(t, u.Login, orgdomain.TeamMember, string(orgproj.StatePending))
}

// TeamsRemoveMembershipForUserInOrg is DELETE
// /orgs/{org}/teams/{team_slug}/memberships/{username}: an owner or the
// team's maintainer removing a member of the team itself, or the member
// leaving, 204. Someone who isn't in the team itself (a child team's member,
// or no member) is 204 with nothing changed (believed, as removing a
// collaborator who isn't one); a pending invitee with the team isn't
// modelled, as whether it changes the invitation isn't known.
func (s *service) TeamsRemoveMembershipForUserInOrg(ctx context.Context, params oas.TeamsRemoveMembershipForUserInOrgParams) (oas.TeamsRemoveMembershipForUserInOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.gatedTeam(ctx, x, v, params.Org, params.TeamSlug, x.scoped(teamMemberScopes...))
	if err != nil {
		return nil, err
	}
	u, err := s.targetUser(ctx, x, params.Username)
	if err != nil {
		return nil, err
	}
	if !t.CanAdminister() && !strings.EqualFold(u.Login, string(v)) {
		return nil, x.fail(http.StatusForbidden, msgTeamNeedsAdmin)
	}
	own, err := s.ownTeamRole(ctx, t, u)
	if err != nil {
		return nil, err
	}
	if own == "" {
		if _, has, err := s.reader.TeamInvitationTo(ctx, t, u.ID); err != nil {
			return nil, fmt.Errorf("team invitation: %w", err)
		} else if has {
			return nil, x.notImplemented("removing a pending invitee from a team (their invitation would change)")
		}
		return &oas.TeamsRemoveMembershipForUserInOrgNoContent{}, nil
	}
	if err := s.command(x, v, orgdomain.TeamMemberRemoved{Org: t.Org.Login, Team: t.Slug, Member: u.Login}, x.teamRefusals("username")); err != nil {
		return nil, err
	}
	return &oas.TeamsRemoveMembershipForUserInOrgNoContent{}, nil
}

// ownTeamRole is the user's role in the team itself, not only a child
// team's, "" for none.
func (s *service) ownTeamRole(ctx context.Context, t orgproj.Team, u orgproj.Account) (orgdomain.TeamRole, error) {
	page, err := s.reader.TeamMembers(ctx, t, orgproj.TeamMemberQuery{Membership: orgproj.MembersImmediate, Login: u.Login, Page: projection.PageArgs{Size: 1}})
	if err != nil {
		return "", fmt.Errorf("team members: %w", err)
	}
	if len(page.Items) == 0 {
		return "", nil
	}
	return page.Items[0].Role, nil
}

// teamGrant is a team repository permission as the domain's: REST's legacy
// pull and push, or the name of a role; none sent is the team's own
// permission attribute (the description). Another role ("moderate",
// or an organisation's custom role) isn't modelled.
func (x *exchange) teamGrant(t orgproj.Team, sent oas.OptString) (orgdomain.Permission, error) {
	if !sent.Set {
		return t.DefaultPermission, nil
	}
	switch p := sent.Value; p {
	case permPull, string(orgdomain.Read):
		return orgdomain.Read, nil
	case permPush, string(orgdomain.Write):
		return orgdomain.Write, nil
	case string(orgdomain.Triage), string(orgdomain.Maintain), string(orgdomain.Admin):
		return orgdomain.Permission(p), nil
	default:
		return "", x.notImplemented(fmt.Sprintf("the repository role %q (the twin has pull, triage, push, maintain and admin)", p))
	}
}

// TeamsAddOrUpdateRepoPermissionsInOrg is PUT
// /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo}: an owner, or the
// team's maintainer who is an admin of the repository, giving the team a
// permission on one of the organisation's repositories, or changing it, 204
// (captured: graphql-shape 003, an owner's pull). The same permission again
// changes nothing. A repository the viewer can't see is 404, another
// account's is 422 (believed).
func (s *service) TeamsAddOrUpdateRepoPermissionsInOrg(ctx context.Context, req oas.OptTeamsAddOrUpdateRepoPermissionsInOrgReq, params oas.TeamsAddOrUpdateRepoPermissionsInOrgParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.teamAdmin(ctx, x, v, params.Org, params.TeamSlug, x.requireAccepted, x.teamNeedsAdmin)
	if err != nil {
		return err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	perm, err := x.teamGrant(t, req.Or(oas.TeamsAddOrUpdateRepoPermissionsInOrgReq{}).Permission)
	if err != nil {
		return err
	}
	if r.Owner.ID != t.Org.ID {
		return x.teamInvalid("invalid", "repository", "")
	}
	if !t.ViewerIsOwner && !r.CanAdminister() {
		return x.fail(http.StatusForbidden, msgTeamNeedsAdmin)
	}
	own, err := s.reader.TeamGrant(ctx, t, r.ID)
	if err != nil {
		return fmt.Errorf("team grant: %w", err)
	}
	if own == perm {
		return nil
	}
	return s.command(x, v, orgdomain.TeamRepoAdded{Org: t.Org.Login, Team: t.Slug, Repo: r.FullName(), Permission: perm}, x.teamRefusals("permission"))
}

// TeamsRemoveRepoInOrg is DELETE
// /orgs/{org}/teams/{team_slug}/repos/{owner}/{repo}: an owner or the
// team's maintainer taking the repository from the team, or a member who
// can see the team and administers the repository (captured: org-writes
// teams-1 and -2, alpha 204), 204 ("This does not delete the repository, it
// just removes it from the team", the description). A repository the team
// hasn't itself is 204 with nothing changed, and one the viewer can't see
// 404 (believed).
func (s *service) TeamsRemoveRepoInOrg(ctx context.Context, params oas.TeamsRemoveRepoInOrgParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	t, err := s.gatedTeam(ctx, x, v, params.Org, params.TeamSlug, x.scoped(teamMemberScopes...))
	if err != nil {
		return err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return err
	}
	if !t.CanAdminister() && !r.CanAdminister() {
		return x.fail(http.StatusForbidden, msgTeamNeedsAdmin)
	}
	own, err := s.reader.TeamGrant(ctx, t, r.ID)
	if err != nil {
		return fmt.Errorf("team grant: %w", err)
	}
	if own == orgdomain.None {
		return nil
	}
	return s.command(x, v, orgdomain.TeamRepoRemoved{Org: t.Org.Login, Team: t.Slug, Repo: r.FullName()}, x.teamRefusals("repository"))
}
