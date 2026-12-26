package rest

import (
	"context"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// workflowRunEvent is the webhook event, and the key of the run in its payload.
const workflowRunEvent = "workflow_run"

// The payloads of GitHub Actions' runs and jobs: REST's own objects, but for what an
// own webhook's receiver may not see (receiverSees).

// workflowJobPayload is the job as REST has it.
func workflowJobPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutJob)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	job, err := s.pulls.WorkflowJob(ctx, x.viewer, r.ID, about.ID)
	if err != nil {
		return nil, fmt.Errorf("payload workflow job: %w", err)
	}
	o, err := x.workflowJobObj(r, job)
	if err != nil {
		return nil, err
	}
	return newObj().set("workflow_job", o), nil
}

// workflowRunPayload is the run as REST has it, and its workflow.
func workflowRunPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutWorkflowRun)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	suite, err := s.pulls.CheckSuite(ctx, x.viewer, r.ID, about.Suite)
	if err != nil {
		return nil, fmt.Errorf("payload workflow run: %w", err)
	}
	if suite.WorkflowRun == nil {
		return nil, fmt.Errorf("%w: check suite %d is no workflow run", ErrRepresentation, suite.ID)
	}
	pulls, err := s.pulls.WorkflowRunPulls(ctx, x.viewer, suite)
	if err != nil {
		return nil, fmt.Errorf("payload workflow run pull requests: %w", err)
	}
	pulls = slices.DeleteFunc(pulls, func(pull prproj.Pull) bool { return !receiverSees(p, pull.Repository) })
	if head := suite.WorkflowRun.HeadRepository; head != nil && !receiverSees(p, *head) {
		return nil, x.notImplemented("the head_repository of a workflow run for a repository's or an organisation's own webhook, when it is a private repository its receiver may not see (docs/actions.md, open question A24)")
	}
	run, err := s.workflowRunObj(ctx, x, x.viewer, r, suite, pulls)
	if err != nil {
		return nil, err
	}
	workflow, err := s.workflowObj(ctx, x, r, suite.WorkflowRun.Workflow)
	if err != nil {
		return nil, err
	}
	return newObj().set(workflowRunEvent, run).set("workflow", workflow), nil
}

// receiverSees reports whether who receives a payload may know of a repository that
// it was read with. An App's is read as its installation, which reads no more. A
// repository's or an organisation's own webhook's is read as an owner, who may have
// private repositories elsewhere: its receiver is told of public ones, its own, and
// for an organisation's webhook those of the organisation.
func receiverSees(p webhook.Payload, r orgproj.Repo) bool {
	if p.Installation != nil || r.ID == p.Repo || r.Visibility == orgdomain.Public {
		return true
	}
	return p.To.OrgID != 0 && r.Owner.ID == p.To.OrgID
}
