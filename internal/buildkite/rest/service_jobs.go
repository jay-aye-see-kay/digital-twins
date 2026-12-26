package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// jobStates are what REST has of a job, and a list of jobs can be asked for by.
func jobStates() []string {
	return []string{
		"pending", "waiting", "waiting_failed", "blocked", "blocked_failed", "unblocked", "unblocked_failed", "scheduled", "assigned", "accepted", "running",
		"passed", "failed", "timed_out", "timing_out", "canceled", "canceling", "skipped", "broken", "expired", "limited",
	}
}

// JobsListJobs has a cursor, where the other lists have pages, and refuses what isn't
// one: "Invalid state, per_page, or cursor value", in words of the twin's.
func (s *service) JobsListJobs(ctx context.Context, params oas.JobsListJobsParams) (*oas.JobList, error) {
	x := exchangeFrom(ctx)
	p, b, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	f := buildproj.JobFilter{States: x.anyOf("state"), Key: x.query.Get("step_key")}
	for _, state := range f.States {
		if !slices.Contains(jobStates(), state) {
			return nil, x.fail(http.StatusBadRequest, "Invalid state: "+state)
		}
	}
	// No job has been retried yet, so there are none to leave out.
	if _, err := x.flag("include_retried_jobs", true); err != nil {
		return nil, err
	}
	window, err := x.window()
	if err != nil {
		return nil, err
	}
	var got projection.Paged[buildproj.Job]
	if x.query.Get("group_key") == "" { // "If the key does not match any group step … an empty list", and there are no groups
		got, err = s.Read.Builds.Jobs(ctx, b.ID, f, window)
	}
	switch {
	case errors.Is(err, projection.ErrCursor):
		return nil, x.fail(http.StatusBadRequest, "Invalid cursor")
	case err != nil:
		return nil, fmt.Errorf("list: %w", err)
	}
	agents, err := s.agentsOf(ctx, got.Items)
	if err != nil {
		return nil, err
	}
	at, items := x.buildAddress(p, b), make([]object, len(got.Items))
	for i, j := range got.Items {
		items[i] = x.job(at, j, agents)
	}
	x.query.Set("per_page", strconv.Itoa(window.Size))
	links := object{"self": x.address(x.query)}
	if got.HasNext {
		x.query.Del("before")
		x.query.Set("after", got.EndCursor)
		links["next"] = x.address(x.query)
	}
	return represent[oas.JobList](object{"items": items, "links": links})
}

// address is the request's with another query.
func (x *exchange) address(query url.Values) string { return x.api + x.path + "?" + query.Encode() }

// window is the part of a list with a cursor that a request asks for.
func (x *exchange) window() (projection.PageArgs, error) {
	w := projection.PageArgs{Size: defaultPerPage, After: x.query.Get("after"), Before: x.query.Get("before")}
	if text := x.query.Get("per_page"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 || n > maxPerPage {
			return w, x.fail(http.StatusBadRequest, "Invalid per_page: "+text)
		}
		w.Size = n
	}
	if w.After != "" && w.Before != "" {
		return w, x.fail(http.StatusBadRequest, "after and before are mutually exclusive")
	}
	w.Backward = w.Before != ""
	return w, nil
}

func (s *service) JobsGetJob(ctx context.Context, _ oas.JobsGetJobParams) (*oas.Job, error) {
	return s.answerJob(ctx)
}

func (s *service) JobsGetJobInBuild(ctx context.Context, _ oas.JobsGetJobInBuildParams) (*oas.Job, error) {
	return s.answerJob(ctx)
}

func (s *service) answerJob(ctx context.Context) (*oas.Job, error) {
	at, err := s.job(ctx)
	if err != nil {
		return nil, err
	}
	agents, err := s.agentsOf(ctx, []buildproj.Job{at.job})
	if err != nil {
		return nil, err
	}
	return represent[oas.Job](exchangeFrom(ctx).job(at.address, at.job, agents))
}

// located is a job with what it is of.
type located struct {
	address

	pipeline pipeproj.Pipeline
	build    buildproj.Build
	job      buildproj.Job
}

// ref is how an event names the job.
func (l located) ref(organization string) builddomain.JobRef {
	return builddomain.JobRef{BuildRef: builddomain.BuildRef{Organization: organization, Pipeline: l.pipeline.Slug, Build: l.build.Number}, Job: &l.job.Number}
}

// job is the job of the path, by either of its addresses, or a 404: that of the
// organisation, or that of a build, whose it has to be.
func (s *service) job(ctx context.Context) (located, error) {
	x := exchangeFrom(ctx)
	id, _ := x.op.param("job.id", x.path)
	var (
		l   located
		err error
	)
	slug, ofBuild := x.op.param("pipeline.slug", x.path)
	if ofBuild {
		number, _ := x.op.param("build.number", x.path)
		if l.pipeline, l.build, err = s.build(ctx, slug, number); err != nil {
			return l, err
		}
	}
	if l.job, err = s.Read.Builds.Job(ctx, x.token.Organization.ID, id); err != nil {
		return l, x.found(err, msgNoJob)
	}
	if ofBuild {
		if l.job.BuildID != l.build.ID {
			return l, x.fail(http.StatusNotFound, msgNoJob)
		}
	} else if l.pipeline, l.build, err = s.whole(ctx, l.job.BuildID); err != nil {
		return l, err
	}
	l.address = x.buildAddress(l.pipeline, l.build)
	return l, nil
}

// whole is a build by its ID, and its pipeline.
func (s *service) whole(ctx context.Context, id int64) (pipeproj.Pipeline, buildproj.Build, error) {
	b, err := s.Read.Builds.ByID(ctx, id)
	if err != nil {
		return pipeproj.Pipeline{}, b, fmt.Errorf("a job's build: %w", err)
	}
	all, err := s.Read.Pipelines.ByID(ctx, []int64{b.PipelineID})
	if err != nil {
		return pipeproj.Pipeline{}, b, fmt.Errorf("a job's pipeline: %w", err)
	}
	return all[b.PipelineID], b, nil
}

// command is the job of the path if it is a command's, which alone has a log, artifacts
// and an environment.
func (s *service) command(ctx context.Context) (located, error) {
	l, err := s.job(ctx)
	if err == nil && l.job.Kind != steps.KindCommand {
		return l, exchangeFrom(ctx).notImplemented("a " + string(l.job.Kind) + " step's job has no such thing, and no page says what is answered")
	}
	return l, err
}

// job is a job as REST shows it: a command's as the page's examples of one, a block's
// and an input's as its example of an unblocked one, and a wait's, which no page
// shows, with what every job has.
func (x *exchange) job(at address, j buildproj.Job, agents map[int64]buildproj.Agent) object {
	page := at.web + "#" + j.UUID
	o := object{"id": j.UUID, "graphql_id": ids.GraphQL(ids.Job, j.UUID), "step_key": j.Key, "state": j.REST, "web_url": nil}
	switch j.Kind {
	case steps.KindWait:
		o["type"] = "waiter"
		return o
	case steps.KindBlock, steps.KindInput:
		o["type"], o["unblockable"], o["unblock_url"] = "manual", j.Unblockable, page
		if j.Label != nil {
			o["label"] = *j.Label
		}
		return o
	case steps.KindCommand:
	}
	api := at.api + "/jobs/" + j.UUID
	o["type"], o["name"], o["step"] = "script", j.Label, object{"id": j.StepUUID, "signature": nil}
	o["priority"], o["agent_query_rules"] = object{"number": j.Priority}, j.Agents
	o["build_url"], o["web_url"], o["log_url"], o["raw_log_url"], o["artifacts_url"] = at.api, page, api+"/log", api+"/log.txt", api+"/artifacts"
	o["command"], o["artifact_paths"], o["soft_failed"] = j.Command, j.ArtifactPaths, j.SoftFailed
	o["exit_status"], o["signal"], o["signal_reason"], o["broken_reason"] = j.ExitStatus, j.Signal, j.SignalReason, nil
	if j.State == jobs.Broken {
		o["broken_reason"] = j.SkipReason // null for one with no reason (believed; K35)
	}
	if j.Agent != nil {
		o["agent"] = x.agentOfJob(agents[*j.Agent])
	} else if !j.Taken { // of one that the harness took, nobody said by whom, so nothing is said
		o["agent"] = nil
	}
	o["created_at"], o["scheduled_at"], o["runnable_at"] = millis(j.CreatedAt), millis(j.CreatedAt), maybeMillis(j.RunnableAt)
	o["started_at"], o["finished_at"], o["expired_at"], o["concurrency_wait_time_ms"] = maybeMillis(j.StartedAt), maybeMillis(j.FinishedAt), nil, nil
	// Nothing retries a job, or makes several of a step, yet.
	o["retried"], o["retried_in_job_id"], o["retries_count"], o["retry_source"], o["retry_type"], o["retried_by"] = false, nil, nil, nil, nil, nil
	o["parallel_group_index"], o["parallel_group_total"], o["matrix"] = nil, nil, nil
	o["cluster_id"], o["cluster_url"], o["cluster_queue_id"], o["cluster_queue_url"] = j.Cluster, nil, j.Queue, nil
	if j.Cluster != nil {
		o["cluster_url"] = x.clusterURL(*j.Cluster)
		if j.Queue != nil {
			o["cluster_queue_url"] = x.clusterURL(*j.Cluster) + "/queues/" + *j.Queue
		}
	}
	return o
}

// pipelineSummary is a pipeline as a build has it, and the part of its own body that
// needs nothing read from its steps.
func (x *exchange) pipelineSummary(p pipeproj.Pipeline, counts buildproj.Counts) object {
	url := x.pipelineURL(p)
	return object{
		"id": p.UUID, "graphql_id": ids.GraphQL(ids.Pipeline, p.UUID), "url": url, "web_url": web + x.token.Organization.Slug + "/" + p.Slug,
		"name": p.Name, "slug": p.Slug, "repository": p.Repository, "branch_configuration": p.BranchConfiguration, "default_branch": p.DefaultBranch,
		"provider":                  x.provider(p),
		"skip_queued_branch_builds": p.SkipQueuedBranchBuilds, "skip_queued_branch_builds_filter": p.SkipQueuedBranchBuildsFilter,
		"cancel_running_branch_builds": p.CancelRunningBranchBuilds, "cancel_running_branch_builds_filter": p.CancelRunningBranchBuildsFilter,
		"builds_url": url + "/builds", "badge_url": "https://badge.buildkite.com/" + ids.Secret(p.ID, "badge") + ".svg", "created_at": millis(p.CreatedAt),
		"scheduled_builds_count": counts.ScheduledBuilds, "running_builds_count": counts.RunningBuilds,
		"scheduled_jobs_count": counts.ScheduledJobs, "running_jobs_count": counts.RunningJobs,
		// "Number of jobs waiting for agents", which are those that are scheduled (K34).
		"waiting_jobs_count": counts.ScheduledJobs,
	}
}
