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

// What the token of a workflow's jobs may do where the workflow doesn't say (card 325,
// docs/actions.md#job-tokens): the default workflow permissions of a repository and of an
// organisation. No other setting of Actions' is modelled.

// msgHeldByOrg is the 409's message (believed: the description has the status, and
// "Conflict response when changing a setting is prevented by the owning organization").
const msgHeldByOrg = "Changing this setting is prevented by the owning organization"

func workflowPermissions(w orgdomain.WorkflowPermissions) *oas.ActionsGetDefaultWorkflowPermissions {
	return &oas.ActionsGetDefaultWorkflowPermissions{
		DefaultWorkflowPermissions:   oas.ActionsDefaultWorkflowPermissions(w.Level()),
		CanApprovePullRequestReviews: oas.ActionsCanApprovePullRequestReviews(w.Approve),
	}
}

// actionsSettings finds the repository for its Actions settings, or answers why it can't:
// a person needs to administer it (believed: the page asks a token for administration),
// with a scope for it (scope is the check), and an App the permission, on a repository its
// installation covers.
func (s *service) actionsSettings(ctx context.Context, x *exchange, owner, name string, scope scopeCheck) (orgproj.Repo, error) {
	r, err := s.repo(ctx, x, auth.ViewerFrom(ctx), owner, name)
	if err != nil {
		return r, err
	}
	if g := x.cred.Installation; g != nil {
		return r, s.covers(ctx, x, r, g)
	}
	if !r.Permission.AtLeast(orgdomain.Admin) {
		return r, x.needRepoAdmin()
	}
	return r, scope(x.needRepoAdmin)
}

// ActionsGetGithubActionsDefaultWorkflowPermissionsRepository is GET
// /repos/{owner}/{repo}/actions/permissions/workflow: those in force, so its
// organisation's where that is more restrictive.
func (s *service) ActionsGetGithubActionsDefaultWorkflowPermissionsRepository(ctx context.Context, p oas.ActionsGetGithubActionsDefaultWorkflowPermissionsRepositoryParams) (*oas.ActionsGetDefaultWorkflowPermissions, error) {
	x := exchangeFrom(ctx)
	r, err := s.actionsSettings(ctx, x, p.Owner, p.Repo, x.scoped(scopeRepo))
	if err != nil {
		return nil, err
	}
	now, err := s.reader.WorkflowPermissions(ctx, r.ID)
	if err != nil {
		return nil, fmt.Errorf("workflow permissions: %w", err)
	}
	return workflowPermissions(now), nil
}

// ActionsSetGithubActionsDefaultWorkflowPermissionsRepository is PUT of the same: 204, or
// 409 for more than the organisation lets its repositories have.
func (s *service) ActionsSetGithubActionsDefaultWorkflowPermissionsRepository(ctx context.Context, req *oas.ActionsSetDefaultWorkflowPermissions, p oas.ActionsSetGithubActionsDefaultWorkflowPermissionsRepositoryParams) (oas.ActionsSetGithubActionsDefaultWorkflowPermissionsRepositoryRes, error) {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return nil, err
	}
	r, err := s.actionsSettings(ctx, x, p.Owner, p.Repo, x.requireAccepted)
	if err != nil {
		return nil, err
	}
	if r.Archived {
		return nil, x.fail(http.StatusForbidden, msgArchived)
	}
	set := workflowPermissionsSet(*req)
	set.Repo = r.FullName()
	if set.Default != nil || set.Approve != nil {
		if err := s.command(x, v, set, refusals{notAllowed: x.needRepoAdmin, cases: []refusalCase{{
			err: orgdomain.ErrWorkflowPermissionsHeld, answer: func() error { return x.fail(http.StatusConflict, msgHeldByOrg) },
		}}}); err != nil {
			return nil, err
		}
	}
	return &oas.ActionsSetGithubActionsDefaultWorkflowPermissionsRepositoryNoContent{}, nil
}

// workflowPermissionsSet is what a body asks for: what it leaves out stays (believed).
func workflowPermissionsSet(req oas.ActionsSetDefaultWorkflowPermissions) orgdomain.WorkflowPermissionsSet {
	var out orgdomain.WorkflowPermissionsSet
	if level, ok := req.DefaultWorkflowPermissions.Get(); ok {
		out.Default = new(string(level))
	}
	if approve, ok := req.CanApprovePullRequestReviews.Get(); ok {
		out.Approve = new(bool(approve))
	}
	return out
}

// ActionsGetGithubActionsDefaultWorkflowPermissionsOrganization is GET
// /orgs/{org}/actions/permissions/workflow, for an owner: anybody else gets the 404 of an
// organisation's other settings (believed).
func (s *service) ActionsGetGithubActionsDefaultWorkflowPermissionsOrganization(ctx context.Context, p oas.ActionsGetGithubActionsDefaultWorkflowPermissionsOrganizationParams) (*oas.ActionsGetDefaultWorkflowPermissions, error) {
	x := exchangeFrom(ctx)
	o, err := s.orgWebhooks(ctx, x, p.Org, x.scoped("admin:org"))
	if err != nil {
		return nil, err
	}
	now, err := s.reader.OrgWorkflowPermissions(ctx, o.Login)
	if err != nil {
		return nil, fmt.Errorf("workflow permissions: %w", err)
	}
	return workflowPermissions(now), nil
}

// ActionsSetGithubActionsDefaultWorkflowPermissionsOrganization is PUT of the same: 204.
func (s *service) ActionsSetGithubActionsDefaultWorkflowPermissionsOrganization(ctx context.Context, req oas.OptActionsSetDefaultWorkflowPermissions, p oas.ActionsSetGithubActionsDefaultWorkflowPermissionsOrganizationParams) error {
	x, v := exchangeFrom(ctx), auth.ViewerFrom(ctx)
	if err := s.writeGate(x, v); err != nil {
		return err
	}
	o, err := s.orgWebhooks(ctx, x, p.Org, x.requireAccepted)
	if err != nil {
		return err
	}
	set := workflowPermissionsSet(req.Value)
	set.Org = o.Login
	if set.Default == nil && set.Approve == nil {
		return nil
	}
	return s.command(x, v, set, refusals{notAllowed: x.notFound})
}
