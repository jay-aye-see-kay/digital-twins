package rest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/auth"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
)

// For how long artifacts and logs are kept, and whose fork pull requests wait for approval
// (card 383, docs/actions-config.md#retention): a repository's and an organisation's, over
// REST in both versions. Who may is as for whether Actions is on.

// actionsSettingsRefusals answer the domain refusing a change of them: days out of range
// are the description's 422 (the words believed), and what no page says the answer to is
// refused by name.
func (x *exchange) actionsSettingsRefusals(forbidden func() error) refusals {
	return refusals{
		notAllowed: forbidden,
		invalid:    func() error { return x.fail(http.StatusUnprocessableEntity, msgValidationFailed) },
		cases: []refusalCase{
			{err: orgdomain.ErrRetentionHeld, answer: x.unrecorded("more days of retention than the repository's organization keeps")},
			{err: orgdomain.ErrApprovalUnmodelled, answer: func() error {
				return x.notImplemented("approval_policy first_time_contributors_new_to_github: no page says who is new to GitHub, so the twin can't tell whose pull requests wait")
			}},
		},
	}
}

// writesActionsSettings finds the repository for a write of its Actions settings.
func (s *service) writesActionsSettings(ctx context.Context, x *exchange, owner, name string) (orgproj.Repo, error) {
	if err := s.writeGate(x, auth.ViewerFrom(ctx)); err != nil {
		return orgproj.Repo{}, err
	}
	r, err := s.actionsSettings(ctx, x, owner, name, x.requireAccepted)
	if err != nil {
		return r, err
	}
	if r.Archived {
		return r, x.fail(http.StatusForbidden, msgArchived)
	}
	return r, nil
}

func (s *service) repoActionsSettings(ctx context.Context, x *exchange, owner, name string) (orgproj.ActionsSettings, error) {
	r, err := s.actionsSettings(ctx, x, owner, name, x.scoped(scopeRepo))
	if err != nil {
		return orgproj.ActionsSettings{}, err
	}
	now, err := s.reader.ActionsSettings(ctx, r.ID)
	if err != nil {
		return now, fmt.Errorf("actions settings: %w", err)
	}
	return now, nil
}

func (s *service) orgActionsSettings(ctx context.Context, x *exchange, org string) (orgproj.ActionsSettings, error) {
	o, err := s.actionsOrg(ctx, x, org)
	if err != nil {
		return orgproj.ActionsSettings{}, err
	}
	now, err := s.reader.OrgActionsSettings(ctx, o.ID)
	if err != nil {
		return now, fmt.Errorf("actions settings: %w", err)
	}
	return now, nil
}

func retention(now orgproj.ActionsSettings) *oas.ActionsArtifactAndLogRetentionResponse {
	return &oas.ActionsArtifactAndLogRetentionResponse{Days: now.RetentionDays, MaximumAllowedDays: now.MaxRetentionDays}
}

// ActionsGetArtifactAndLogRetentionSettingsRepository is GET
// /repos/{owner}/{repo}/actions/permissions/artifact-and-log-retention: the days in force,
// and the most that the repository may choose.
func (s *service) ActionsGetArtifactAndLogRetentionSettingsRepository(ctx context.Context, p oas.ActionsGetArtifactAndLogRetentionSettingsRepositoryParams) (oas.ActionsGetArtifactAndLogRetentionSettingsRepositoryRes, error) {
	now, err := s.repoActionsSettings(ctx, exchangeFrom(ctx), p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	return retention(now), nil
}

// ActionsSetArtifactAndLogRetentionSettingsRepository is PUT of the same: 204, or 422 for
// days that the repository can't keep.
func (s *service) ActionsSetArtifactAndLogRetentionSettingsRepository(ctx context.Context, req *oas.ActionsArtifactAndLogRetention, p oas.ActionsSetArtifactAndLogRetentionSettingsRepositoryParams) (oas.ActionsSetArtifactAndLogRetentionSettingsRepositoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsSettings(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.ActionsSettingsChanged{Repo: r.FullName(), RetentionDays: &req.Days}, x.actionsSettingsRefusals(x.needRepoAdmin)); err != nil {
		return nil, err
	}
	return &oas.ActionsSetArtifactAndLogRetentionSettingsRepositoryNoContent{}, nil
}

// ActionsGetArtifactAndLogRetentionSettingsOrganization is GET
// /orgs/{org}/actions/permissions/artifact-and-log-retention.
func (s *service) ActionsGetArtifactAndLogRetentionSettingsOrganization(ctx context.Context, p oas.ActionsGetArtifactAndLogRetentionSettingsOrganizationParams) (oas.ActionsGetArtifactAndLogRetentionSettingsOrganizationRes, error) {
	now, err := s.orgActionsSettings(ctx, exchangeFrom(ctx), p.Org)
	if err != nil {
		return nil, err
	}
	return retention(now), nil
}

// ActionsSetArtifactAndLogRetentionSettingsOrganization is PUT of the same: 204.
func (s *service) ActionsSetArtifactAndLogRetentionSettingsOrganization(ctx context.Context, req *oas.ActionsArtifactAndLogRetention, p oas.ActionsSetArtifactAndLogRetentionSettingsOrganizationParams) (oas.ActionsSetArtifactAndLogRetentionSettingsOrganizationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.ActionsSettingsChanged{Org: o.Login, RetentionDays: &req.Days}, x.actionsSettingsRefusals(x.notFound)); err != nil {
		return nil, err
	}
	return &oas.ActionsSetArtifactAndLogRetentionSettingsOrganizationNoContent{}, nil
}

func approval(now orgproj.ActionsSettings) *oas.ActionsForkPrContributorApproval {
	return &oas.ActionsForkPrContributorApproval{ApprovalPolicy: oas.ActionsForkPrContributorApprovalApprovalPolicy(now.ForkApproval)}
}

// ActionsGetForkPrContributorApprovalPermissionsRepository is GET
// /repos/{owner}/{repo}/actions/permissions/fork-pr-contributor-approval: the policy in
// force, which is the organisation's until the repository has its own.
func (s *service) ActionsGetForkPrContributorApprovalPermissionsRepository(ctx context.Context, p oas.ActionsGetForkPrContributorApprovalPermissionsRepositoryParams) (oas.ActionsGetForkPrContributorApprovalPermissionsRepositoryRes, error) {
	now, err := s.repoActionsSettings(ctx, exchangeFrom(ctx), p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	return approval(now), nil
}

// ActionsSetForkPrContributorApprovalPermissionsRepository is PUT of the same: 204.
func (s *service) ActionsSetForkPrContributorApprovalPermissionsRepository(ctx context.Context, req *oas.ActionsForkPrContributorApproval, p oas.ActionsSetForkPrContributorApprovalPermissionsRepositoryParams) (oas.ActionsSetForkPrContributorApprovalPermissionsRepositoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	r, err := s.writesActionsSettings(ctx, x, p.Owner, p.Repo)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.ActionsSettingsChanged{Repo: r.FullName(), ForkApproval: new(string(req.ApprovalPolicy))}, x.actionsSettingsRefusals(x.needRepoAdmin)); err != nil {
		return nil, err
	}
	return &oas.ActionsSetForkPrContributorApprovalPermissionsRepositoryNoContent{}, nil
}

// ActionsGetForkPrContributorApprovalPermissionsOrganization is GET
// /orgs/{org}/actions/permissions/fork-pr-contributor-approval.
func (s *service) ActionsGetForkPrContributorApprovalPermissionsOrganization(ctx context.Context, p oas.ActionsGetForkPrContributorApprovalPermissionsOrganizationParams) (oas.ActionsGetForkPrContributorApprovalPermissionsOrganizationRes, error) {
	now, err := s.orgActionsSettings(ctx, exchangeFrom(ctx), p.Org)
	if err != nil {
		return nil, err
	}
	return approval(now), nil
}

// ActionsSetForkPrContributorApprovalPermissionsOrganization is PUT of the same: 204.
func (s *service) ActionsSetForkPrContributorApprovalPermissionsOrganization(ctx context.Context, req *oas.ActionsForkPrContributorApproval, p oas.ActionsSetForkPrContributorApprovalPermissionsOrganizationParams) (oas.ActionsSetForkPrContributorApprovalPermissionsOrganizationRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	o, err := s.writesActionsOrg(ctx, x, p.Org)
	if err != nil {
		return nil, err
	}
	if err := s.command(x, v, orgdomain.ActionsSettingsChanged{Org: o.Login, ForkApproval: new(string(req.ApprovalPolicy))}, x.actionsSettingsRefusals(x.notFound)); err != nil {
		return nil, err
	}
	return &oas.ActionsSetForkPrContributorApprovalPermissionsOrganizationNoContent{}, nil
}
