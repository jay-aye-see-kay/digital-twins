package server

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine"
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
// user sees. Emails are GET /user/emails' and are added to those there are, or change them.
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
	Emails          []struct {
		Email      string                    `json:"email"`
		Primary    bool                      `json:"primary"`
		Verified   bool                      `json:"verified"`
		Visibility orgdomain.EmailVisibility `json:"visibility"`
	} `json:"emails"`
	TwoFactor *orgdomain.TwoFactor  `json:"two_factor"`
	Flagged   *bool                 `json:"flagged"`
	Tokens    map[string]*tokenJSON `json:"tokens"`
}

// tokenJSON is a token to be: a user's by its scopes, or an installation's, which may be
// narrowed. A null one is to be no longer.
type tokenJSON struct {
	Scopes       []string          `json:"scopes"`
	Permissions  map[string]string `json:"permissions"`
	Repositories []string          `json:"repositories"`
}

// accountJSON is the answer to a PUT of an account.
type accountJSON struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

func draftBy(actor string, p eventlog.Payload) eventlog.Draft {
	return eventlog.Draft{Actor: actor, Payload: p}
}

func (c *ownControl) putUser(r *http.Request, _ projection.DB, do engine.Doer, body userJSON) (any, error) {
	ctx, login := r.Context(), r.PathValue("login")
	var writes []eventlog.Draft
	switch u, err := c.twin.Reader().User(ctx, login); {
	case errors.Is(err, orgproj.ErrNotFound):
		writes = append(writes, draftBy(login, orgdomain.UserCreated{Login: login}))
	case err != nil:
		return nil, err //nolint:wrapcheck // it says what it is
	default:
		login = u.Login
	}
	profile := orgdomain.UserProfileChanged{
		Login: login, Name: body.Name, Email: body.Email, Bio: body.Bio, Company: body.Company, Location: body.Location, Blog: body.Blog,
		TwitterUsername: body.TwitterUsername, Hireable: body.Hireable, Pronouns: body.Pronouns, TimeZone: body.TimeZone,
	}
	if orgdomain.AnySet(profile) {
		writes = append(writes, draftBy(login, profile))
	}
	for _, e := range body.Emails {
		writes = append(writes, draftBy(login, orgdomain.UserEmailSet{Login: login, Email: e.Email, Primary: e.Primary, Verified: e.Verified, Visibility: e.Visibility}))
	}
	if body.TwoFactor != nil {
		writes = append(writes, draftBy(login, orgdomain.UserTwoFactorSet{Login: login, Method: *body.TwoFactor}))
	}
	if body.Flagged != nil {
		writes = append(writes, draftBy(eventlog.HarnessActor, orgdomain.UserFlagged{Login: login, Lifted: !*body.Flagged}))
	}
	tokens, err := c.tokens(r, login, 0, body.Tokens)
	if err != nil {
		return nil, err
	}
	if _, err := do(append(writes, tokens...)...); err != nil {
		return nil, err
	}
	return c.account(r, login)
}

func (c *ownControl) account(r *http.Request, login string) (any, error) {
	a, err := c.twin.Reader().Owner(r.Context(), login)
	return accountJSON{a.ID, a.Login}, err //nolint:wrapcheck // it says what it is
}

// tokens are the writes that have a user, or an App's bot at an installation, hold these
// tokens, by their own strings, and not the null ones. One that is so already takes none.
func (c *ownControl) tokens(r *http.Request, login string, installation int64, tokens map[string]*tokenJSON) (writes []eventlog.Draft, err error) {
	for _, token := range slices.Sorted(maps.Keys(tokens)) {
		t := tokens[token]
		is, err := c.twin.Reader().CredentialForToken(r.Context(), token)
		live := err == nil
		switch {
		case !live && !errors.Is(err, orgproj.ErrNotFound):
			return nil, err //nolint:wrapcheck // it says what it is
		case t == nil && live && !strings.EqualFold(string(is.Viewer), login):
			return nil, fmt.Errorf("%w: %s has no token %q", eventlog.ErrReference, login, token)
		case t == nil && live:
			writes = append(writes, draftBy(eventlog.HarnessActor, orgdomain.TokenRevoked{Token: token}))
		case t != nil && !(live && t.is(is, login, installation)):
			writes = append(writes, draftBy(eventlog.HarnessActor, orgdomain.TokenIssued{
				Token: token, Login: login, Scopes: t.Scopes, Installation: installation, Permissions: t.Permissions, Repositories: t.Repositories,
			}))
		}
	}
	return writes, nil
}

// is says whether a token that somebody has is this one of the holder's. A narrowed one never
// is, so to make it twice is refused, as is to change any.
func (t tokenJSON) is(c orgproj.Credential, login string, installation int64) bool {
	if !strings.EqualFold(string(c.Viewer), login) {
		return false
	}
	if g := c.Installation; g != nil {
		return g.Installation == installation && t.Permissions == nil && t.Repositories == nil && !g.Narrowed() && maps.Equal(g.Permissions, g.Installed)
	}
	return slices.Equal(c.Scopes, slices.Sorted(slices.Values(t.Scopes)))
}

const wantOrg = `an organisation, such as {"owner": "ada", "plan": {"name": "team", "seats": 10}}`

// orgJSON is what a PUT of an organisation changes. The settings are those of GET /orgs/{org}
// that its PATCH doesn't take, by the same names, and those for packages, which no API shows.
type orgJSON struct {
	// Owner makes it, and is its first owner. Of one that is there it has to be one.
	Owner string `json:"owner"`
	Plan  *struct {
		Name         string `json:"name"`
		Space        int    `json:"space"`
		PrivateRepos int    `json:"private_repos"`
		Seats        int    `json:"seats"`
	} `json:"plan"`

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

func (c *ownControl) putOrg(r *http.Request, db projection.DB, do engine.Doer, body orgJSON) (any, error) {
	login, owner := r.PathValue("login"), body.Owner
	var writes []eventlog.Draft
	switch a, err := c.twin.Reader().Owner(r.Context(), login); {
	case errors.Is(err, orgproj.ErrNotFound) || err == nil && a.Kind != orgproj.KindOrganization:
		if owner == "" {
			return nil, fmt.Errorf("%w: there is no organisation %q, and a new one has an owner", eventlog.ErrInvalid, login)
		}
		writes = append(writes, draftBy(owner, orgdomain.OrgCreated{Login: login}))
	case err != nil:
		return nil, err //nolint:wrapcheck // it says what it is
	case owner == "":
		if owner, err = orgproj.OwnerOf(db, login); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
	default:
		o, err := orgproj.InOrg(db, eventlog.Event{Actor: owner}, login)
		if err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
		if o.Role != orgdomain.RoleAdmin {
			return nil, fmt.Errorf("%w: %s is there and %s doesn't own it, which GitHub's API can change", eventlog.ErrInvalid, login, owner)
		}
	}
	if p := body.Plan; p != nil {
		writes = append(writes, draftBy(eventlog.HarnessActor, orgdomain.OrgPlanSet{Org: login, Name: p.Name, Space: p.Space, PrivateRepos: p.PrivateRepos, Seats: p.Seats}))
	}
	settings := orgdomain.OrgSettingChanged{
		Org: login, DefaultRepositoryBranch: body.DefaultRepositoryBranch, TwoFactorRequired: body.TwoFactorRequirementEnabled,
		MembersCanChangeRepoVisibility: body.MembersCanChangeRepoVisibility, MembersCanDeleteRepositories: body.MembersCanDeleteRepositories,
		MembersCanDeleteIssues: body.MembersCanDeleteIssues, MembersCanInviteOutsideCollaborators: body.MembersCanInviteOutsideCollaborators,
		MembersCanCreateTeams: body.MembersCanCreateTeams, MembersCanViewDependencyInsights: body.MembersCanViewDependencyInsights,
		ReadersCanCreateDiscussions: body.ReadersCanCreateDiscussions, DisplayCommenterFullName: body.DisplayCommenterFullName,
	}
	if orgdomain.AnySet(settings) {
		writes = append(writes, draftBy(owner, settings))
	}
	packages := pkgdomain.OrgPackageSettingsChanged{
		Org: login, PublicPackages: body.MembersCanPublishPublicPackages, PrivatePackages: body.MembersCanPublishPrivatePackages,
		InternalPackages: body.MembersCanPublishInternalPackages, InheritAccess: body.PackagesInheritAccess,
	}
	if orgdomain.AnySet(packages) {
		writes = append(writes, draftBy(owner, packages))
	}
	if _, err := do(writes...); err != nil {
		return nil, err
	}
	return c.account(r, login)
}
