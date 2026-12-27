package rest

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
)

// AgentsListAgents lists the "connected and stopping agents. Agents in other connection
// states are not returned".
func (s *service) AgentsListAgents(ctx context.Context, _ oas.AgentsListAgentsParams) ([]oas.Agent, error) {
	x := exchangeFrom(ctx)
	p := x.page()
	got, err := s.Read.Builds.Agents(ctx, x.token.Organization.ID, buildproj.AgentFilter{
		Name: x.query.Get("name"), Hostname: x.query.Get("hostname"), Version: x.query.Get("version"), Queue: x.query.Get("cluster_queue_id"),
	}, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all := make([]object, len(got.Items))
	for i, a := range got.Items {
		if all[i], err = s.agentWithJob(ctx, a); err != nil {
			return nil, err
		}
	}
	return representAll[oas.Agent](all)
}

func (s *service) AgentsGetAgent(ctx context.Context, params oas.AgentsGetAgentParams) (*oas.Agent, error) {
	a, err := s.agent(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	o, err := s.agentWithJob(ctx, a)
	if err != nil {
		return nil, err
	}
	return represent[oas.Agent](o)
}

func (s *service) agent(ctx context.Context, id string) (buildproj.Agent, error) {
	x := exchangeFrom(ctx)
	a, err := s.Read.Builds.Agent(ctx, x.token.Organization.ID, id)
	return a, x.found(err, msgNoAgent)
}

// agentOfJob is an agent as a job shows it, in the fields of the pages' example of one.
// What nobody said of it is left out.
func (x *exchange) agentOfJob(a buildproj.Agent) object {
	o := object{
		"id": a.UUID, "graphql_id": ids.GraphQL(ids.Agent, a.UUID), "url": x.api + "/v2/organizations/" + x.token.Organization.Slug + "/agents/" + a.UUID,
		"web_url": web + "organizations/" + x.token.Organization.Slug + "/clusters/" + a.Cluster + "/queues/" + a.Queue + "/agents/" + a.UUID,
		"name":    a.Name, "connection_state": string(a.State()), "created_at": millis(a.ConnectedAt),
	}
	for name, value := range map[string]*string{"hostname": a.Hostname, "ip_address": a.IPAddress} {
		if value != nil {
			o[name] = *value
		}
	}
	if a.Version != nil && a.OS != nil && a.Arch != nil {
		o["user_agent"] = "buildkite-agent/" + *a.Version + " (" + *a.OS + "; " + *a.Arch + ")"
	}
	if a.Creator != nil {
		o["creator"] = user(*a.Creator)
	}
	return o
}

// agentWithJob is an agent whole, with the job it has.
func (s *service) agentWithJob(ctx context.Context, a buildproj.Agent) (object, error) {
	has, err := s.jobOf(ctx, a)
	if err != nil {
		return nil, err
	}
	return exchangeFrom(ctx).agent(a, has), nil
}

// jobOf is the job that an agent has, with what it is of, or nil.
func (s *service) jobOf(ctx context.Context, a buildproj.Agent) (*located, error) {
	if a.Job == nil {
		return nil, nil //nolint:nilnil // most have none
	}
	j, err := s.Read.Builds.JobByID(ctx, *a.Job)
	if err != nil {
		return nil, fmt.Errorf("an agent's job: %w", err)
	}
	p, b, err := s.whole(ctx, j.BuildID)
	if err != nil {
		return nil, err
	}
	return &located{address: exchangeFrom(ctx).buildAddress(p, b), pipeline: p, build: b, job: j}, nil
}

func (x *exchange) agent(a buildproj.Agent, has *located) object {
	o := x.agentOfJob(a)
	for name, value := range map[string]*string{"version": a.Version, "os_id": a.OS, "arch": a.Arch} {
		if value != nil {
			o[name] = *value
		}
	}
	// Agent tokens aren't modelled: "null if it can't be determined".
	o["queue"], o["registration"], o["priority"], o["meta_data"] = a.QueueKey, nil, a.Priority, a.Tags
	o["connected_at"], o["disconnected_at"], o["lost_at"] = millis(a.ConnectedAt), maybeMillis(a.DisconnectedAt), maybeMillis(a.LostAt)
	o["stopped_at"], o["last_job_finished_at"], o["job"] = maybeMillis(a.StoppingAt), maybeMillis(a.LastJobFinishedAt), nil
	if has != nil {
		j := has.job
		j.Agent, j.Taken = nil, false // the example's job has a null one
		o["job"] = x.job(has.address, j, nil)
	}
	return o
}

// agentRef is how an event names an agent. One that has gone has left its name to another,
// so it has none, and the domain finds nobody by it.
func (x *exchange) agentRef(a buildproj.Agent) builddomain.AgentRef {
	ref := builddomain.AgentRef{Organization: x.token.Organization.Slug}
	if state := a.State(); state == buildproj.Connected || state == buildproj.Stopping {
		ref.Agent = a.Name
	}
	return ref
}

func (s *service) AgentsPauseAgent(ctx context.Context, params oas.AgentsPauseAgentParams) error {
	x := exchangeFrom(ctx)
	a, err := s.agent(ctx, params.ID)
	if err != nil {
		return err
	}
	var in struct {
		Note             *string `json:"note"`
		TimeoutInMinutes *int    `json:"timeout_in_minutes"`
	}
	if err := x.body(&in, reading{}); err != nil {
		return err
	}
	_, err = s.append(ctx, builddomain.AgentPaused{AgentRef: x.agentRef(a), Note: in.Note, TimeoutInMinutes: in.TimeoutInMinutes})
	return err
}

func (s *service) AgentsResumeAgent(ctx context.Context, params oas.AgentsResumeAgentParams) error {
	a, err := s.agent(ctx, params.ID)
	if err != nil {
		return err
	}
	_, err = s.append(ctx, builddomain.AgentResumed{AgentRef: exchangeFrom(ctx).agentRef(a)})
	return err
}

func (s *service) AgentsStopAgent(ctx context.Context, params oas.AgentsStopAgentParams) error {
	x := exchangeFrom(ctx)
	a, err := s.agent(ctx, params.ID)
	if err != nil {
		return err
	}
	in := struct {
		Force bool `json:"force"`
	}{Force: true}
	if err := x.body(&in, reading{}); err != nil {
		return err
	}
	_, err = s.append(ctx, builddomain.AgentStopping{AgentRef: x.agentRef(a), Force: in.Force})
	return err
}
