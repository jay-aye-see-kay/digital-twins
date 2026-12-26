package rest

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

func (s *service) ClustersListClusters(ctx context.Context, _ oas.ClustersListClustersParams) ([]oas.Cluster, error) {
	x := exchangeFrom(ctx)
	p := x.page()
	got, err := s.read.Pipelines.Clusters(ctx, x.token.Organization.ID, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all := make([]object, len(got.Items))
	for i, c := range got.Items {
		all[i] = x.cluster(c)
	}
	return representAll[oas.Cluster](all)
}

// ClustersGetCluster has five fields more than the list, as the page's examples have
// them. They are for whoever may manage the cluster, which every member may.
func (s *service) ClustersGetCluster(ctx context.Context, params oas.ClustersGetClusterParams) (*oas.Cluster, error) {
	x := exchangeFrom(ctx)
	c, err := s.cluster(ctx, params.ClusterID)
	if err != nil {
		return nil, err
	}
	o := x.cluster(c)
	o["hosted_git_mirror_enabled"], o["hosted_container_cache_enabled"], o["agent_tracing_service_uuid"] = false, false, nil
	// "a cluster must always have a default cache registry", which is made with it.
	registry := ids.UUID(c.CreatedAt, c.ID, 1)
	o["default_cache_registry_uuid"] = registry
	o["default_cache_registry_url"] = x.clusterURL(c.UUID) + "/cache-registries/" + registry
	return represent[oas.Cluster](o)
}

func (s *service) QueuesListQueues(ctx context.Context, params oas.QueuesListQueuesParams) ([]oas.Queue, error) {
	x := exchangeFrom(ctx)
	c, err := s.cluster(ctx, params.ClusterID)
	if err != nil {
		return nil, err
	}
	p := x.page()
	got, err := s.read.Pipelines.Queues(ctx, c.ID, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all := make([]object, len(got.Items))
	for i, q := range got.Items {
		all[i] = x.queue(c, q)
	}
	return representAll[oas.Queue](all)
}

func (s *service) QueuesGetQueue(ctx context.Context, params oas.QueuesGetQueueParams) (*oas.Queue, error) {
	c, q, err := s.queue(ctx, params.ClusterID, params.QueueID)
	if err != nil {
		return nil, err
	}
	return represent[oas.Queue](exchangeFrom(ctx).queue(c, q))
}

func (s *service) QueuesCreateQueue(ctx context.Context, params oas.QueuesCreateQueueParams) (*oas.Queue, error) {
	x := exchangeFrom(ctx)
	c, err := s.cluster(ctx, params.ClusterID)
	if err != nil {
		return nil, err
	}
	var in struct {
		Key                string              `json:"key"`
		Description        *string             `json:"description"`
		RetryAgentAffinity pipedomain.Affinity `json:"retry_agent_affinity"`
		UseGitHubAppToken  bool                `json:"use_github_app_token"`
	}
	if err := x.body(&in, reading{unmodelled: []string{"hostedAgents"}}); err != nil {
		return nil, err
	}
	taken, err := s.read.Pipelines.HasQueue(ctx, c.ID, in.Key)
	if err != nil {
		return nil, fmt.Errorf("a queue's key: %w", err)
	}
	made := pipedomain.QueueCreated{
		Organization: x.token.Organization.Slug, Cluster: c.Name, Key: in.Key, Description: in.Description, RetryAgentAffinity: in.RetryAgentAffinity,
	}
	faults := faultsOf(made.Refusals(taken))
	if in.UseGitHubAppToken {
		faults = append(faults, fault{"use_github_app_token", "it needs a connection to a GitHub App, which the twin doesn't model", true})
	}
	if len(faults) > 0 {
		return nil, x.refuse(faults)
	}
	ev, err := s.append(ctx, made)
	if err != nil {
		return nil, err
	}
	return s.answerQueue(ctx, c, ids.UUID(ev.At, ev.Seq, 0))
}

func (s *service) QueuesPauseQueue(ctx context.Context, params oas.QueuesPauseQueueParams) (*oas.Queue, error) {
	x := exchangeFrom(ctx)
	c, q, err := s.queue(ctx, params.ClusterID, params.QueueID)
	if err != nil {
		return nil, err
	}
	// The page's table has the one, and its example sends the other (K21).
	var in struct {
		Note               *string `json:"note"`
		DispatchPausedNote *string `json:"dispatch_paused_note"`
	}
	if err := x.body(&in, reading{}); err != nil {
		return nil, err
	}
	if in.Note != nil && in.DispatchPausedNote != nil {
		return nil, x.notImplemented("both `note` and `dispatch_paused_note`")
	}
	if in.Note == nil {
		in.Note = in.DispatchPausedNote
	}
	if q.Paused != nil {
		return nil, x.fail(http.StatusUnprocessableEntity, "Cluster queue is already paused")
	}
	if _, err := s.append(ctx, pipedomain.QueueDispatchPaused{Organization: x.token.Organization.Slug, Cluster: c.Name, Queue: q.Key, Note: in.Note}); err != nil {
		return nil, err
	}
	return s.answerQueue(ctx, c, q.UUID)
}

func (s *service) QueuesResumeQueue(ctx context.Context, params oas.QueuesResumeQueueParams) (*oas.Queue, error) {
	x := exchangeFrom(ctx)
	c, q, err := s.queue(ctx, params.ClusterID, params.QueueID)
	if err != nil {
		return nil, err
	}
	if q.Paused == nil {
		return nil, x.fail(http.StatusUnprocessableEntity, "Cluster queue is not paused")
	}
	if _, err := s.append(ctx, pipedomain.QueueDispatchResumed{Organization: x.token.Organization.Slug, Cluster: c.Name, Queue: q.Key}); err != nil {
		return nil, err
	}
	return s.answerQueue(ctx, c, q.UUID)
}

// append appends an event by the token's user.
func (s *service) append(ctx context.Context, p eventlog.Payload) (eventlog.Event, error) {
	ev, err := s.writer.Append(exchangeFrom(ctx).token.User.Email, p)
	if err != nil {
		return ev, fmt.Errorf("append: %w", err)
	}
	return ev, nil
}

// cluster is the token's organisation's cluster with an ID, or the 404.
func (s *service) cluster(ctx context.Context, uuid string) (pipeproj.Cluster, error) {
	x := exchangeFrom(ctx)
	c, err := s.read.Pipelines.Cluster(ctx, x.token.Organization.ID, uuid)
	return c, x.found(err, msgNoCluster)
}

func (s *service) queue(ctx context.Context, cluster, uuid string) (pipeproj.Cluster, pipeproj.Queue, error) {
	c, err := s.cluster(ctx, cluster)
	if err != nil {
		return c, pipeproj.Queue{}, err
	}
	q, err := s.read.Pipelines.Queue(ctx, c.ID, uuid)
	return c, q, exchangeFrom(ctx).found(err, msgNoQueue)
}

func (s *service) answerQueue(ctx context.Context, c pipeproj.Cluster, uuid string) (*oas.Queue, error) {
	q, err := s.read.Pipelines.Queue(ctx, c.ID, uuid)
	if err != nil {
		return nil, fmt.Errorf("read it back: %w", err)
	}
	return represent[oas.Queue](exchangeFrom(ctx).queue(c, q))
}

func (x *exchange) clusterURL(uuid string) string {
	return x.api + "/v2/organizations/" + x.token.Organization.Slug + "/clusters/" + uuid
}

func (x *exchange) cluster(c pipeproj.Cluster) object {
	url := x.clusterURL(c.UUID)
	o := object{
		"id": c.UUID, "graphql_id": ids.GraphQL(ids.Cluster, c.UUID), "default_queue_id": c.DefaultQueue,
		"name": c.Name, "description": c.Description, "emoji": c.Emoji, "color": c.Color,
		"restrict_job_reprioritization": false,
		// None can be told of yet.
		"maintainers": object{"users": []object{}, "teams": []object{}},
		"url":         url, "web_url": web + "organizations/" + x.token.Organization.Slug + "/clusters/" + c.UUID,
		"queues_url": url + "/queues", "default_queue_url": nil,
		"created_at": millis(c.CreatedAt), "created_by": user(c.CreatedBy),
	}
	if c.DefaultQueue != nil {
		o["default_queue_url"] = url + "/queues/" + *c.DefaultQueue
	}
	return o
}

func (x *exchange) queue(c pipeproj.Cluster, q pipeproj.Queue) object {
	url := x.clusterURL(c.UUID)
	o := object{
		"id": q.UUID, "graphql_id": ids.GraphQL(ids.Queue, q.UUID), "key": q.Key, "description": q.Description,
		"url": url + "/queues/" + q.UUID, "cluster_url": url,
		"web_url":              web + "organizations/" + x.token.Organization.Slug + "/clusters/" + c.UUID + "/queues/" + q.UUID,
		"retry_agent_affinity": q.RetryAgentAffinity, "use_github_app_token": false,
		"dispatch_paused": false, "dispatch_paused_by": nil, "dispatch_paused_at": nil, "dispatch_paused_note": nil,
		"created_at": millis(q.CreatedAt), "created_by": user(q.CreatedBy),
	}
	if q.Paused != nil {
		o["dispatch_paused"], o["dispatch_paused_by"] = true, user(q.Paused.By)
		o["dispatch_paused_at"], o["dispatch_paused_note"] = millis(q.Paused.At), q.Paused.Note
	}
	return o
}

func faultsOf(refusals []pipedomain.Refusal) []fault {
	out := make([]fault, len(refusals))
	for i, r := range refusals {
		out[i] = fault(r)
	}
	return out
}
