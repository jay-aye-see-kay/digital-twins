package rest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/projection/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// eventDeployment is the deployment event, and the member of its payload.
const eventDeployment = "deployment"

// deploymentPayload is a deployment as REST has it, and for a
// deployment_status the status too. workflow and workflow_run are null: a
// deployment that an API made is no workflow run's.
func deploymentPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutDeployment)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	d, err := s.pulls.Deployment(ctx, x.viewer, r.ID, about.ID)
	if err != nil {
		return nil, fmt.Errorf("%w: deployment %d: %w", errDeploymentLost, about.ID, err)
	}
	o := newObj()
	if about.Status != 0 {
		st, err := s.pulls.DeploymentStatus(ctx, x.viewer, r.ID, d.ID, about.Status)
		if err != nil {
			return nil, fmt.Errorf("%w: status %d: %w", errDeploymentLost, about.Status, err)
		}
		o.set("deployment_status", x.deploymentStatusObj(r.FullName(), st, true))
	}
	o.set(eventDeployment, x.deploymentObj(r.FullName(), d))
	if d.JobID == 0 {
		return o.set("workflow", nil).set("workflow_run", nil), nil
	}
	return s.jobDeploymentPayload(ctx, x, p, r, d, o, about.Status != 0)
}

// jobDeploymentPayload adds what the payload of a job's deployment has: its workflow and
// its run, as their own events have them, and for a status the job's check run in short.
func (s *service) jobDeploymentPayload(ctx context.Context, x *exchange, p webhook.Payload, r orgproj.Repo, d prproj.Deployment, o *obj, status bool) (*obj, error) {
	job, err := s.pulls.CheckRun(ctx, x.viewer, r.ID, d.JobID)
	if errors.Is(err, prproj.ErrNotFound) {
		return nil, x.notImplemented("what a job's deployment says of the job once its run is deleted isn't documented (docs/domain-deployments.md, DP20)")
	}
	if err != nil {
		return nil, fmt.Errorf("payload deployment's job: %w", err)
	}
	if status {
		whole, err := s.checkRunObj(ctx, x, x.viewer, r, job)
		if err != nil {
			return nil, err
		}
		if job.ExternalID == nil {
			whole.set("external_id", "")
		}
		short := newObj()
		for k := range strings.SplitSeq("id name node_id head_sha external_id url html_url details_url status conclusion started_at completed_at", " ") {
			short.set(k, whole.vals[k])
		}
		o.set("check_run", short)
	}
	p.About = webhook.AboutWorkflowRun{Suite: job.SuiteID}
	run, err := workflowRunPayload(ctx, s, x, p)
	if err != nil {
		return nil, err
	}
	return o.set("workflow", run.vals["workflow"]).set(workflowRunEvent, run.vals[workflowRunEvent]), nil
}
