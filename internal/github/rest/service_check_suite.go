package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

// ChecksGetSuite reads a repository-scoped suite ID.
func (s *service) ChecksGetSuite(ctx context.Context, params oas.ChecksGetSuiteParams) (*oas.CheckSuite, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	suite, err := s.pulls.CheckSuite(ctx, v, r.ID, int64(params.CheckSuiteID))
	if err != nil {
		return nil, checkReadError(x, err)
	}
	c, err := s.pulls.Commit(ctx, v, r.ID, suite.HeadSHA)
	if err != nil {
		return nil, fmt.Errorf("check suite head commit: %w", err)
	}
	return s.checkSuiteResponse(ctx, x, v, r, c, suite)
}

// ChecksListSuitesForRef resolves a SHA, branch or tag by the same rules as
// check runs. Filtering and order come from the projection; the total is
// after filtering, before pagination.
func (s *service) ChecksListSuitesForRef(ctx context.Context, params oas.ChecksListSuitesForRefParams) (*oas.ChecksListSuitesForRefOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	g, err := s.gitObjects(ctx, x, v, r.FullName())
	if err != nil {
		return nil, err
	}
	c, ok := g.Commit(params.Ref)
	if !ok {
		return nil, x.fail(http.StatusUnprocessableEntity, msgNoCommitFound+params.Ref)
	}
	_, appID, err := x.checkListFilter(params.CheckName, oas.OptString{}, oas.OptString{}, params.AppID)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	filter := prproj.CheckSuiteFilter{CheckName: params.CheckName.Value, AppID: appID}
	suites, err := s.pulls.CheckSuitesForRef(ctx, v, r.ID, c.SHA, filter)
	if err != nil {
		return nil, checkReadError(x, err)
	}
	page := checkPage(suites, pg)
	items := make([]oas.CheckSuite, 0, len(page))
	var commit prproj.Commit
	if len(page) > 0 {
		commit, err = s.pulls.Commit(ctx, v, r.ID, c.SHA)
		if err != nil {
			return nil, fmt.Errorf("check suite head commit: %w", err)
		}
	}
	for _, suite := range page {
		item, err := s.checkSuiteResponse(ctx, x, v, r, commit, suite)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	path := fmt.Sprintf("/repositories/%d/commits/%s/check-suites", r.ID, url.PathEscape(params.Ref))
	return &oas.ChecksListSuitesForRefOKHeaders{Link: optLink(x.link(path, pg, len(suites))), Response: oas.ChecksListSuitesForRefOK{
		TotalCount: len(suites), CheckSuites: items,
	}}, nil
}
