package webhook

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// AboutWorkflowDispatch is what a workflow_dispatch payload is about: the workflow's file,
// the ref by its full name, and the inputs that were sent.
type AboutWorkflowDispatch struct {
	Path, Ref string
	Inputs    map[string]string
}

// AboutRepositoryDispatch is what a repository_dispatch payload is about beside its action,
// which is the caller's event_type. ClientPayload is nil if none was sent.
type AboutRepositoryDispatch struct{ ClientPayload json.RawMessage }

// workflowDispatch is the workflow_dispatch event, which has no action and which only an App
// gets: "when a GitHub Actions workflow is manually triggered".
func workflowDispatch() Family {
	return Family{Event: "workflow_dispatch", Causes: map[eventlog.Type]Rule{
		prdomain.TypeWorkflowDispatched: after(func(ctx context.Context, t *Tick, p prdomain.WorkflowDispatched) error {
			return t.oweAppsIn(ctx, p.Repo, Notice{About: AboutWorkflowDispatch{Path: p.Path, Ref: p.Ref, Inputs: p.Inputs}})
		}),
	}}
}

// repositoryDispatch is the repository_dispatch event, which only an App gets: "the action
// will be the event_type that was specified".
func repositoryDispatch() Family {
	return Family{Event: "repository_dispatch", Causes: map[eventlog.Type]Rule{
		prdomain.TypeRepositoryDispatched: after(func(ctx context.Context, t *Tick, p prdomain.RepositoryDispatched) error {
			return t.oweAppsIn(ctx, p.Repo, Notice{Action: p.Type, About: AboutRepositoryDispatch{ClientPayload: p.ClientPayload}})
		}),
	}}
}

// oweAppsIn is oweIn for an event that only Apps get.
func (t *Tick) oweAppsIn(ctx context.Context, repo string, n Notice) error {
	id, err := t.Orgs.RepoID(ctx, repo)
	if err != nil {
		return fmt.Errorf("%s: %w", t.event, err)
	}
	n.To = Repository(id).Apps()
	return t.Owe(ctx, n)
}
