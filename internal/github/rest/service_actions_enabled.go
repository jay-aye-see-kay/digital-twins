package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// Whether GitHub Actions is on (card 382, docs/actions-config.md#whether-actions-is-on):
// a repository's switch, and its organisation's policy of which repositories may have it
// on, over REST in both versions. Which actions a workflow may use isn't modelled: the
// twin says "all", and refuses anything else by name.

// allowsAll refuses what a body asks of the actions that may be used, unless it is what
// the twin has: every action allowed, and none that has to be pinned. The twin runs no
// action, so it can't hold a workflow to another policy, and storing one would have it
// decide nothing.
func (x *exchange) allowsAll(allowed oas.OptAllowedActions, pinned oas.OptShaPinningRequired) error {
	if a, ok := allowed.Get(); ok && a != oas.AllowedActionsAll {
		return x.notImplemented(fmt.Sprintf("allowed_actions %q: the twin doesn't hold a workflow to the actions it may use, so only \"all\" is taken", a))
	}
	if p, ok := pinned.Get(); ok && bool(p) {
		return x.notImplemented("sha_pinning_required: the twin doesn't hold a workflow to the actions it may use")
	}
	return nil
}

// ActionsGetGithubActionsPermissionsRepository is GET
// /repos/{owner}/{repo}/actions/permissions: whether Actions is on there, which its
// organisation's policy has a say in too (believed: the description's "Whether GitHub
// Actions is enabled on the repository").
func (s *service) ActionsGetGithubActionsPermissionsRepository(ctx context.Context, p oas.ActionsGetGithubActionsPermissionsRepositoryParams) (*oas.ActionsRepositoryPermissions, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsSettings(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	now, err := s.reader.ActionsPermissions(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("actions permissions: %w", err)
	}
	return &oas.ActionsRepositoryPermissions{
		Enabled: oas.ActionsEnabled(now.Enabled), AllowedActions: oas.NewOptAllowedActions(oas.AllowedActionsAll),
		ShaPinningRequired: oas.NewOptShaPinningRequired(false),
	}, nil
}

// ActionsSetGithubActionsPermissionsRepository is PUT of the same: 204. Turning it on
// where the organisation's policy has it off is refused by name: what GitHub answers
// isn't documented (V15).
func (s *service) ActionsSetGithubActionsPermissionsRepository(ctx context.Context, req *oas.ActionsSetGithubActionsPermissionsRepositoryReq, p oas.ActionsSetGithubActionsPermissionsRepositoryParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	r, err := s.actionsSettings(ctx, x, p.Owner, p.Repo, x.requireAccepted)
	if err != nil {
		return err
	}
	if r.Archived {
		return x.fail(http.StatusForbidden, msgArchived)
	}
	if err := x.allowsAll(req.AllowedActions, req.ShaPinningRequired); err != nil {
		return err
	}
	now, err := s.reader.ActionsPermissions(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("actions permissions: %w", err)
	}
	if bool(req.Enabled) == now.Enabled && !now.Held {
		return nil
	}
	return s.command(x, v, orgdomain.ActionsPermissionsSet{Repo: r.FullName(), Enabled: new(bool(req.Enabled))}, refusals{
		notAllowed: x.needRepoAdmin,
		cases:      []refusalCase{{err: orgdomain.ErrActionsHeld, answer: x.unrecorded("turning Actions on in a repository whose organization's policy has it off")}},
	})
}

// ActionsGetGithubActionsPermissionsOrganization is GET /orgs/{org}/actions/permissions.
func (s *service) ActionsGetGithubActionsPermissionsOrganization(ctx context.Context, p oas.ActionsGetGithubActionsPermissionsOrganizationParams) (*oas.ActionsOrganizationPermissions, error) {
	x := exchangeFrom(ctx)
	o, err := s.actionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	policy, err := s.reader.OrgActionsPolicy(ctx, o.ID)
	if err != nil {
		return nil, fmt.Errorf("actions policy: %w", err)
	}
	out := &oas.ActionsOrganizationPermissions{
		EnabledRepositories: oas.EnabledRepositories(policy), AllowedActions: oas.NewOptAllowedActions(oas.AllowedActionsAll),
		ShaPinningRequired: oas.NewOptShaPinningRequired(false),
	}
	if policy == orgdomain.ActionsReposSelected { // believed: the description has the address for such a policy
		out.SelectedRepositoriesURL = oas.NewOptString(x.orgAPI(o.Actor) + "/actions/permissions/repositories")
	}
	return out, nil
}

// ActionsSetGithubActionsPermissionsOrganization is PUT of the same: 204. The repositories
// that were selected are kept while the policy is another (believed, V15).
func (s *service) ActionsSetGithubActionsPermissionsOrganization(ctx context.Context, req *oas.ActionsSetGithubActionsPermissionsOrganizationReq, p oas.ActionsSetGithubActionsPermissionsOrganizationParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	if err != nil {
		return err
	}
	if err := x.allowsAll(req.AllowedActions, req.ShaPinningRequired); err != nil {
		return err
	}
	policy, err := s.reader.OrgActionsPolicy(ctx, o.ID)
	if err != nil {
		return fmt.Errorf("actions policy: %w", err)
	}
	if string(req.EnabledRepositories) == policy {
		return nil
	}
	return s.command(x, v, orgdomain.ActionsPermissionsSet{Org: o.Login, EnabledRepositories: string(req.EnabledRepositories)}, x.actionsPolicyRefusals())
}

// actionsPolicyRefusals answer the domain refusing a change of an organisation's policy:
// its selected repositories where the policy isn't "selected" have no documented answer.
func (x *exchange) actionsPolicyRefusals() refusals {
	return refusals{
		notAllowed: x.notFound, reference: x.notFound,
		cases: []refusalCase{{err: orgdomain.ErrActionsReposNotSelected, answer: x.unrecorded("the selected repositories of an organization whose enabled_repositories isn't selected")}},
	}
}

// selectedForActions is the organisation with its policy "selected", or the refusal by
// name: the page says that "the organization permission policy for enabled_repositories
// must be configured to selected", and not what is answered where it isn't (V15).
func (s *service) selectedForActions(ctx context.Context, x *exchange, o orgproj.Org, err error) (orgproj.Org, []int64, error) {
	if err != nil {
		return o, nil, err
	}
	policy, err := s.reader.OrgActionsPolicy(ctx, o.ID)
	if err != nil {
		return o, nil, fmt.Errorf("actions policy: %w", err)
	}
	if policy != orgdomain.ActionsReposSelected {
		return o, nil, x.unrecorded("the selected repositories of an organization whose enabled_repositories isn't selected")()
	}
	ids, err := s.reader.OrgActionsRepos(ctx, o.ID)
	if err != nil {
		return o, nil, fmt.Errorf("actions repositories: %w", err)
	}
	return o, ids, nil
}

// ActionsListSelectedRepositoriesEnabledGithubActionsOrganization is GET
// /orgs/{org}/actions/permissions/repositories.
func (s *service) ActionsListSelectedRepositoriesEnabledGithubActionsOrganization(ctx context.Context, p oas.ActionsListSelectedRepositoriesEnabledGithubActionsOrganizationParams) (*oas.ActionsListSelectedRepositoriesEnabledGithubActionsOrganizationOK, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.actionsOrg(ctx, x, p.Org)
	o, ids, err := s.selectedForActions(ctx, x, o, err)
	if err != nil {
		return nil, err
	}
	all := make([]orgproj.Repo, 0, len(ids))
	for _, id := range ids {
		r, err := s.reader.RepoByID(ctx, v, id)
		if errors.Is(err, orgproj.ErrNotFound) {
			continue // an App's installation that doesn't cover it
		}
		if err != nil {
			return nil, fmt.Errorf("selected repository: %w", err)
		}
		all = append(all, r)
	}
	page, link, err := actionsPage(x, all, p.PerPage, p.Page, defaultPerPage, maxPerPage, fmt.Sprintf("/organizations/%d/actions/permissions/repositories", o.ID))
	if err != nil {
		return nil, err
	}
	x.pageLink = link.Value
	list, err := s.repositories(ctx, x, v, page)
	if err != nil {
		return nil, err
	}
	return &oas.ActionsListSelectedRepositoriesEnabledGithubActionsOrganizationOK{TotalCount: float64(len(all)), Repositories: list}, nil
}

// ActionsSetSelectedRepositoriesEnabledGithubActionsOrganization is PUT of the same: 204.
func (s *service) ActionsSetSelectedRepositoriesEnabledGithubActionsOrganization(ctx context.Context, req *oas.ActionsSetSelectedRepositoriesEnabledGithubActionsOrganizationReq, p oas.ActionsSetSelectedRepositoriesEnabledGithubActionsOrganizationParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	o, _, err = s.selectedForActions(ctx, x, o, err)
	if err != nil {
		return err
	}
	ids := req.SelectedRepositoryIds
	if ids == nil {
		ids = []int{}
	}
	names, err := s.selectedRepoNames(ctx, x, o, ids)
	if err != nil {
		return err
	}
	return s.command(x, v, orgdomain.ActionsPermissionsSet{Org: o.Login, SelectedRepositories: names}, x.actionsPolicyRefusals())
}

// ActionsEnableSelectedRepositoryGithubActionsOrganization is PUT
// /orgs/{org}/actions/permissions/repositories/{repository_id}: 204, also for one that is
// selected already (believed).
func (s *service) ActionsEnableSelectedRepositoryGithubActionsOrganization(ctx context.Context, p oas.ActionsEnableSelectedRepositoryGithubActionsOrganizationParams) error {
	return s.selectForActions(ctx, p.Org, p.RepositoryID, true)
}

// ActionsDisableSelectedRepositoryGithubActionsOrganization is DELETE of the same: 204,
// also for one that isn't selected (believed).
func (s *service) ActionsDisableSelectedRepositoryGithubActionsOrganization(ctx context.Context, p oas.ActionsDisableSelectedRepositoryGithubActionsOrganizationParams) error {
	return s.selectForActions(ctx, p.Org, p.RepositoryID, false)
}

func (s *service) selectForActions(ctx context.Context, org string, repoID int, add bool) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, org)
	o, ids, err := s.selectedForActions(ctx, x, o, err)
	if err != nil {
		return err
	}
	r, err := s.selectedRepo(ctx, x, o, repoID)
	if err != nil {
		return err
	}
	has := false
	for _, id := range ids {
		has = has || id == r.ID
	}
	switch {
	case has == add:
		return nil
	case add:
		return s.command(x, v, orgdomain.ActionsRepositoryEnabled{Org: o.Login, Repo: r.FullName()}, x.actionsPolicyRefusals())
	}
	return s.command(x, v, orgdomain.ActionsRepositoryDisabled{Org: o.Login, Repo: r.FullName()}, x.actionsPolicyRefusals())
}

// actionsOn refuses by name what would start a run in a repository where Actions is off:
// what GitHub answers a dispatch there isn't documented (V15).
func (s *service) actionsOn(ctx context.Context, x *exchange, r orgproj.Repo) error {
	now, err := s.reader.ActionsPermissions(ctx, r.ID)
	if err != nil {
		return fmt.Errorf("actions permissions: %w", err)
	}
	if !now.Enabled {
		return x.notImplemented("GitHub's answer to a dispatch in " + r.FullName() + ", where Actions is turned off (docs/actions-config.md, open question V15)")
	}
	return nil
}
