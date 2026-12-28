package rest

import (
	"context"
	"fmt"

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
	return o.set(eventDeployment, x.deploymentObj(r.FullName(), d)).set("workflow", nil).set("workflow_run", nil), nil
}
