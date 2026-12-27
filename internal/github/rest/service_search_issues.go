package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/search"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// Issue and label search (card 098): GET /search/issues and GET
// /search/labels. Captured in issues-rest, both versions (340 to 344, 666 to
// 670): the issue search of one repository's issues, of a repository's open
// issues with a label sorted by comments, and without q (a 422, code
// missing, repo in X-Accepted-OAuth-Scopes); the label search of a
// repository with q and per_page (a Link with next and last), and without
// repository_id (a 422 with no errors list). Every score was 1.0, the body
// no-cache with no ETag, the budget search's, and the issue search's body
// ends with search_type "lexical", in both versions. Everything else (the
// qualifiers, the sorts, the cap, who finds what) is the other searches'
// rule or GitHub's docs', believed (internal/github/search).
//
// Which issues GitHub found is not the twin's: both searches left out the
// issues of the lab's admin (and charlie's), as the issue lists did
// (causeListHidden in internal/fidelity).

const (
	// searchLabelsDocs is the documentation_url of the label search's 422
	// (captured: no repository_id).
	searchLabelsDocs = "https://docs.github.com/rest/search/search#search-labels"
	// searchTypeLexical is search_type: the only search the twin does.
	searchTypeLexical = "lexical"
)

// searchIssueUnsupported names the issue search's parameters the twin
// doesn't implement, if the request sent one: advanced_search, and a
// search_type but lexical (semantic and hybrid search need embeddings).
func searchIssueUnsupported(params oas.SearchIssuesAndPullRequestsParams) string {
	switch {
	case params.AdvancedSearch.Set:
		return "advanced_search"
	case params.SearchType.Set && params.SearchType.Value != searchTypeLexical:
		return "search_type=" + params.SearchType.Value
	}
	return ""
}

// SearchIssuesAndPullRequests is GET /search/issues: the issues and pull
// requests the viewer can read that match q, each as the repository's issue
// list shows it (less closed_by) with its score. A repository the viewer
// can't read is never searched, and a repo:, org: or user: scope that isn't
// there or can't be seen is the 422 of the other searches.
func (s *service) SearchIssuesAndPullRequests(ctx context.Context, params oas.SearchIssuesAndPullRequestsParams) (oas.SearchIssuesAndPullRequestsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	q, err := search.ParseIssues(params.Q.Value, v)
	if err != nil {
		return nil, x.queryError(err)
	}
	if err := q.CheckPermissions(ctx); err != nil {
		if errors.Is(err, auth.ErrIntegration) {
			return nil, x.fail(http.StatusForbidden, msgIntegration)
		}
		return nil, x.queryError(err)
	}
	if what := searchIssueUnsupported(params); what != "" {
		return nil, x.notImplemented(what)
	}
	if err := s.searchable(ctx, x, v, q.Scopes); err != nil {
		return nil, err
	}
	p, err := x.searchWindow(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if err := x.refuseMedia(); err != nil {
		return nil, err
	}
	q.Facets = true
	found, err := q.Find(ctx, s.pulls, v)
	switch {
	case errors.Is(err, prproj.ErrRollupState):
		return nil, x.notImplemented("status: qualifier with " + err.Error())
	case err != nil:
		return nil, x.queryError(err)
	}
	sort, order := params.Sort.Value, params.Order.Value
	if sort == "" {
		sort, order = q.Sort() // a sort: qualifier in q (believed: as GraphQL's)
	}
	if err := search.SortIssues(found, sort, order); err != nil {
		return nil, x.queryError(err)
	}
	page := searchPage(found, p)
	items := make([]*obj, len(page))
	for i, d := range page {
		o, err := s.issueObj(ctx, x, v, d.Issue)
		if err != nil {
			return nil, err
		}
		o.without("closed_by")
		items[i] = o.set("score", scoreOne)
	}
	return nil, x.searchResult("/search/issues", p, len(found), items, &oas.SearchIssuesAndPullRequestsOK{},
		[2]any{"search_type", searchTypeLexical})
}

// SearchLabels is GET /search/labels: the labels of the repository with the
// database ID repository_id, which the viewer must be able to read, whose
// name or description has the keywords. A missing or malformed
// repository_id is the captured 422 with no errors list (believed for one
// that isn't a number), and a repository the viewer can't read a 404 (the
// operation lists it; no capture shows it).
func (s *service) SearchLabels(ctx context.Context, params oas.SearchLabelsParams) (oas.SearchLabelsRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	repoID, err := strconv.ParseInt(params.RepositoryID.Value, 10, 64)
	if err != nil || repoID <= 0 {
		return nil, x.failDocs(http.StatusUnprocessableEntity, msgValidationFailed, searchLabelsDocs)
	}
	q, err := search.ParseLabels(params.Q.Value)
	if err != nil {
		return nil, x.queryError(err)
	}
	p, err := x.searchWindow(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	if err := x.refuseMedia(); err != nil {
		return nil, err
	}
	all, err := s.pulls.SearchableLabels(ctx, v, repoID)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notFound()
	}
	if err != nil {
		return nil, fmt.Errorf("search labels: %w", err)
	}
	var found []prproj.Label
	for _, l := range all {
		if q.Match(l) {
			found = append(found, l)
		}
	}
	if err := search.SortLabels(found, params.Sort.Value, params.Order.Value); err != nil {
		return nil, x.queryError(err)
	}
	page := searchPage(found, p)
	items := make([]*obj, len(page))
	for i, l := range page {
		items[i] = x.labelObj(l).set("score", scoreOne)
	}
	return nil, x.searchResult("/search/labels", p, len(found), items, &oas.SearchLabelsOK{})
}
