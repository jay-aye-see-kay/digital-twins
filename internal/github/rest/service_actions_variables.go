package rest

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Configuration variables of GitHub Actions (card 379, docs/actions-config.md#variables):
// a repository's and an organisation's, over REST in both versions. GraphQL has none.

const (
	// msgVariableExists is the 409 for a name that is taken. gh's `variable set` reads the
	// status to update in place of creating (pkg/cmd/variable/set/http.go, cli/cli
	// v2.106.0); the words are remembered.
	msgVariableExists = "Already exists - Variable already exists"
	// msgVariableName is the 422 for a name that the naming conventions don't allow
	// (documented, the conventions; the status is believed and the words remembered).
	msgVariableName = "Variable name can only contain alphanumeric characters ([a-z], [A-Z], [0-9]) or underscores (_). Spaces are not allowed. Must start with a letter ([a-z], [A-Z]) or underscores (_)."
	// msgVariablePrefix is the same for one that starts with GITHUB_.
	msgVariablePrefix = "Variable names must not start with GITHUB_."
)

// variableName answers a name that the conventions don't allow, before the domain sees it.
func (x *exchange) variableName(name string) error {
	return x.actionsName(name, msgVariableName, msgVariablePrefix)
}

func (x *exchange) actionsName(name, msgName, msgPrefix string) error {
	switch {
	case orgdomain.CheckActionsName(name) == nil:
		return nil
	case orgdomain.ReservedActionsName(name):
		return x.fail(http.StatusUnprocessableEntity, msgPrefix)
	}
	return x.fail(http.StatusUnprocessableEntity, msgName)
}

func (x *exchange) variableRefusals(forbidden func() error) refusals {
	return x.actionsRefusals("variable", forbidden, func() error { return x.fail(http.StatusConflict, msgVariableExists) })
}

func variableObj(e orgproj.ActionsEntry) *obj {
	return newObj().set("name", e.Name).set("value", e.Value).set("created_at", timestamp(e.CreatedAt)).set("updated_at", timestamp(e.UpdatedAt))
}

// orgVariableObj is an organisation's: with its visibility, and where its selected
// repositories are if that is "selected" (believed: the description's example has the
// address for such a one alone).
func (x *exchange) orgVariableObj(o orgproj.Org, e orgproj.ActionsEntry) *obj {
	return variableObj(e).set("visibility", e.Visibility).
		setIf(e.Visibility == orgdomain.ActionsVisibilitySelected, "selected_repositories_url", x.orgAPI(o.Actor)+"/actions/variables/"+e.Name+"/repositories")
}

// ActionsListRepoVariables is GET /repos/{owner}/{repo}/actions/variables.
func (s *service) ActionsListRepoVariables(ctx context.Context, p oas.ActionsListRepoVariablesParams) (*oas.ActionsListRepoVariablesOKHeaders, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.RepoActionsValues(ctx, orgproj.ActionsVariables, r.ID)
	if err != nil {
		return nil, fmt.Errorf("variables: %w", err)
	}
	list, link, err := repoVariables(x, all, p.PerPage, p.Page, fmt.Sprintf("/repositories/%d/actions/variables", r.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListRepoVariablesOKHeaders{Link: link, Response: oas.ActionsListRepoVariablesOK{TotalCount: len(all), Variables: list}}, nil
}

func repoVariables(x *exchange, all []orgproj.ActionsEntry, perPage, pageNo oas.OptString, path string) ([]oas.ActionsVariable, oas.OptString, error) {
	page, link, err := actionsPage(x, all, perPage, pageNo, actionsPerPage, actionsMaxPerPage, path)
	if err != nil {
		return nil, link, err
	}
	objs := make([]*obj, len(page))
	for i, e := range page {
		objs[i] = variableObj(e)
	}
	list, err := decodeAll[oas.ActionsVariable](objs)
	return list, link, err
}

// ActionsListRepoOrganizationVariables is GET
// /repos/{owner}/{repo}/actions/organization-variables: "all organization variables
// shared with a repository", which are the organisation's that it may read. They are a
// repository's variables in form, without a visibility (documented: the description).
func (s *service) ActionsListRepoOrganizationVariables(ctx context.Context, p oas.ActionsListRepoOrganizationVariablesParams) (*oas.ActionsListRepoOrganizationVariablesOKHeaders, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	all, err := s.reader.OrgActionsValuesFor(ctx, orgproj.ActionsVariables, r.ID)
	if err != nil {
		return nil, fmt.Errorf("variables: %w", err)
	}
	list, link, err := repoVariables(x, all, p.PerPage, p.Page, fmt.Sprintf("/repositories/%d/actions/organization-variables", r.ID))
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListRepoOrganizationVariablesOKHeaders{Link: link, Response: oas.ActionsListRepoOrganizationVariablesOK{TotalCount: len(all), Variables: list}}, nil
}

// ActionsGetRepoVariable is GET /repos/{owner}/{repo}/actions/variables/{name}.
func (s *service) ActionsGetRepoVariable(ctx context.Context, p oas.ActionsGetRepoVariableParams) (*oas.ActionsVariable, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsRepo(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	e, err := s.repoVariable(ctx, x, r, p.Name)
	if err != nil {
		return nil, err
	}
	return represented[oas.ActionsVariable](variableObj(e), nil)
}

func (s *service) repoVariable(ctx context.Context, x *exchange, r orgproj.Repo, name string) (orgproj.ActionsEntry, error) {
	e, err := s.reader.RepoActionsValue(ctx, orgproj.ActionsVariables, r.ID, name)
	return actionsValueOf(x, e, err)
}

// ActionsCreateRepoVariable is POST /repos/{owner}/{repo}/actions/variables: 201, or 409
// for a name that is taken.
func (s *service) ActionsCreateRepoVariable(ctx context.Context, req *oas.ActionsCreateRepoVariableReq, p oas.ActionsCreateRepoVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsRepo(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return err
	}
	if err := x.variableName(req.Name); err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsVariableCreated{Repo: r.FullName(), Name: req.Name, Value: req.Value}, x.variableRefusals(x.needRepoAdmin))
}

// ActionsUpdateRepoVariable is PATCH /repos/{owner}/{repo}/actions/variables/{name}: 204.
// What the body leaves out stays, and one that changes nothing changes nothing, its
// updated_at neither (believed).
func (s *service) ActionsUpdateRepoVariable(ctx context.Context, req *oas.ActionsUpdateRepoVariableReq, p oas.ActionsUpdateRepoVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsRepo(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return err
	}
	e, err := s.repoVariable(ctx, x, r, p.Name)
	if err != nil {
		return err
	}
	set := orgdomain.ActionsVariableUpdated{Repo: r.FullName(), Name: e.Name}
	if err := x.variableChange(&set, e, req.Name, req.Value); err != nil || set.NewName == nil && set.Value == nil {
		return err
	}
	return s.command(x, v, set, x.variableRefusals(x.needRepoAdmin))
}

// variableChange fills in the new name and value that a body asks for, each only if it
// isn't what the variable has.
func (x *exchange) variableChange(set *orgdomain.ActionsVariableUpdated, e orgproj.ActionsEntry, name, value oas.OptString) error {
	if n, ok := name.Get(); ok && orgdomain.ActionsName(n) != e.Name {
		if err := x.variableName(n); err != nil {
			return err
		}
		set.NewName = &n
	}
	if val, ok := value.Get(); ok && val != e.Value {
		set.Value = &val
	}
	return nil
}

// ActionsDeleteRepoVariable is DELETE /repos/{owner}/{repo}/actions/variables/{name}:
// 204, or 404 for one that isn't there (believed).
func (s *service) ActionsDeleteRepoVariable(ctx context.Context, p oas.ActionsDeleteRepoVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsRepo(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return err
	}
	e, err := s.repoVariable(ctx, x, r, p.Name)
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsVariableDeleted{Repo: r.FullName(), Name: e.Name}, x.variableRefusals(x.needRepoAdmin))
}

// ActionsListOrgVariables is GET /orgs/{org}/actions/variables.
func (s *service) ActionsListOrgVariables(ctx context.Context, p oas.ActionsListOrgVariablesParams) (*oas.ActionsListOrgVariablesOKHeaders, error) {
	x := exchangeFrom(ctx)
	o, err := s.actionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	all, err := s.reader.OrgActionsValues(ctx, orgproj.ActionsVariables, o.ID)
	if err != nil {
		return nil, fmt.Errorf("variables: %w", err)
	}
	page, link, err := actionsPage(x, all, p.PerPage, p.Page, actionsPerPage, actionsMaxPerPage, fmt.Sprintf("/organizations/%d/actions/variables", o.ID))
	if err != nil {
		return nil, err
	}
	objs := make([]*obj, len(page))
	for i, e := range page {
		objs[i] = x.orgVariableObj(o, e)
	}
	list, err := decodeAll[oas.OrganizationActionsVariable](objs)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListOrgVariablesOKHeaders{Link: link, Response: oas.ActionsListOrgVariablesOK{TotalCount: len(all), Variables: list}}, nil
}

func (s *service) orgVariable(ctx context.Context, x *exchange, o orgproj.Org, name string) (orgproj.ActionsEntry, error) {
	e, err := s.reader.OrgActionsValue(ctx, orgproj.ActionsVariables, o.ID, name)
	return actionsValueOf(x, e, err)
}

// readsOrgVariable is an owner's read of one of them.
func (s *service) readsOrgVariable(ctx context.Context, x *exchange, org, name string) (orgproj.Org, orgproj.ActionsEntry, error) {
	o, err := s.actionsOrg(ctx, x, org)
	if err != nil {
		return o, orgproj.ActionsEntry{}, err
	}
	e, err := s.orgVariable(ctx, x, o, name)
	return o, e, err
}

// writesOrgVariable is an owner's write of one of them.
func (s *service) writesOrgVariable(ctx context.Context, x *exchange, org, name string) (orgproj.Org, orgproj.ActionsEntry, error) {
	o, err := s.writesActionsOrg(ctx, x, org)
	if err != nil {
		return o, orgproj.ActionsEntry{}, err
	}
	e, err := s.orgVariable(ctx, x, o, name)
	return o, e, err
}

// ActionsGetOrgVariable is GET /orgs/{org}/actions/variables/{name}.
func (s *service) ActionsGetOrgVariable(ctx context.Context, p oas.ActionsGetOrgVariableParams) (*oas.OrganizationActionsVariable, error) {
	x := exchangeFrom(ctx)
	o, e, err := s.readsOrgVariable(ctx, x, p.Org, p.Name)
	if err != nil {
		return nil, err
	}
	return represented[oas.OrganizationActionsVariable](x.orgVariableObj(o, e), nil)
}

// ActionsCreateOrgVariable is POST /orgs/{org}/actions/variables: 201, or 409 for a name
// that is taken.
func (s *service) ActionsCreateOrgVariable(ctx context.Context, req *oas.ActionsCreateOrgVariableReq, p oas.ActionsCreateOrgVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	if err != nil {
		return err
	}
	if err := x.variableName(req.Name); err != nil {
		return err
	}
	selected, err := s.selectedRepoNames(ctx, x, o, req.SelectedRepositoryIds)
	if err != nil {
		return err
	}
	if selected == nil && req.Visibility == oas.ActionsCreateOrgVariableReqVisibilitySelected {
		selected = []string{} // believed: the description lets them be left out
	}
	return s.command(x, v, orgdomain.ActionsVariableCreated{
		Org: o.Login, Name: req.Name, Value: req.Value, Visibility: string(req.Visibility), SelectedRepositories: selected,
	}, x.variableRefusals(x.notFound))
}

// ActionsUpdateOrgVariable is PATCH /orgs/{org}/actions/variables/{name}: 204.
func (s *service) ActionsUpdateOrgVariable(ctx context.Context, req *oas.ActionsUpdateOrgVariableReq, p oas.ActionsUpdateOrgVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, err := s.writesOrgVariable(ctx, x, p.Org, p.Name)
	if err != nil {
		return err
	}
	set := orgdomain.ActionsVariableUpdated{Org: o.Login, Name: e.Name}
	if err := x.variableChange(&set, e, req.Name, req.Value); err != nil {
		return err
	}
	if vis, ok := req.Visibility.Get(); ok && string(vis) != e.Visibility {
		set.Visibility = new(string(vis))
	}
	if set.SelectedRepositories, err = s.selectedRepoNames(ctx, x, o, req.SelectedRepositoryIds); err != nil {
		return err
	}
	if set.SelectedRepositories != nil && set.Visibility == nil && e.Visibility == orgdomain.ActionsVisibilitySelected {
		if same, err := s.selectsThose(ctx, e, req.SelectedRepositoryIds); err != nil {
			return err
		} else if same {
			set.SelectedRepositories = nil
		}
	}
	if set.NewName == nil && set.Value == nil && set.Visibility == nil && set.SelectedRepositories == nil {
		return nil
	}
	return s.command(x, v, set, x.variableRefusals(x.notFound))
}

// selectsThose says whether the repositories selected are just those with the IDs.
func (s *service) selectsThose(ctx context.Context, e orgproj.ActionsEntry, ids []int) (bool, error) {
	have, err := s.reader.ActionsSelectedRepos(ctx, e.ID)
	if err != nil {
		return false, fmt.Errorf("selected repositories: %w", err)
	}
	want := make([]int64, 0, len(ids))
	for _, id := range ids {
		want = append(want, int64(id))
	}
	slices.Sort(want)
	return slices.Equal(have, slices.Compact(want)), nil
}

// ActionsDeleteOrgVariable is DELETE /orgs/{org}/actions/variables/{name}: 204.
func (s *service) ActionsDeleteOrgVariable(ctx context.Context, p oas.ActionsDeleteOrgVariableParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, err := s.writesOrgVariable(ctx, x, p.Org, p.Name)
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsVariableDeleted{Org: o.Login, Name: e.Name}, x.variableRefusals(x.notFound))
}

// ActionsListSelectedReposForOrgVariable is GET
// /orgs/{org}/actions/variables/{name}/repositories: 409 unless its visibility is
// "selected".
func (s *service) ActionsListSelectedReposForOrgVariable(ctx context.Context, p oas.ActionsListSelectedReposForOrgVariableParams) (oas.ActionsListSelectedReposForOrgVariableRes, error) {
	x := exchangeFrom(ctx)
	o, e, err := s.readsOrgVariable(ctx, x, p.Org, p.Name)
	if err != nil {
		return nil, err
	}
	all, err := s.actionsSelected(ctx, x, e)
	if err != nil {
		return nil, err
	}
	page, link, err := actionsPage(x, all, p.PerPage, p.Page, defaultPerPage, maxPerPage, fmt.Sprintf("/organizations/%d/actions/variables/%s/repositories", o.ID, e.Name))
	if err != nil {
		return nil, err
	}
	x.pageLink = link.Value
	list, err := s.minimalRepos(ctx, x, auth.ViewerFrom(ctx), page)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListSelectedReposForOrgVariableOK{TotalCount: len(all), Repositories: list}, nil
}

// ActionsSetSelectedReposForOrgVariable is PUT of the same: 204, and 409 as above.
func (s *service) ActionsSetSelectedReposForOrgVariable(ctx context.Context, req *oas.ActionsSetSelectedReposForOrgVariableReq, p oas.ActionsSetSelectedReposForOrgVariableParams) (oas.ActionsSetSelectedReposForOrgVariableRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, err := s.writesOrgVariable(ctx, x, p.Org, p.Name)
	if err != nil {
		return nil, err
	}
	if e.Visibility != orgdomain.ActionsVisibilitySelected {
		return nil, x.fail(http.StatusConflict, msgActionsNotSelected)
	}
	ids := req.SelectedRepositoryIds
	if ids == nil {
		ids = []int{}
	}
	names, err := s.selectedRepoNames(ctx, x, o, ids)
	if err != nil {
		return nil, err
	}
	if same, err := s.selectsThose(ctx, e, ids); err != nil {
		return nil, err
	} else if !same {
		if err := s.command(x, v, orgdomain.ActionsVariableUpdated{Org: o.Login, Name: e.Name, SelectedRepositories: names}, x.variableRefusals(x.notFound)); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsSetSelectedReposForOrgVariableNoContent{}, nil
}

// ActionsAddSelectedRepoToOrgVariable is PUT
// /orgs/{org}/actions/variables/{name}/repositories/{repository_id}: 204, also for one
// that is selected already (believed), and 409 as above.
func (s *service) ActionsAddSelectedRepoToOrgVariable(ctx context.Context, p oas.ActionsAddSelectedRepoToOrgVariableParams) (oas.ActionsAddSelectedRepoToOrgVariableRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, r, has, err := s.selects(ctx, x, p.Org, p.Name, p.RepositoryID, s.writesOrgVariable)
	if err != nil {
		return nil, err
	}
	if !has {
		if err := s.command(x, v, orgdomain.ActionsVariableRepositoryAdded{Org: o.Login, Name: e.Name, Repo: r.FullName()}, x.variableRefusals(x.notFound)); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsAddSelectedRepoToOrgVariableNoContent{}, nil
}

// ActionsRemoveSelectedRepoFromOrgVariable is DELETE of the same: 204, also for one that
// isn't selected (believed), and 409 as above.
func (s *service) ActionsRemoveSelectedRepoFromOrgVariable(ctx context.Context, p oas.ActionsRemoveSelectedRepoFromOrgVariableParams) (oas.ActionsRemoveSelectedRepoFromOrgVariableRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, e, r, has, err := s.selects(ctx, x, p.Org, p.Name, p.RepositoryID, s.writesOrgVariable)
	if err != nil {
		return nil, err
	}
	if has {
		if err := s.command(x, v, orgdomain.ActionsVariableRepositoryRemoved{Org: o.Login, Name: e.Name, Repo: r.FullName()}, x.variableRefusals(x.notFound)); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsRemoveSelectedRepoFromOrgVariableNoContent{}, nil
}

// selects finds an organisation's variable or secret (by find) whose visibility is
// "selected" and the repository that a path names, and says whether that is selected.
func (s *service) selects(ctx context.Context, x *exchange, org, name string, repoID int,
	find func(context.Context, *exchange, string, string) (orgproj.Org, orgproj.ActionsEntry, error),
) (orgproj.Org, orgproj.ActionsEntry, orgproj.Repo, bool, error) {
	o, e, err := find(ctx, x, org, name)
	if err != nil {
		return o, e, orgproj.Repo{}, false, err
	}
	if e.Visibility != orgdomain.ActionsVisibilitySelected {
		return o, e, orgproj.Repo{}, false, x.fail(http.StatusConflict, msgActionsNotSelected)
	}
	r, err := s.selectedRepo(ctx, x, o, repoID)
	if err != nil {
		return o, e, r, false, err
	}
	has, err := s.isSelected(ctx, e, r.ID)
	return o, e, r, has, err
}
