package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// The user reads card 067 adds: an account by ID, GitHub's list of every
// account, the hovercard and the viewer's email addresses
// (docs/rest-organisation.md).

// publicUserOf is the public-user of an account, with its profile and public
// repository count read.
func (s *service) publicUserOf(ctx context.Context, x *exchange, a orgproj.Account, withNotificationEmail bool) (oas.PublicUser, error) {
	o, err := s.publicUserObj(ctx, x, a, withNotificationEmail)
	if err != nil {
		return oas.PublicUser{}, err
	}
	var u oas.PublicUser
	if err := decodeInto(o, &u); err != nil {
		return oas.PublicUser{}, err
	}
	return u, nil
}

// publicUserObj is publicUserOf's body before it is typed.
func (s *service) publicUserObj(ctx context.Context, x *exchange, a orgproj.Account, withNotificationEmail bool) (*obj, error) {
	n, err := s.reader.PublicRepoCount(ctx, a.Login)
	if err != nil {
		return nil, fmt.Errorf("public repos: %w", err)
	}
	p, err := s.reader.Profile(ctx, a.ID)
	if err != nil {
		return nil, fmt.Errorf("profile: %w", err)
	}
	f, err := s.follows(ctx, a.ID)
	if err != nil {
		return nil, err
	}
	x.lastModified = a.UpdatedAt // captured: its updated_at
	return x.publicUser(a, p, n, f, withNotificationEmail), nil
}

// privateUserOf is the private-user of the viewer's own account a, which
// GET /user (withNotificationEmail) and PATCH /user (without it) answer a
// token with the user scope (captured: org-writes profile-1 002, 003, 006).
func (s *service) privateUserOf(ctx context.Context, x *exchange, a orgproj.Account, withNotificationEmail bool) (oas.PrivateUser, error) {
	o, err := s.publicUserObj(ctx, x, a, withNotificationEmail)
	if err != nil {
		return oas.PrivateUser{}, err
	}
	p, err := s.reader.UserPrivate(ctx, a.ID)
	if err != nil {
		return oas.PrivateUser{}, fmt.Errorf("user private: %w", err)
	}
	x.privateUser(o, p)
	var u oas.PrivateUser
	if err := decodeInto(o, &u); err != nil {
		return oas.PrivateUser{}, err
	}
	return u, nil
}

// webFlowRead is what the twin doesn't know of the account the committer of
// GitHub's own commits links to (orgproj.WebFlow).
const webFlowRead = "reading GitHub's web-flow account, of which only a commit's committer is known"

// webFlowGate refuses a path that reads the account, or something of it.
func webFlowGate(w http.ResponseWriter, x *exchange, path string) bool {
	rest, ok := strings.CutPrefix(path, "/users/")
	login, _, _ := strings.Cut(rest, "/")
	if !ok || !orgdomain.IsWebFlow(login) {
		return false
	}
	_ = x.notImplemented(webFlowRead)
	x.problem.write(w, x)
	return true
}

// UsersGetByID is GET /user/{account_id}: the account with the ID, a user or
// an organisation, as GET /users/{username} shows it, to anyone (captured
// 2026-12-03, org-users 136 and 137: alpha and mojombo, as every persona and
// anonymously). The 404 is believed to be GET /users/{username}'s.
func (s *service) UsersGetByID(ctx context.Context, params oas.UsersGetByIDParams) (oas.UsersGetByIDRes, error) {
	x := exchangeFrom(ctx)
	if int64(params.AccountID) == orgdomain.WebFlowID {
		return nil, x.notImplemented(webFlowRead)
	}
	a, err := s.reader.AccountByID(ctx, int64(params.AccountID), orgproj.KindUser, orgproj.KindOrganization)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.failDocs(http.StatusNotFound, "Not Found", genericDocs)
	}
	if err != nil {
		return nil, fmt.Errorf("account: %w", err)
	}
	u, err := s.publicUserOf(ctx, x, a, false)
	if err != nil {
		return nil, err
	}
	out := oas.NewPublicUserUsersGetByIDOK(u)
	return &out, nil
}

// UsersList is GET /users: every account, users and organisations, in the
// order of their IDs, after since, to anyone. It pages by since alone, and
// its Link has rel="next" (since the page's last ID, while more follow) and
// rel="first" as a URI template, as GET /organizations (captured 2026-12-03,
// org-users 134, 135 and 601: `<.../users?per_page=3&since=3>; rel="next",
// <.../users{?since}>; rel="first"`).
func (s *service) UsersList(ctx context.Context, params oas.UsersListParams) (oas.UsersListRes, error) {
	x := exchangeFrom(ctx)
	var since int64
	if raw := strings.TrimSpace(params.Since.Value); raw != "" {
		n, ok := wholeNumber(raw)
		if !ok {
			return nil, x.notImplemented("since that isn't a user ID")
		}
		since = n
	}
	p, err := x.paginate(params.PerPage.Value, "")
	if err != nil {
		return nil, err
	}
	accounts, more, err := s.reader.AllAccounts(ctx, since, int(p.perPage))
	if err != nil {
		return nil, fmt.Errorf("users: %w", err)
	}
	items, err := x.simpleUsers(accounts)
	if err != nil {
		return nil, err
	}
	var rels []string
	if more {
		next := strconv.FormatInt(accounts[len(accounts)-1].ID, 10)
		rels = append(rels, fmt.Sprintf("<%s/users?%s>; rel=\"next\"", x.api, x.queryWith([][2]string{{"since", next}})))
	}
	rels = append(rels, fmt.Sprintf("<%s/users{?since}>; rel=\"first\"", x.api))
	return &oas.UsersListOKHeaders{Link: optLink(strings.Join(rels, ", ")), Response: items}, nil
}

// joinedRecently is how long after signing up GitHub's hovercard says
// "Joined GitHub this month": captured 5 days after, so it isn't the calendar
// month (the personas signed up on 2026-11-28, the capture is 2026-12-03).
// Believed: within 30 days; no older account's hovercard was captured, and
// the twin shows nothing about joining after that.
const joinedRecently = 30 * 24 * time.Hour

// hovercardSubjects are the subject types GET /users/{username}/hovercard
// takes, and whether the twin serves them.
const (
	subjectOrganization = "organization"
	subjectRepository   = "repository"
)

// UsersGetContextForUser is GET /users/{username}/hovercard: what GitHub
// says about someone (captured 2026-12-03, org-users 141 to 345 and 602):
//
//   - "Member of @org" (octicon organization) for an organisation the viewer
//     may see the user's membership of, as GET /user/orgs and
//     User.organizations decide it: a fellow member saw a concealed
//     membership, and the pending invitee, a non-member, didn't;
//   - "Joined GitHub this month" (octicon rocket) for an account at most
//     joinedRecently old;
//   - with subject_type=organization and subject_id, the same (captured with
//     the lab's organisation); believed to name that organisation alone;
//   - with subject_type=repository, believed from GitHub's docs: the same,
//     and "Owns this repository" (octicon repo) when the user owns it.
//
// Not implemented: issue and pull_request subjects, a subject_type without a
// subject_id (or the reverse), a subject that isn't one, an organisation's
// login, and a user in more than one organisation the viewer may see
// (GitHub's sentence for several wasn't captured). Anonymous callers get
// the 401 (captured). GitHub answers 422 for a flagged account (the lab's
// charlie, declared); the twin has no flagged accounts.
func (s *service) UsersGetContextForUser(ctx context.Context, params oas.UsersGetContextForUserParams) (oas.UsersGetContextForUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	a, err := s.reader.Owner(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	if a.Kind != orgproj.KindUser {
		return nil, x.notImplemented("the hovercard of an organization")
	}
	typ, id := strings.TrimSpace(params.SubjectType.Value), strings.TrimSpace(params.SubjectID.Value)
	if (typ == "") != (id == "") {
		return nil, x.notImplemented("subject_type without subject_id, or subject_id without subject_type")
	}
	var contexts []oas.HovercardContextsItem
	orgs, owns, err := s.hovercardSubject(ctx, x, v, typ, id, a)
	if err != nil {
		return nil, err
	}
	for _, o := range orgs {
		contexts = append(contexts, oas.HovercardContextsItem{Message: "Member of @" + o.Login, Octicon: "organization"})
	}
	if owns {
		contexts = append(contexts, oas.HovercardContextsItem{Message: "Owns this repository", Octicon: repoWord})
	}
	if !s.clock.Now().After(a.CreatedAt.Add(joinedRecently)) {
		contexts = append(contexts, oas.HovercardContextsItem{Message: "Joined GitHub this month", Octicon: "rocket"})
	}
	if contexts == nil {
		contexts = []oas.HovercardContextsItem{}
	}
	return &oas.Hovercard{Contexts: contexts}, nil
}

// hovercardSubject applies the hovercard's subject: the organisations to
// name ("Member of"), and whether the user owns the subject repository. An
// organisation subject names only that organisation, looked up directly, if
// the viewer may see the user in it. Otherwise it is the organisations the
// viewer may see the user in, of which more than one isn't implemented.
func (s *service) hovercardSubject(ctx context.Context, x *exchange, v orgproj.Viewer, typ, id string,
	a orgproj.Account,
) ([]orgproj.Org, bool, error) {
	owns := false
	switch typ {
	case "":
	case subjectOrganization:
		o, err := s.subjectOrg(ctx, x, v, id)
		if err != nil {
			return nil, false, err
		}
		m, err := s.reader.UserOrg(ctx, v, a.Login, o.Login)
		if errors.Is(err, orgproj.ErrNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, fmt.Errorf("organization of the user: %w", err)
		}
		return []orgproj.Org{m}, false, nil
	case subjectRepository:
		r, err := s.subjectRepo(ctx, x, v, id)
		if err != nil {
			return nil, false, err
		}
		owns = r.Owner.ID == a.ID
	default:
		return nil, false, x.notImplemented("subject_type=" + typ)
	}
	orgs, err := s.reader.UserOrgs(ctx, v, a.Login, projection.PageArgs{Size: 2})
	if err != nil {
		return nil, false, fmt.Errorf("organizations: %w", err)
	}
	if orgs.Total > 1 {
		return nil, false, x.notImplemented("the hovercard of a user in more than one organization")
	}
	return orgs.Items, owns, nil
}

// subjectOrg is the organisation a hovercard's subject_id names.
func (s *service) subjectOrg(ctx context.Context, x *exchange, v auth.Viewer, id string) (orgproj.Org, error) {
	n, ok := wholeNumber(id)
	if !ok {
		return orgproj.Org{}, x.notImplemented("subject_id that isn't an organization ID")
	}
	o, err := s.reader.OrgByID(ctx, v, n)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Org{}, x.notImplemented("subject_id that isn't an organization")
	}
	if err != nil {
		return orgproj.Org{}, fmt.Errorf("organization: %w", err)
	}
	return o, nil
}

// subjectRepo is the repository a hovercard's subject_id names, if the
// viewer can read it.
func (s *service) subjectRepo(ctx context.Context, x *exchange, v auth.Viewer, id string) (orgproj.Repo, error) {
	n, ok := wholeNumber(id)
	if !ok {
		return orgproj.Repo{}, x.notImplemented("subject_id that isn't a repository ID")
	}
	r, err := s.reader.RepoByID(ctx, v, n)
	if errors.Is(err, orgproj.ErrNotFound) {
		return orgproj.Repo{}, x.notImplemented("subject_id that isn't a repository the viewer can read")
	}
	if err != nil {
		return orgproj.Repo{}, fmt.Errorf("repository: %w", err)
	}
	return r, nil
}

// emailScope is the scope GET /user/emails needs (user includes it). A token
// without it gets a 404 (captured 2026-12-03, org-users 365, 389, 413 and
// 437: every persona's, none of which has it, with X-Accepted-OAuth-Scopes
// "user, user:email").
const emailScope orgdomain.Scope = "user:email"

// UsersListEmailsForAuthenticatedUser is GET /user/emails: the viewer's
// addresses (orgproj.Reader.Emails), paged by page and per_page. Believed
// past the 404: no capture had the scope.
func (s *service) UsersListEmailsForAuthenticatedUser(ctx context.Context, params oas.UsersListEmailsForAuthenticatedUserParams) (oas.UsersListEmailsForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	if !orgdomain.Grants(auth.CredentialFrom(ctx).Scopes, emailScope) {
		return nil, x.notFound()
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	all, err := s.reader.Emails(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("emails: %w", err)
	}
	return &oas.UsersListEmailsForAuthenticatedUserOKHeaders{
		Link: optLink(x.link("/user/emails", p, len(all))), Response: emailPage(all, p),
	}, nil
}

// UsersListPublicEmailsForAuthenticatedUser is GET /user/public_emails: the
// viewer's primary address if it is public. It needs no scope (captured
// 2026-12-03, org-users 366 and the like: 200 with [] and an empty
// X-Accepted-OAuth-Scopes for every persona, whose tokens lack user:email,
// though GitHub's description asks for it).
func (s *service) UsersListPublicEmailsForAuthenticatedUser(ctx context.Context, params oas.UsersListPublicEmailsForAuthenticatedUserParams) (oas.UsersListPublicEmailsForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	all, err := s.reader.PublicEmails(ctx, a)
	if err != nil {
		return nil, fmt.Errorf("public emails: %w", err)
	}
	return &oas.UsersListPublicEmailsForAuthenticatedUserOKHeaders{
		Link: optLink(x.link("/user/public_emails", p, len(all))), Response: emailPage(all, p),
	}, nil
}

// emailPage is one page of addresses, as the generated type.
func emailPage(all []orgproj.Email, p pagination) []oas.Email {
	args := p.args()
	out := []oas.Email{}
	for i := args.Offset; i < len(all) && i < args.Offset+args.Size; i++ {
		e := all[i]
		vis := oas.NilString{Null: true}
		if e.Visibility != nil {
			vis = oas.NewNilString(*e.Visibility)
		}
		out = append(out, oas.Email{Email: e.Email, Primary: e.Primary, Verified: e.Verified, Visibility: vis})
	}
	return out
}

// UsersGetAuthenticated is GET /user. A token without the user scope gets
// the public shape plus notification_email (observed 2026-11-29), and the
// twin models no scopes.
func (s *service) UsersGetAuthenticated(ctx context.Context) (oas.UsersGetAuthenticatedRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, genericDocs)
	if err != nil {
		return nil, err
	}
	if x.privateView() {
		u, err := s.privateUserOf(ctx, x, a, true)
		if err != nil {
			return nil, err
		}
		out := oas.NewPrivateUserUsersGetAuthenticatedOK(u)
		return &out, nil
	}
	u, err := s.publicUserOf(ctx, x, a, true)
	if err != nil {
		return nil, err
	}
	out := oas.NewPublicUserUsersGetAuthenticatedOK(u)
	return &out, nil
}

// UsersGetByUsername is GET /users/{username}, for a user or an organisation
// (observed: an organisation's login is a user here, with type
// "Organization"). The 404 carries the generic documentation_url (observed;
// the operation's own is what every other 404 sends).
func (s *service) UsersGetByUsername(ctx context.Context, params oas.UsersGetByUsernameParams) (oas.UsersGetByUsernameRes, error) {
	x := exchangeFrom(ctx)
	a, err := s.reader.Owner(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) && strings.HasSuffix(params.Username, orgdomain.BotSuffix) {
		// An App's bot, type Bot (card 081; believed: GitHub serves one
		// at its login, as /users/dependabot[bot]).
		a, err = s.reader.Bot(ctx, params.Username)
	}
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.failDocs(http.StatusNotFound, "Not Found", genericDocs)
	}
	if err != nil {
		return nil, fmt.Errorf("user: %w", err)
	}
	u, err := s.publicUserOf(ctx, x, a, false)
	if err != nil {
		return nil, err
	}
	out := oas.NewPublicUserUsersGetByUsernameOK(u)
	return &out, nil
}
