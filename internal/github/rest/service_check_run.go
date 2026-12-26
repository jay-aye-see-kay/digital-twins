package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
)

const (
	msgCheckAppRequired = "You must authenticate via a GitHub App."
	resourceCheckRun    = "CheckRun"
)

// A check run's repository is visible under the normal repo rules, and
// classic OAuth tokens need repo for private reads (operation descriptions).
func (s *service) checkReadRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if r.Private() {
		return r, x.requireScope(x.notFound, scopeRepo)
	}
	return r, nil
}

func (s *service) checkWriteRepo(ctx context.Context, x *exchange, v auth.Viewer, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, v); err != nil {
		return orgproj.Repo{}, err
	}
	if x.cred.Installation == nil {
		return orgproj.Repo{}, x.fail(http.StatusForbidden, msgCheckAppRequired)
	}
	r, err := s.repo(ctx, x, v, owner, name)
	if err != nil {
		return r, err
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

// checkListFilter validates the documented filters. The general REST query
// decoder leaves values as sent, including presence of an empty parameter.
// A malformed filter is explicitly unsupported until it is captured, not
// silently treated as a different list.
func (x *exchange) checkListFilter(name, status, filter, app oas.OptString) (all bool, appID int64, err error) {
	if name.Set && name.Value == "" {
		return false, 0, x.notImplemented("empty checks check_name filter")
	}
	switch filter.Or("latest") {
	case wordAll:
		all = true
	case "latest":
	default:
		return false, 0, x.notImplemented("checks filter " + filter.Value)
	}
	if status.Set {
		switch status.Value {
		case "queued", "in_progress", "completed":
		default:
			return false, 0, x.notImplemented("checks status filter " + status.Value)
		}
	}
	if app.Set {
		var ok bool
		appID, ok = wholeNumber(app.Value)
		if !ok || appID == 0 {
			return false, 0, x.notImplemented("checks app_id filter " + app.Value)
		}
	}
	return all, appID, nil
}

// ChecksGet reads a run by its repository-scoped ID.
func (s *service) ChecksGet(ctx context.Context, params oas.ChecksGetParams) (*oas.CheckRun, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	run, err := s.checkRun(ctx, x, v, r, params.CheckRunID)
	if err != nil {
		return nil, err
	}
	return s.checkRunResponse(ctx, x, v, r, run)
}

// ChecksListForRef resolves a SHA, branch or tag as other commit reads do.
func (s *service) ChecksListForRef(ctx context.Context, params oas.ChecksListForRefParams) (*oas.ChecksListForRefOKHeaders, error) {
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
	all, appID, err := x.checkListFilter(params.CheckName, params.Status, params.Filter, params.AppID)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	filter := prproj.CheckRunFilter{Name: params.CheckName.Value, Status: prdomain.CheckStatus(params.Status.Value), AppID: appID, All: all}
	runs, err := s.pulls.CheckRunsForRef(ctx, v, r.ID, c.SHA, filter)
	if err != nil {
		return nil, checkReadError(x, err)
	}
	items, err := s.checkRunPage(ctx, x, v, r, runs, pg)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/commits/%s/check-runs", r.ID, url.PathEscape(params.Ref))
	return &oas.ChecksListForRefOKHeaders{Link: optLink(x.link(path, pg, len(runs))), Response: oas.ChecksListForRefOK{
		TotalCount: len(runs), CheckRuns: items,
	}}, nil
}

// ChecksListForSuite lists the runs of a single suite in the repository.
func (s *service) ChecksListForSuite(ctx context.Context, params oas.ChecksListForSuiteParams) (*oas.ChecksListForSuiteOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	all, _, err := x.checkListFilter(params.CheckName, params.Status, params.Filter, oas.OptString{})
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	filter := prproj.CheckRunFilter{Name: params.CheckName.Value, Status: prdomain.CheckStatus(params.Status.Value), All: all}
	runs, err := s.pulls.CheckRunsForSuite(ctx, v, r.ID, int64(params.CheckSuiteID), filter)
	if err != nil {
		return nil, checkReadError(x, err)
	}
	items, err := s.checkRunPage(ctx, x, v, r, runs, pg)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/check-suites/%d/check-runs", r.ID, params.CheckSuiteID)
	return &oas.ChecksListForSuiteOKHeaders{Link: optLink(x.link(path, pg, len(runs))), Response: oas.ChecksListForSuiteOK{
		TotalCount: len(runs), CheckRuns: items,
	}}, nil
}

func (s *service) checkRun(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, id int64) (prproj.CheckRun, error) {
	run, err := s.pulls.CheckRun(ctx, v, r.ID, id)
	if err != nil {
		return run, checkReadError(x, err)
	}
	return run, nil
}

func checkReadError(x *exchange, err error) error {
	if errors.Is(err, prproj.ErrNotFound) {
		return x.notFound()
	}
	return fmt.Errorf("check runs: %w", err)
}

func (s *service) checkRunPage(ctx context.Context, x *exchange, v auth.Viewer, r orgproj.Repo, runs []prproj.CheckRun, pg pagination) ([]oas.CheckRun, error) {
	page := checkPage(runs, pg)
	items := make([]oas.CheckRun, 0, len(page))
	for _, run := range page {
		item, err := s.checkRunResponse(ctx, x, v, r, run)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}
	return items, nil
}

func checkPage[T any](items []T, pg pagination) []T {
	p := pg.args()
	start := min(p.Offset, len(items))
	return items[start : start+min(p.Size, len(items)-start)]
}

// ChecksListAnnotations reads the run's accumulated annotations in order.
func (s *service) ChecksListAnnotations(ctx context.Context, params oas.ChecksListAnnotationsParams) (*oas.ChecksListAnnotationsOKHeaders, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.checkReadRepo(ctx, x, v, params.Owner, params.Repo)
	if err != nil {
		return nil, err
	}
	run, err := s.checkRun(ctx, x, v, r, params.CheckRunID)
	if err != nil {
		return nil, err
	}
	pg, err := x.paginate(params.PerPage.Value, params.Page.Value)
	if err != nil {
		return nil, err
	}
	all, err := s.pulls.CheckRunAnnotations(ctx, v, r.ID, run.ID)
	if err != nil {
		return nil, checkReadError(x, err)
	}
	items, err := s.checkAnnotations(ctx, x, v, r, run.HeadSHA, checkPage(all, pg))
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repositories/%d/check-runs/%d/annotations", r.ID, run.ID)
	return &oas.ChecksListAnnotationsOKHeaders{Link: optLink(x.link(path, pg, len(all))), Response: items}, nil
}
