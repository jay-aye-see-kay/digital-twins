package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/control"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The people and the organisations of a world (docs/server.md#accounts): what github.com has
// a page for and GitHub's API doesn't.

const wantUser = `a user, such as {"name": "Ada", "tokens": {"ada-token": {"scopes": ["repo"]}}}`

// userJSON is what a PUT of a user changes: GET /users/{username}'s words, and what only the
// user sees. Emails are by their addresses.
type userJSON struct {
	Name            *string `json:"name"`
	Email           *string `json:"email"` // the public one
	Bio             *string `json:"bio"`
	Company         *string `json:"company"`
	Location        *string `json:"location"`
	Blog            *string `json:"blog"`
	TwitterUsername *string `json:"twitter_username"`
	Hireable        *bool   `json:"hireable"`
	Pronouns        *string `json:"pronouns"`
	TimeZone        *string `json:"time_zone"`

	Emails    map[string]json.RawMessage `json:"emails"`
	TwoFactor *orgdomain.TwoFactor       `json:"two_factor"`
	Flagged   *bool                      `json:"flagged"`
	Tokens    map[string]json.RawMessage `json:"tokens"`
}

// emailJSON has GET /user/emails' words.
type emailJSON struct {
	Primary    bool                      `json:"primary"`
	Verified   bool                      `json:"verified"`
	Visibility orgdomain.EmailVisibility `json:"visibility"` // null but for the primary one
}

// tokenJSON is a token to be: a user's by its scopes, or an installation's, which may be
// narrowed.
type tokenJSON struct {
	Scopes       []string           `json:"scopes"`
	Permissions  map[string]*string `json:"permissions"`
	Repositories []string           `json:"repositories"`

	rest orgdomain.TokenIssued // what else it is told to be, which no body changes
}

// accountJSON is the answer to a PUT of an account.
type accountJSON struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

func (c *ownControl) putUser(r *http.Request, db projection.DB, do control.Doer, body userJSON) (any, error) {
	ctx, login := r.Context(), r.PathValue("login")
	var writes []control.Write
	var emails []orgproj.Email
	switch u, err := c.twin.Reader().User(ctx, login); {
	case errors.Is(err, orgproj.ErrNotFound):
		writes = append(writes, control.By(login, "", orgdomain.UserCreated{Login: login}))
	case err != nil:
		return nil, err
	default:
		login = u.Login
		if emails, err = c.twin.Reader().Emails(ctx, u); err != nil {
			return nil, err
		}
	}
	profile := orgdomain.UserProfileChanged{
		Login: login, Name: body.Name, Email: body.Email, Bio: body.Bio, Company: body.Company, Location: body.Location, Blog: body.Blog,
		TwitterUsername: body.TwitterUsername, Hireable: body.Hireable, Pronouns: body.Pronouns, TimeZone: body.TimeZone,
	}
	if orgdomain.AnySet(profile) {
		writes = append(writes, control.By(login, "", profile))
	}
	for _, address := range slices.Sorted(maps.Keys(body.Emails)) {
		member := "emails." + address
		p, there, err := emailTold(login, address, body.Emails[address], emails)
		if err != nil {
			return nil, control.Of(member, err)
		}
		if !there {
			writes = append(writes, control.By(login, member, p))
		}
	}
	if body.TwoFactor != nil {
		writes = append(writes, control.By(login, "two_factor", orgdomain.UserTwoFactorSet{Login: login, Method: *body.TwoFactor}))
	}
	if body.Flagged != nil {
		writes = append(writes, control.By(eventlog.HarnessActor, "flagged", orgdomain.UserFlagged{Login: login, Lifted: !*body.Flagged}))
	}
	tokens, err := c.tokens(ctx, db, login, login, 0, body.Tokens)
	if err != nil {
		return nil, err
	}
	if _, err := do(append(writes, tokens...)...); err != nil {
		return nil, err
	}
	return c.account(r, login)
}

// emailTold is an address of somebody's as the body says, put onto how it is, and whether that is
// so already.
func emailTold(login, address string, told json.RawMessage, are []orgproj.Email) (p orgdomain.UserEmailSet, there bool, err error) {
	if string(told) == "null" {
		return p, false, fmt.Errorf("%w: the twin has nobody lose an address", eventlog.ErrInvalid)
	}
	var is emailJSON
	for _, e := range are {
		if there = strings.EqualFold(e.Email, address); there {
			is = emailJSON{e.Primary, e.Verified, orgdomain.EmailVisibility(valueOf(e.Visibility))}
			break
		}
	}
	to := is
	if err := control.Onto(told, &to); err != nil {
		return p, false, err
	}
	if is.Primary && !to.Primary {
		to.Visibility = "" // which only a primary one has
	}
	return orgdomain.UserEmailSet{Login: login, Email: address, Primary: to.Primary, Verified: to.Verified, Visibility: to.Visibility}, there && to == is, nil
}

func (c *ownControl) account(r *http.Request, login string) (any, error) {
	a, err := c.twin.Reader().Owner(r.Context(), login)
	return accountJSON{a.ID, a.Login}, err
}

// tokens are the writes that have a login, a user's or that of an App's bot at an installation,
// hold these tokens (control.Tokens). who is the holder in words, which has the account of an
// installation: its App's bot has the one login everywhere.
func (c *ownControl) tokens(ctx context.Context, db projection.DB, who, login string, installation int64, tokens map[string]json.RawMessage) ([]control.Write, error) {
	return control.Tokens(who, tokens, func(token string) (holder string, t tokenJSON, err error) {
		is, err := c.twin.Reader().CredentialForToken(ctx, token)
		if errors.Is(err, orgproj.ErrNotFound) {
			return "", t, nil
		}
		holder, t.Scopes, t.rest.OAuthClientID = string(is.Viewer), is.Scopes, is.ClientID
		if g := is.Installation; g != nil {
			holder, t.rest.ExpiresAt = botAt(holder, g.Org), g.ExpiresAt
			t.Permissions, t.Repositories = orgproj.Narrowed(db, token)
		}
		return holder, t, err
	}, func(token string, t tokenJSON) eventlog.Payload {
		p := t.rest
		p.Token, p.Login, p.Installation, p.Repositories = token, login, installation, t.Repositories
		if p.Scopes = t.Scopes; p.Scopes != nil { // in any order
			p.Scopes = append([]string{}, p.Scopes...)
			slices.Sort(p.Scopes)
		}
		if t.Permissions != nil {
			p.Permissions = control.Merged(nil, t.Permissions)
		}
		return p
	}, func(token string) eventlog.Payload { return orgdomain.TokenRevoked{Token: token} })
}

func botAt(bot, account string) string { return bot + " on " + account }

const wantOrg = `an organisation, such as {"owner": "ada", "members": {"ben": "member"}, "plan": {"name": "team", "seats": 10}}`

// orgJSON is what a PUT of an organisation changes. The settings are those of GET /orgs/{org}
// that its PATCH doesn't take, by the same names, and those for packages, which no API shows.
type orgJSON struct {
	// Owner makes it, and is its first owner. Of one that is there it has to be one.
	Owner string          `json:"owner"`
	Plan  json.RawMessage `json:"plan"`
	// Members are who has which role, null for who leaves.
	Members map[string]*orgdomain.Role `json:"members"`

	DefaultRepositoryBranch              *string `json:"default_repository_branch"`
	TwoFactorRequirementEnabled          *bool   `json:"two_factor_requirement_enabled"`
	MembersCanChangeRepoVisibility       *bool   `json:"members_can_change_repo_visibility"`
	MembersCanDeleteRepositories         *bool   `json:"members_can_delete_repositories"`
	MembersCanDeleteIssues               *bool   `json:"members_can_delete_issues"`
	MembersCanInviteOutsideCollaborators *bool   `json:"members_can_invite_outside_collaborators"`
	MembersCanCreateTeams                *bool   `json:"members_can_create_teams"`
	MembersCanViewDependencyInsights     *bool   `json:"members_can_view_dependency_insights"`
	ReadersCanCreateDiscussions          *bool   `json:"readers_can_create_discussions"`
	DisplayCommenterFullName             *bool   `json:"display_commenter_full_name_setting_enabled"`

	MembersCanPublishPublicPackages   *bool `json:"members_can_publish_public_packages"`
	MembersCanPublishPrivatePackages  *bool `json:"members_can_publish_private_packages"`
	MembersCanPublishInternalPackages *bool `json:"members_can_publish_internal_packages"`
	PackagesInheritAccess             *bool `json:"packages_inherit_access"`
}

type planJSON struct {
	Name         string `json:"name"`
	Space        int    `json:"space"`
	PrivateRepos int    `json:"private_repos"`
	Seats        int    `json:"seats"`
}

func (c *ownControl) putOrg(r *http.Request, db projection.DB, do control.Doer, body orgJSON) (any, error) {
	ctx, login, owner := r.Context(), r.PathValue("login"), body.Owner
	switch a, err := c.twin.Reader().Owner(ctx, login); {
	case errors.Is(err, orgproj.ErrNotFound) || err == nil && a.Kind != orgproj.KindOrganization:
		if owner == "" {
			return nil, control.Of("owner", fmt.Errorf("%w: there is no organisation %q, and a new one has an owner", eventlog.ErrInvalid, login))
		}
		if _, err := do(control.By(owner, "", orgdomain.OrgCreated{Login: login})); err != nil {
			return nil, control.OfReference("owner", err)
		}
	case err != nil:
		return nil, err
	case owner == "":
		if owner, err = orgproj.OwnerOf(db, login); err != nil {
			return nil, err
		}
	default:
		o, err := orgproj.InOrg(db, eventlog.Event{Actor: owner}, login)
		if err != nil {
			return nil, control.Of("owner", err)
		}
		if o.Role != orgdomain.RoleAdmin {
			return nil, control.Of("owner", fmt.Errorf("%w: %s is there and %s doesn't own it", eventlog.ErrInvalid, login, owner))
		}
	}
	var writes []control.Write
	if body.Plan != nil {
		plan, err := c.planTold(ctx, login, owner, body.Plan)
		if err != nil {
			return nil, control.Of("plan", err)
		}
		writes = plan
	}
	settings := orgdomain.OrgSettingChanged{
		Org: login, DefaultRepositoryBranch: body.DefaultRepositoryBranch, TwoFactorRequired: body.TwoFactorRequirementEnabled,
		MembersCanChangeRepoVisibility: body.MembersCanChangeRepoVisibility, MembersCanDeleteRepositories: body.MembersCanDeleteRepositories,
		MembersCanDeleteIssues: body.MembersCanDeleteIssues, MembersCanInviteOutsideCollaborators: body.MembersCanInviteOutsideCollaborators,
		MembersCanCreateTeams: body.MembersCanCreateTeams, MembersCanViewDependencyInsights: body.MembersCanViewDependencyInsights,
		ReadersCanCreateDiscussions: body.ReadersCanCreateDiscussions, DisplayCommenterFullName: body.DisplayCommenterFullName,
	}
	if orgdomain.AnySet(settings) {
		writes = append(writes, control.By(owner, "", settings))
	}
	packages := pkgdomain.OrgPackageSettingsChanged{
		Org: login, PublicPackages: body.MembersCanPublishPublicPackages, PrivatePackages: body.MembersCanPublishPrivatePackages,
		InternalPackages: body.MembersCanPublishInternalPackages, InheritAccess: body.PackagesInheritAccess,
	}
	if orgdomain.AnySet(packages) {
		writes = append(writes, control.By(owner, "", packages))
	}
	if _, err := do(append(writes, memberWrites(db, login, owner, body.Members)...)...); err != nil {
		return nil, err
	}
	return c.account(r, login)
}

// planTold is the write that has an organisation's plan be so, put onto the one it has, or none.
func (c *ownControl) planTold(ctx context.Context, org, owner string, told json.RawMessage) ([]control.Write, error) {
	o, err := c.twin.Reader().Org(ctx, orgproj.Viewer(owner), org)
	if err != nil {
		return nil, err
	}
	var is planJSON
	if p := o.Member.Plan; p != nil {
		is = planJSON(*p)
	}
	to := is
	if err := control.Onto(told, &to); err != nil || to == is {
		return nil, err
	}
	return []control.Write{control.By(eventlog.HarnessActor, "plan", orgdomain.OrgPlanSet{Org: org, Name: to.Name, Space: to.Space, PrivateRepos: to.PrivateRepos, Seats: to.Seats})}, nil
}

// memberWrites have an organisation's members be so: its owners first, as one is always left, and
// the one who does it last. Who joins is invited by an owner and accepts, as on GitHub, and an
// invitation that waits is one to this role instead.
func memberWrites(db projection.DB, org, owner string, members map[string]*orgdomain.Role) (writes []control.Write) {
	turn := func(login string) int {
		switch {
		case valueOf(members[login]) == orgdomain.RoleAdmin:
			return 0
		case strings.EqualFold(login, owner):
			return 2
		}
		return 1
	}
	logins := slices.Sorted(maps.Keys(members))
	slices.SortStableFunc(logins, func(a, b string) int { return turn(a) - turn(b) })
	for _, login := range logins {
		is, active := orgproj.RoleIn(db, org, login)
		does := make([]eventlog.Payload, 0, 3) // at most
		switch to := members[login]; {
		case to == nil && is == "", to != nil && active && *to == is:
			continue
		case to == nil:
			does = append(does, orgdomain.MemberRemoved{Org: org, Member: login})
		case active:
			does = append(does, orgdomain.MemberRoleChanged{Org: org, Member: login, Role: *to})
		default:
			if is != "" {
				does = append(does, orgdomain.OrgInvitationCancelled{Org: org, Invitee: login})
			}
			does = append(does, orgdomain.MemberInvited{Org: org, Invitee: login, Role: *to}, orgdomain.InvitationAccepted{Org: org, Invitee: login})
		}
		for _, p := range does {
			actor := owner
			if _, own := p.(orgdomain.InvitationAccepted); own {
				actor = login
			}
			writes = append(writes, control.By(actor, "members."+login, p))
		}
	}
	return writes
}
