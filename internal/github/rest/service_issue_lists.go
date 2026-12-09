package rest

import (
	"context"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue lists across repositories (card 093, docs/domain-issues.md#lists):
// GET /issues, /user/issues and /orgs/{org}/issues, as issues-rest recorded
// them (2026-12-03, both versions):
//
//   - filter is assigned (the default), created, mentioned (ever: an edit
//     that took the mention out kept the issue listed, 331 and 657),
//     repos or all (GitHub's docs: the same, every issue the viewer can
//     see); subscribed isn't implemented: the twin models no subscriptions
//     (card 101), and the one list of them recorded, GraphQL's
//     viewerSubscribed as admin (issues-graphql 134), was empty though
//     admin was subscribed to an issue (142), which no rule explains yet;
//     anything else is a 422 with
//     field filter and the docs URL https://docs.github.com/v3/issues/
//     (333, 659);
//   - state, labels, sort, direction, since and per_page as on the
//     repository's list (believed: the captures send state, labels, sort
//     and per_page); pages are numbered, with next and last (and prev and
//     first past the first page), not the repository list's cursors
//     (328, 336, 654, 662);
//   - each item is the repository list's, with the repository it belongs
//     to and no closed_by (captured);
//   - the repositories are those the viewer has a permission on, not every
//     public one (prproj.IssueScope): GET /issues and /orgs/{org}/issues
//     every one of them (bravo's listed sandbox-a's pull requests, 337),
//     /user/issues those it owns or is a collaborator on (the owner of the
//     test org listed none of its issues, 334);
//   - /orgs/{org}/issues is a 404 to a non-member (captured: charlie, 338;
//     believed for an outside collaborator), with the organisation's
//     repositories only.
//
// Believed: an App's installation token gets the integration 403 for all
// three, as for the authenticated user's other lists (service.go's user):
// a bot is assigned, mentioned and subscribed to nothing the twin models.
// collab, orgs, owned and pulls (GET /issues; undocumented) aren't
// implemented.

const issuesFilterDocs = "https://docs.github.com/v3/issues/"

// issueFilter reads filter into the query: who the issues must be assigned
// to, created by, mention or subscribe.
func (x *exchange) issueFilter(filter string, v auth.Viewer, q *prproj.PullQuery) error {
	login := string(v)
	switch filter {
	case "", "assigned":
		q.Assignee = login
	case "created":
		q.Creator = login
	case "mentioned":
		q.EverMentioned = login
	case "subscribed":
		return x.notImplemented("filter=subscribed (the twin models no subscriptions: card 101)")
	case "repos", wordAll:
	default:
		return x.invalidParam("Issue", "filter", filter, issuesFilterDocs)
	}
	return nil
}

// issuesAcross answers a list across repositories: the viewer as a user,
// the query read from the parameters, the page, and each issue with its
// repository. path is the Link's.
func (s *service) issuesAcross(ctx context.Context, x *exchange, v auth.Viewer, scope prproj.IssueScope, filter string,
	params issueListParams, perPage, page oas.OptString, path func() (string, error),
) ([]oas.Issue, string, error) {
	q, err := x.issueListQuery(params, issuesFilterDocs)
	if err != nil {
		return nil, "", err
	}
	if err := x.issueFilter(filter, v, &q); err != nil {
		return nil, "", err
	}
	q.Type = params.typ
	pg, err := x.paginate(perPage.Value, page.Value)
	if err != nil {
		return nil, "", err
	}
	q.Page = pg.args()
	got, err := s.pulls.IssuesAcross(ctx, v, scope, q)
	if err != nil {
		return nil, "", fmt.Errorf("issues: %w", err)
	}
	objs := make([]*obj, len(got.Items))
	for i, is := range got.Items {
		o, err := s.issueObj(ctx, x, v, is)
		if err != nil {
			return nil, "", err
		}
		repo, err := s.repoObj(ctx, x, v, is.Repository)
		if err != nil {
			return nil, "", err
		}
		objs[i] = o.without("closed_by").set("repository", repo)
	}
	items, err := decodeAll[oas.Issue](objs)
	if err != nil {
		return nil, "", err
	}
	p, err := path()
	if err != nil {
		return nil, "", err
	}
	return items, x.link(p, pg, got.Total), nil
}

// IssuesList is GET /issues: the issues of every repository the viewer has
// a permission on.
func (s *service) IssuesList(ctx context.Context, params oas.IssuesListParams) (oas.IssuesListRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, x.op.docs); err != nil {
		return nil, err
	}
	for name, set := range map[string]bool{"collab": params.Collab.Set, "orgs": params.Orgs.Set, "owned": params.Owned.Set, "pulls": params.Pulls.Set} {
		if set {
			return nil, x.notImplemented(name)
		}
	}
	items, link, err := s.issuesAcross(ctx, x, v, prproj.IssueScope{}, params.Filter.Value,
		issueListParams{state: params.State, sort: params.Sort, direction: params.Direction, since: params.Since, labels: params.Labels, sinceDocs: x.op.docs},
		params.PerPage, params.Page, func() (string, error) { return "/issues", nil })
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListOKHeaders{Link: optLink(link), Response: items}, nil
}

// IssuesListForAuthenticatedUser is GET /user/issues: the issues of the
// repositories the viewer owns or is a collaborator on.
func (s *service) IssuesListForAuthenticatedUser(ctx context.Context, params oas.IssuesListForAuthenticatedUserParams) (oas.IssuesListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if _, err := s.user(ctx, x, v, x.op.docs); err != nil {
		return nil, err
	}
	items, link, err := s.issuesAcross(ctx, x, v, prproj.IssueScope{OwnedOrCollaborator: true}, params.Filter.Value,
		issueListParams{state: params.State, sort: params.Sort, direction: params.Direction, since: params.Since, labels: params.Labels, sinceDocs: x.op.docs},
		params.PerPage, params.Page, func() (string, error) { return "/user/issues", nil })
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListForAuthenticatedUserOKHeaders{Link: optLink(link), Response: items}, nil
}

// IssuesListForOrg is GET /orgs/{org}/issues: the issues of the
// organisation's repositories the viewer has a permission on, for a member;
// a 404 to anyone else. The Link is by the organisation's ID (captured).
// type filters by an issue type's name, none or * (believed, as on the
// repository's list).
func (s *service) IssuesListForOrg(ctx context.Context, params oas.IssuesListForOrgParams) (oas.IssuesListForOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	a, err := s.user(ctx, x, v, x.op.docs)
	if err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	m, err := s.reader.OwnMembership(ctx, a, o.Login)
	if errors.Is(err, orgproj.ErrNotFound) || (err == nil && m.State != orgproj.StateActive) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("membership: %w", err)
	}
	q := issueListParams{state: params.State, sort: params.Sort, direction: params.Direction, since: params.Since, labels: params.Labels, sinceDocs: x.op.docs}
	scope := prproj.IssueScope{OrgID: o.ID}
	q.typ = params.Type.Value
	items, link, err := s.issuesAcross(ctx, x, v, scope, params.Filter.Value, q, params.PerPage, params.Page,
		func() (string, error) { return fmt.Sprintf("/organizations/%d/issues", o.ID), nil })
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListForOrgOKHeaders{Link: optLink(link), Response: items}, nil
}
