package rest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/webhook"
)

// workflowDispatchPayload is what a workflow was run with: its inputs as
// `github.event.inputs` has them, with the defaults of its file, null for none (the schema
// allows it; which of the two is believed), its ref by its full name and its file's path
// (believed: the description says only that they are texts).
func workflowDispatchPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutWorkflowDispatch)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	g, err := s.pulls.GitObjects(ctx, x.viewer, r.FullName())
	if err != nil {
		return nil, fmt.Errorf("payload workflow file: %w", err)
	}
	c, ok := g.Commit(about.Ref)
	if !ok {
		return nil, fmt.Errorf("%w: %s is no commit", ErrRepresentation, about.Ref)
	}
	file, refusals := workflowfile.Read([]byte(c.Files[about.Path]))
	on := slices.IndexFunc(file.On, func(t workflowfile.Trigger) bool { return t.Event == workflowfile.EventDispatch })
	if len(refusals) > 0 || on < 0 {
		return nil, fmt.Errorf("%w: %s can't be dispatched: %v", ErrRepresentation, about.Path, refusals)
	}
	inputs, err := workflowplan.Dispatch(file.On[on].Inputs, about.Inputs)
	if err != nil {
		return nil, fmt.Errorf("payload inputs: %w", err)
	}
	var sent any
	if inputs.Texts != nil {
		sent = inputs.Texts
	}
	return newObj().set("inputs", sent).set("ref", about.Ref).set("workflow", about.Path), nil
}

// repositoryDispatchPayload is what somebody sent the repository: its action is the frame's,
// and its branch the default one, where the event's workflows run.
func repositoryDispatchPayload(ctx context.Context, s *service, x *exchange, p webhook.Payload) (*obj, error) {
	about, ok := p.About.(webhook.AboutRepositoryDispatch)
	if !ok {
		return nil, fmt.Errorf("%w: %s about a %T", ErrRepresentation, p.Event, p.About)
	}
	r, err := s.reader.RepoByID(ctx, x.viewer, p.Repo)
	if err != nil {
		return nil, fmt.Errorf("payload repository: %w", err)
	}
	client := about.ClientPayload
	if client == nil {
		client = json.RawMessage("null")
	}
	return newObj().set("branch", r.DefaultBranch).set("client_payload", client), nil
}
