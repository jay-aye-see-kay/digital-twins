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

// The repository's reads: the repository itself, its collaborators and the
// lists of repositories (docs/rest-organisation.md).

// ReposGet is GET /repos/{owner}/{repo}. A repository the viewer can't read
// is the same 404 as one that doesn't exist (observed 2026-11-29: the same
// body, documentation_url included).
func (s *service) ReposGet(ctx context.Context, params oas.ReposGetParams) (oas.ReposGetRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	o, err := s.fullRepoObj(ctx, x, v, r)
	if err != nil {
		return nil, err
	}
	x.lastModified = r.UpdatedAt // observed: updated_at, not pushed_at
	var out oas.FullRepository
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// collaboratorsNeedPush is the 403 of the collaborator reads for a viewer
// without push access.
const collaboratorsNeedPush = "Must have push access to view repository collaborators."

// ReposListCollaborators is GET /repos/{owner}/{repo}/collaborators, which
// needs push access.
func (s *service) ReposListCollaborators(ctx context.Context, params oas.ReposListCollaboratorsParams) (oas.ReposListCollaboratorsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	q, err := x.collaboratorQuery(params)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = p.args()
	page, err := s.reader.Collaborators(ctx, v, r.FullName(), q)
	if errors.Is(err, orgproj.ErrForbidden) {
		return nil, x.needsPush(r, collaboratorsNeedPush)
	}
	if err != nil {
		return nil, fmt.Errorf("collaborators: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, c := range page.Items {
		objs[i] = x.collaborator(c.Account, c.Permission)
	}
	items, err := decodeAll[oas.Collaborator](objs)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/collaborators", r.ID)
	return &oas.ReposListCollaboratorsOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// collaboratorQuery reads REST's affiliation and permission. An unknown
// affiliation is all (observed for "bogus"); permission is one of GitHub's
// values (a 422 for any other, observed for "read", "write" and "bogus") and
// keeps collaborators at or above it.
func (x *exchange) collaboratorQuery(params oas.ReposListCollaboratorsParams) (orgproj.CollaboratorQuery, error) {
	var q orgproj.CollaboratorQuery
	switch params.Affiliation.Value {
	case "direct":
		q.Affiliation = orgproj.CollaboratorsDirect
	case "outside":
		q.Affiliation = orgproj.CollaboratorsOutside
	}
	switch params.Permission.Value {
	case "":
	case permPull:
		q.MinPermission = orgdomain.Read
	case "triage":
		q.MinPermission = orgdomain.Triage
	case "push":
		q.MinPermission = orgdomain.Write
	case "maintain":
		q.MinPermission = orgdomain.Maintain
	case wordAdmin:
		q.MinPermission = orgdomain.Admin
	case "moderate":
		return q, x.notImplemented("permission=moderate (the twin has no moderator role)")
	default:
		return q, x.fail(http.StatusUnprocessableEntity, fmt.Sprintf(
			"The permission '%s' is not valid. Supported values are: pull, triage, moderate, push, maintain, admin.", params.Permission.Value))
	}
	return q, nil
}

// ReposGetCollaboratorPermissionLevel is GET
// /repos/{owner}/{repo}/collaborators/{username}/permission, which needs push
// access. Any account that exists has a permission, none included.
func (s *service) ReposGetCollaboratorPermissionLevel(ctx context.Context, params oas.ReposGetCollaboratorPermissionLevelParams) (oas.ReposGetCollaboratorPermissionLevelRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, genericDocs); err != nil {
		return nil, err
	}
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	if !r.Permission.AtLeast(orgdomain.Write) {
		return nil, x.needsPush(r, "Must have push access to view collaborator permission.")
	}
	c, err := s.reader.CollaboratorPermission(ctx, v, r.FullName(), params.Username)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return nil, x.fail(http.StatusNotFound, params.Username+" is not a user")
	case err != nil:
		return nil, fmt.Errorf("permission: %w", err)
	}
	var out oas.RepositoryCollaboratorPermission
	o := newObj().set("permission", legacyPermission(c.Permission)).set("role_name", roleName(c.Permission)).
		set("user", x.collaborator(c.Account, c.Permission))
	if err := decodeInto(o, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// repoOrder is the order of a repository list from REST's sort and direction
// (observed 2026-11-29 on all three list endpoints):
//
//   - no sort (or an empty one) is the listing's own default order, in the
//     direction asked for, ascending when none is: by ID for an
//     organisation's list, by full name for the others;
//   - any sort, even an unknown one, is a sort: created, updated, pushed or
//     full_name, and an unknown one means created;
//   - the direction defaults to descending, except for full_name, and an
//     unknown direction is the default.
func repoOrder(sort, direction string, byDefault orgproj.Sort) (orgproj.Sort, bool) {
	order, desc := byDefault, false
	if sort != "" {
		switch sort {
		case "updated":
			order = orgproj.SortUpdated
		case "pushed":
			order = orgproj.SortPushed
		case "full_name":
			order = orgproj.SortFullName
		default:
			order = orgproj.SortCreated
		}
		desc = order != orgproj.SortFullName
	}
	switch direction {
	case "asc":
		desc = false
	case "desc":
		desc = true
	}
	return order, desc
}

// minimalRepos builds a list of repositories as minimal-repository.
func (s *service) minimalRepos(ctx context.Context, x *exchange, v auth.Viewer, repos []orgproj.Repo) ([]oas.MinimalRepository, error) {
	objs := make([]*obj, len(repos))
	for i, r := range repos {
		o, err := s.repoObj(ctx, x, v, r)
		if err != nil {
			return nil, err
		}
		objs[i] = o
	}
	return decodeAll[oas.MinimalRepository](objs)
}

// ReposListForOrg is GET /orgs/{org}/repos. type is all (also for an unknown
// one: observed), public, private, forks, sources, member (the repositories
// the viewer has a permission row on through membership or a grant: none for a
// non-member) or internal (none: the twin has no internal repositories).
func (s *service) ReposListForOrg(ctx context.Context, params oas.ReposListForOrgParams) (*oas.ReposListForOrgOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	var f orgproj.RepoFilter
	switch params.Type.Value {
	case wordPublic:
		f.Visibility = orgdomain.Public
	case wordPrivate:
		f.Visibility = orgdomain.Private
	case "internal":
		f.Visibility = "internal"
	case "forks":
		f.IsFork = new(true)
	case "sources":
		f.IsFork = new(false)
	case wordMember:
		f.Related = true
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortID)
	page, err := s.reader.OwnerRepos(ctx, v, params.Org, orgproj.RepoQuery{Sort: sort, Descending: desc, Filter: f, Page: p.args()})
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	objs := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		if objs[i], err = s.repoObj(ctx, x, v, r); err != nil {
			return nil, err
		}
		if v == "" {
			// Unlike every other repository read, an organisation's list
			// gives an anonymous caller permissions: pull, as anyone has on a
			// public repository (captured 2026-12-03, org-users 581; a
			// user's list and GET /repos/{owner}/{repo} give none).
			objs[i].set("permissions", permissions(orgdomain.Read))
		}
		// An organisation's list has its repositories' custom properties,
		// and an admin's security_and_analysis, as their own pages do
		// (captured 2026-12-03, org-users); a user's list has neither.
		objs[i].set("custom_properties", customProperties(r))
		if r.Security != nil {
			objs[i].set("security_and_analysis", securityAndAnalysis(*r.Security))
		}
	}
	items, err := decodeAll[oas.MinimalRepository](objs)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForOrgOKHeaders{Link: optLink(x.link(orgPath(o, "/repos"), p, page.Total)), Response: items}, nil
}

// ReposListForks is GET /repos/{owner}/{repo}/forks: the repository's own
// forks the viewer can see, as minimal-repository with the viewer's
// permissions (captured 2026-12-02, forks 009). sort is newest (the default,
// by created_at) or oldest. stargazers and watchers are "not implemented"
// (docs/rest-organisation.md): the description says the first "will sort by
// star count" and not which way, and of the second nothing, so whether it
// counts stars, as watchers_count does, or subscribers is open. believed: an unknown sort is newest, as other lists' are.
func (s *service) ReposListForks(ctx context.Context, params oas.ReposListForksParams) (oas.ReposListForksRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.repo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	q := orgproj.RepoQuery{Sort: orgproj.SortCreated, Descending: true}
	switch params.Sort.Value {
	case "oldest":
		q.Descending = false
	case "stargazers", "watchers":
		return nil, x.notImplemented("sort=" + params.Sort.Value + " (its direction and what it counts aren't documented)")
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	q.Page = p.args()
	page, err := s.reader.Forks(ctx, v, r.FullName(), q)
	if err != nil {
		return nil, fmt.Errorf("forks: %w", err)
	}
	items, err := s.minimalRepos(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/forks", r.ID)
	return &oas.ReposListForksOKHeaders{Link: optLink(x.link(path, p, page.Total)), Response: items}, nil
}

// ReposListForUser is GET /users/{username}/repos: an account's public
// repositories, the same for every viewer, by full name unless sorted.
// Observed 2026-11-29: type=public or private changes nothing, and an
// organisation's login is taken. type picks which (captured: org-reads):
//
//   - member: the public repositories the user has a direct grant on but
//     doesn't own; none for an organisation, and none for an owner of an
//     organisation for its repositories, which ownership reaches without a
//     grant (ghtwin-admin's list is empty). A private repository with a
//     grant isn't listed, even to a viewer who can read it (admin asking
//     about alpha);
//   - all: owner and member together;
//   - owner, or anything else: the ones the account owns.
func (s *service) ReposListForUser(ctx context.Context, params oas.ReposListForUserParams) (*oas.ReposListForUserOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	owner, err := s.reader.Owner(ctx, params.Username)
	if errors.Is(err, orgproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("owner: %w", err)
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	link := fmt.Sprintf("/user/%d/repos", owner.ID)
	if params.Type.Value == wordMember && owner.Kind != orgproj.KindUser {
		return &oas.ReposListForUserOKHeaders{Response: []oas.MinimalRepository{}}, nil
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortFullName)
	q := orgproj.RepoQuery{Sort: sort, Descending: desc, Filter: orgproj.RepoFilter{Visibility: orgdomain.Public}, Page: p.args()}
	var page projection.Paged[orgproj.Repo]
	switch {
	case owner.Kind == orgproj.KindUser && (params.Type.Value == wordMember || params.Type.Value == wordAll):
		rel := orgproj.UserRepoRelation{OwnerAffiliations: []orgproj.Affiliation{orgproj.AffiliationCollaborator}}
		if params.Type.Value == wordAll {
			rel.OwnerAffiliations = append(rel.OwnerAffiliations, orgproj.AffiliationOwner)
		}
		page, err = s.reader.UserRepos(ctx, v, owner.Login, rel, q)
	default:
		page, err = s.reader.OwnerRepos(ctx, v, owner.Login, q)
	}
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	items, err := s.minimalRepos(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForUserOKHeaders{Link: optLink(x.link(link, p, page.Total)), Response: items}, nil
}

// affiliations reads REST's comma-separated affiliation: the three values it
// knows, case-sensitively, in any order, and unknown ones dropped, so a list
// with none of them is empty (observed 2026-11-29).
func affiliations(s string) []orgproj.Affiliation {
	var out []orgproj.Affiliation
	for part := range strings.SplitSeq(s, ",") {
		switch a := orgproj.Affiliation(part); a {
		case orgproj.AffiliationOwner, orgproj.AffiliationCollaborator, orgproj.AffiliationOrganizationMember:
			if !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

// allAffiliations is GET /user/repos' default affiliation.
func allAffiliations() []orgproj.Affiliation {
	return []orgproj.Affiliation{orgproj.AffiliationOwner, orgproj.AffiliationCollaborator, orgproj.AffiliationOrganizationMember}
}

const userReposDocs = "https://docs.github.com/rest/repos/repos#list-repositories-for-the-authenticated-user"

// ReposListForAuthenticatedUser is GET /user/repos: the repositories related
// to the user. Observed 2026-11-29:
//
//   - visibility (all, public, private) and affiliation, or type, which can't
//     be mixed with them (a 422, even type=all);
//   - affiliation defaults to owner, collaborator and organization_member;
//   - type: owner, public and private are that affiliation or visibility over
//     the default affiliations, member is the repositories the user
//     collaborates on (a direct grant: not a member's base read), anything
//     else is all;
//   - an unknown visibility is all, and an affiliation with no known value
//     lists nothing.
func (s *service) ReposListForAuthenticatedUser(ctx context.Context, params oas.ReposListForAuthenticatedUserParams) (oas.ReposListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, userReposDocs); err != nil {
		return nil, err
	}
	affil, vis, err := x.viewerRepoSelection(params)
	if err != nil {
		return nil, err
	}
	membershipOnly, err := x.sinceBefore(params)
	if err != nil {
		return nil, err
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	sort, desc := repoOrder(params.Sort.Value, params.Direction.Value, orgproj.SortFullName)
	page, err := s.reader.ViewerRepos(ctx, v, orgproj.ViewerRepoQuery{
		Sort: sort, Descending: desc, Filter: orgproj.RepoFilter{Visibility: vis}, Page: p.args(), Affiliations: affil,
		MembershipOnly: membershipOnly,
	})
	if err != nil {
		return nil, fmt.Errorf("repositories: %w", err)
	}
	items, err := s.repositories(ctx, x, v, page.Items)
	if err != nil {
		return nil, err
	}
	return &oas.ReposListForAuthenticatedUserOKHeaders{Link: optLink(x.link("/user/repos", p, page.Total)), Response: items}, nil
}

// viewerRepoSelection reads GET /user/repos' affiliation, visibility and type
// into the affiliations and visibility to list, and refuses what the twin
// can't honour: type with either of the others (a 422, observed).
func (x *exchange) viewerRepoSelection(params oas.ReposListForAuthenticatedUserParams) ([]orgproj.Affiliation, orgdomain.Visibility, error) {
	if params.Type.Set && (params.Visibility.Set || params.Affiliation.Set) {
		return nil, "", x.failDocs(http.StatusUnprocessableEntity, "If you specify visibility or affiliation, you cannot specify type.",
			"https://docs.github.com/rest/reference/repos#list-repositories-for-the-authenticated-user")
	}
	affil := allAffiliations()
	var vis orgdomain.Visibility
	if params.Type.Set {
		switch params.Type.Value {
		case "owner":
			affil = []orgproj.Affiliation{orgproj.AffiliationOwner}
		case wordPublic:
			vis = orgdomain.Public
		case wordPrivate:
			vis = orgdomain.Private
		case wordMember:
			affil = []orgproj.Affiliation{orgproj.AffiliationCollaborator}
		}
		return affil, vis, nil
	}
	if params.Affiliation.Set {
		affil = affiliations(params.Affiliation.Value)
	}
	switch params.Visibility.Value {
	case wordPublic:
		vis = orgdomain.Public
	case wordPrivate:
		vis = orgdomain.Private
	}
	return affil, vis, nil
}

// sinceBefore reads GET /user/repos' since and before. Neither is a time
// filter as far as GitHub showed (captured: org-reads 41 to 45): with either,
// any value (a timestamp before or after every repository, 2030, or "nope"),
// alpha's list was private-collab alone, the one repository alpha reaches
// only through the organisation, where without them it is all four (the
// scopes capture). So either keeps only the repositories reached through
// membership alone (orgproj.ViewerRepoQuery.MembershipOnly), whatever its
// value; believed in general, never a guessed time rule. With affiliation or
// type alongside, nothing was seen, so that is not implemented
// (docs/rest-organisation.md#query-parameters).
func (x *exchange) sinceBefore(params oas.ReposListForAuthenticatedUserParams) (bool, error) {
	if params.Since.Value == "" && params.Before.Value == "" {
		return false, nil
	}
	if params.Affiliation.Set || params.Type.Set {
		return false, x.notImplemented("since or before with affiliation or type")
	}
	return true, nil
}

// repositories builds a list of repositories as repository.
func (s *service) repositories(ctx context.Context, x *exchange, v auth.Viewer, repos []orgproj.Repo) ([]oas.Repository, error) {
	objs := make([]*obj, len(repos))
	for i, r := range repos {
		o, err := s.repoObj(ctx, x, v, r)
		if err != nil {
			return nil, err
		}
		objs[i] = o
	}
	return decodeAll[oas.Repository](objs)
}

// AppsListReposAccessibleToInstallation is GET /installation/repositories,
// for an App's installation token (observed 2026-11-29: 403 with GitHub's
// message for a user's token, 401 for none). The body shape, and
// repository_selection in it, are from the spec: no installation token was
// available to observe them.
func (s *service) AppsListReposAccessibleToInstallation(ctx context.Context, params oas.AppsListReposAccessibleToInstallationParams) (oas.AppsListReposAccessibleToInstallationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireAuth(v, x.op.docs); err != nil {
		return nil, err
	}
	kind, err := s.reader.ViewerKind(ctx, v)
	if err != nil {
		return nil, fmt.Errorf("viewer: %w", err)
	}
	if kind != orgproj.KindBot {
		return nil, x.fail(http.StatusForbidden, "You must authenticate with an installation access token in order to list repositories for an installation.")
	}
	p, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	page, selection, err := s.reader.InstallationRepos(ctx, v, x.cred.Installation, p.args())
	if err != nil {
		return nil, fmt.Errorf("installation: %w", err)
	}
	repos := make([]*obj, len(page.Items))
	for i, r := range page.Items {
		if repos[i], err = s.repoObj(ctx, x, v, r); err != nil {
			return nil, err
		}
		// Unlike an organisation's list, the installation's has each
		// repository's custom properties (captured: org-apps 009).
		repos[i].set("custom_properties", customProperties(r))
	}
	body := newObj().set("total_count", page.Total).set("repository_selection", selection).set("repositories", repos)
	var out oas.AppsListReposAccessibleToInstallationOK
	if err := decodeInto(body, &out); err != nil {
		return nil, err
	}
	return &oas.AppsListReposAccessibleToInstallationOKHeaders{Link: optLink(x.link("/installation/repositories", p, page.Total)), Response: out}, nil
}
