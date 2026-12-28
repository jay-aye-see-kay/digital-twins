package webhook

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// AboutDeployment is what a deployment or deployment_status payload is
// about: the deployment, by its ID, and for the second the status, by its.
type AboutDeployment struct {
	ID     int64
	Status int64
}

// deployment is the deployment event: a deployment made, whoever made it.
// GitHub has no action for one that is deleted.
func deployment() Family {
	return Family{Event: "deployment", Causes: map[eventlog.Type]Rule{
		prdomain.TypeDeploymentCreated: after(func(ctx context.Context, t *Tick, p prdomain.DeploymentCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutDeployment{ID: t.Event.Seq}})
		}),
	}}
}

// deploymentStatus is the deployment_status event: a status of a deployment,
// whatever its state. One that a later deployment's success brought on, to
// make an earlier one inactive, is a status like any other and is announced
// too (believed: docs/domain-deployments.md#webhooks).
func deploymentStatus() Family {
	return Family{Event: "deployment_status", Causes: map[eventlog.Type]Rule{
		prdomain.TypeDeploymentStatusCreated: after(func(ctx context.Context, t *Tick, p prdomain.DeploymentStatusCreated) error {
			return t.oweIn(ctx, p.Repo, Notice{Action: created, About: AboutDeployment{ID: p.Deployment, Status: t.Event.Seq}})
		}),
	}}
}
