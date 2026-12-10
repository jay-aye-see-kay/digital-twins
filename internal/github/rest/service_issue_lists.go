package rest

import (
	"context"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// The issue lists across repositories (card 093): GET /issues, GET
// /user/issues and GET /orgs/{org}/issues, each the viewer's issues by
// filter, with the repository every item carries. Recorded in both versions
// (issues-rest 327 to 338 and 653 to 664): the three filters assigned,
// created and mentioned, filter=all, a bad filter's 422, the viewers' own
// pages and Link headers, a non-member's 404 on the organisation's.
// docs/rest-pull-requests.md#issues says what of it is believed.

// issuesFilterDocs is the documentation_url of a bad filter (captured).
const issuesFilterDocs = "https://docs.github.com/v3/issues/"

// The filter parameter's values.
const (
	filterAssigned   = "assigned"
	filterCreated    = "created"
	filterMentioned  = "mentioned"
	filterSubscribed = "subscribed"
	filterRepos      = "repos"
)

// crossIssueParams are the parameters of the three lists, as text.
type crossIssueParams struct {
	filter, state, labels, sort, direction, since, typ, perPage, page string
	// unsupported names the parameters the request sent that the operation
	// takes and the twin doesn't implement.
	unsupported []string
}

// issueFilterQuery is the query the viewer's filter asks for: issues
// assigned to, created by or mentioning them (the first, by default), or all
// that they can read.
func (x *exchange) issueFilterQuery(filter string, p crossIssueParams, viewer auth.Viewer) (prproj.PullQuery, error) {
	q, err := x.issueListQuery(issueListParams{
		state: p.state, labels: p.labels, sort: p.sort, direction: p.direction, since: p.since,
		stateDocs: issuesFilterDocs, sinceDocs: x.op.docs,
	})
	if err != nil {
		return q, err
	}
	switch filter {
	case "", filterAssigned:
		q.Assignee = string(viewer)
	case filterCreated:
		q.Creator = string(viewer)
	case filterMentioned:
		q.Mentioned = string(viewer)
	case wordAll, filterRepos:
	case filterSubscribed:
		// The twin models thread subscriptions (card 101), but the one
		// capture of the filter (issues-graphql 134) lists none for admin,
		// who is subscribed to six of the repository's issues by every rule
		// (its own read of #1 says SUBSCRIBED, 142), and no root cause
		// explains it, so the filter isn't served on a guess.
		return q, x.notImplemented("filter=subscribed (the one capture contradicts the thread subscriptions the twin models: docs/domain-issues.md#what-the-viewer-can-do)")
	default:
		return q, x.invalidParam("Issue", "filter", filter, issuesFilterDocs)
	}
	q.Type = p.typ
	return q, nil
}

// crossIssues answers one of the three lists: the page of issues the query
// selects in the scope, each with its repository, and the Link header for
// path.
func (s *service) crossIssues(ctx context.Context, x *exchange, v auth.Viewer, scope prproj.IssueScope, p crossIssueParams, path string) ([]oas.Issue, string, error) {
	if len(p.unsupported) > 0 {
		return nil, "", x.notImplemented(strings.Join(p.unsupported, ", "))
	}
	q, err := x.issueFilterQuery(p.filter, p, v)
	if err != nil {
		return nil, "", err
	}
	pg, err := x.paginate(p.perPage, p.page)
	if err != nil {
		return nil, "", err
	}
	q.Page = pg.args()
	page, err := s.pulls.IssuesIn(ctx, v, scope, q)
	if err != nil {
		return nil, "", fmt.Errorf("issues: %w", err)
	}
	repos := map[int64]*obj{}
	objs := make([]*obj, len(page.Items))
	for i, is := range page.Items {
		o, err := s.issueObj(ctx, x, v, is)
		if err != nil {
			return nil, "", err
		}
		r, ok := repos[is.RepoID]
		if !ok {
			if r, err = s.repoObj(ctx, x, v, is.Repository); err != nil {
				return nil, "", err
			}
			repos[is.RepoID] = r
		}
		objs[i] = o.set("repository", r)
	}
	items, err := decodeAll[oas.Issue](objs)
	if err != nil {
		return nil, "", err
	}
	return items, x.link(path, pg, page.Total), nil
}

// requireIssueUser is what the viewer's own lists need: a user, with a
// classic token or a user's. An anonymous caller is 401. An installation
// token is not implemented: GitHub's page gives these two operations to
// user-to-server tokens only, and no capture has one call them.
func (x *exchange) requireIssueUser(v auth.Viewer) error {
	if err := x.requireAuth(v, genericDocs); err != nil {
		return err
	}
	if auth.IsBot(v) {
		return x.notImplemented("an App's call of the issue lists across repositories")
	}
	return nil
}

// crossUnsupported lists the parameters of GET /issues that the twin doesn't
// implement (no capture sent one): collab, orgs, owned and pulls.
func crossUnsupported(params oas.IssuesListParams) []string {
	var out []string
	for _, p := range []struct {
		name string
		set  bool
	}{{"collab", params.Collab.Set}, {"orgs", params.Orgs.Set}, {"owned", params.Owned.Set}, {"pulls", params.Pulls.Set}} {
		if p.set {
			out = append(out, p.name)
		}
	}
	return out
}

// IssuesList is GET /issues: issues in the repositories the viewer owns,
// belongs to through an organisation or has a direct grant on, pull requests
// among them (captured: filter=all listed the same set as the organisation's
// list). filter is assigned by default.
func (s *service) IssuesList(ctx context.Context, params oas.IssuesListParams) (oas.IssuesListRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireIssueUser(v); err != nil {
		return nil, err
	}
	items, link, err := s.crossIssues(ctx, x, v, prproj.IssueScope{Related: true}, crossIssueParams{
		filter: params.Filter.Value, state: params.State.Value, labels: params.Labels.Value, sort: params.Sort.Value,
		direction: params.Direction.Value, since: params.Since.Value, perPage: params.PerPage.Value, page: params.Page.Value,
		unsupported: crossUnsupported(params),
	}, "/issues")
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListOKHeaders{Link: optLink(link), Response: items}, nil
}

// IssuesListForAuthenticatedUser is GET /user/issues: the same as GET
// /issues, for the repositories the viewer owns or has a direct grant on, not
// those they reach as a member of an organisation. Believed, from GitHub's
// "owned and member repositories": the captures list nothing for admin and
// charlie in both versions, though admin was assigned an issue in the
// organisation's repository (334, 335, 660, 661).
func (s *service) IssuesListForAuthenticatedUser(ctx context.Context, params oas.IssuesListForAuthenticatedUserParams) (oas.IssuesListForAuthenticatedUserRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireIssueUser(v); err != nil {
		return nil, err
	}
	items, link, err := s.crossIssues(ctx, x, v, prproj.IssueScope{Direct: true}, crossIssueParams{
		filter: params.Filter.Value, state: params.State.Value, labels: params.Labels.Value, sort: params.Sort.Value,
		direction: params.Direction.Value, since: params.Since.Value, perPage: params.PerPage.Value, page: params.Page.Value,
	}, "/user/issues")
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListForAuthenticatedUserOKHeaders{Link: optLink(link), Response: items}, nil
}

// IssuesListForOrg is GET /orgs/{org}/issues: the organisation's issues the
// viewer can read, to its members; anyone else, a pending invitee included,
// gets 404 (captured: charlie, both versions). A type filters by issue type.
func (s *service) IssuesListForOrg(ctx context.Context, params oas.IssuesListForOrgParams) (oas.IssuesListForOrgRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := x.requireIssueUser(v); err != nil {
		return nil, err
	}
	o, err := s.org(ctx, x, v, params.Org)
	if err != nil {
		return nil, err
	}
	if !o.ViewerIsMember {
		return nil, x.notFound()
	}
	items, link, err := s.crossIssues(ctx, x, v, prproj.IssueScope{Owner: o.Login}, crossIssueParams{
		filter: params.Filter.Value, state: params.State.Value, labels: params.Labels.Value, sort: params.Sort.Value,
		direction: params.Direction.Value, since: params.Since.Value, typ: params.Type.Value,
		perPage: params.PerPage.Value, page: params.Page.Value,
	}, orgPath(o, "/issues"))
	if err != nil {
		return nil, err
	}
	return &oas.IssuesListForOrgOKHeaders{Link: optLink(link), Response: items}, nil
}
