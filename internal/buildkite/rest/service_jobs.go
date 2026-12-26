package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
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
	retried, err := x.flag("include_retried_jobs", true)
	if err != nil {
		return nil, err
	}
	f.Latest = !retried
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
	return represent[oas.JobList](object{"items": items, "links": x.links(window.Size, got.HasNext, got.EndCursor)})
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
	return s.showJob(ctx, at)
}

func (s *service) showJob(ctx context.Context, at located) (*oas.Job, error) {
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
	return builddomain.JobRef{Organization: organization, Pipeline: l.pipeline.Slug, Build: l.build.Number, Job: &l.job.Number}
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
		if l, ok, err := s.jobOfBuildID(ctx, slug, number, id); ok || err != nil {
			return l, err
		}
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

// jobOfBuildID is the job of a log's address whose build is named by its ID and not by its
// number, and whether it is one. bk asks for the logs of a build that it downloads so
// (3.78.0), so Buildkite has to be answering it, though the pages have the number alone
// (believed; K70). No other address is known to take one: the pages of builds and of
// artifacts say that theirs need the number.
func (s *service) jobOfBuildID(ctx context.Context, slug, build, job string) (l located, ok bool, err error) {
	x := exchangeFrom(ctx)
	if _, err := strconv.Atoi(build); err == nil || !strings.HasPrefix(x.op.id, "jobs/get-job-log") {
		return l, false, nil
	}
	if l.job, err = s.Read.Builds.Job(ctx, x.token.Organization.ID, job); err != nil {
		if errors.Is(err, orgproj.ErrNotFound) { // whether for the build or the job is said by who looks further
			err = nil
		}
		return located{}, false, err
	}
	if l.pipeline, l.build, err = s.whole(ctx, l.job.BuildID); err != nil {
		return located{}, false, err
	}
	l.address = x.buildAddress(l.pipeline, l.build)
	return l, l.build.UUID == build && l.pipeline.Slug == slug, nil
}

// facts are what decides what can be done with a job now.
func (s *service) facts(l located) builddomain.JobFacts {
	return builddomain.JobFacts{
		Kind: l.job.Kind, State: l.job.State, Exit: l.job.ExitStatus, Unblockable: l.job.Unblockable, Retried: l.job.RetriedIn != nil, Manual: l.job.Manual,
		BuildCanceled: l.build.Canceled, Past: s.past(l.build), Jobs: l.build.JobsMade,
	}
}

// change does something to the job of the path, unless it can't be done, and answers with
// the job as it then is or, of one that is retried, with the job that is made.
func (s *service) change(ctx context.Context, refusal func(builddomain.JobFacts) *builddomain.JobRefusal, event func(located) (eventlog.Payload, error)) (*oas.Job, error) {
	x := exchangeFrom(ctx)
	l, err := s.job(ctx)
	if err != nil {
		return nil, err
	}
	if why := refusal(s.facts(l)); why != nil {
		return nil, x.fail(why.Status, why.Words)
	}
	p, err := event(l)
	if err != nil {
		return nil, err
	}
	if _, err := s.append(ctx, p); err != nil {
		return nil, err
	}
	if l.job, err = s.Read.Builds.JobByID(ctx, l.job.ID); err == nil && p.EventType() == builddomain.TypeJobRetried {
		l.job, err = s.Read.Builds.Job(ctx, x.token.Organization.ID, *l.job.RetriedIn)
	}
	if err != nil {
		return nil, fmt.Errorf("read it back: %w", err)
	}
	return s.showJob(ctx, l)
}

func (s *service) JobsRetryJob(ctx context.Context, _ oas.JobsRetryJobParams) (*oas.Job, error) {
	return s.retry(ctx)
}

func (s *service) JobsRetryJobInBuild(ctx context.Context, _ oas.JobsRetryJobInBuildParams) (*oas.Job, error) {
	return s.retry(ctx)
}

func (s *service) retry(ctx context.Context) (*oas.Job, error) {
	return s.change(ctx, builddomain.JobFacts.RetryRefusal, func(l located) (eventlog.Payload, error) {
		return builddomain.JobRetried{JobRef: l.ref(exchangeFrom(ctx).token.Organization.Slug)}, nil
	})
}

func (s *service) JobsCancelJob(ctx context.Context, _ oas.JobsCancelJobParams) (*oas.Job, error) {
	return s.cancelJob(ctx)
}

func (s *service) JobsCancelJobInBuild(ctx context.Context, _ oas.JobsCancelJobInBuildParams) (*oas.Job, error) {
	return s.cancelJob(ctx)
}

func (s *service) cancelJob(ctx context.Context) (*oas.Job, error) {
	return s.change(ctx, builddomain.JobFacts.CancelRefusal, func(l located) (eventlog.Payload, error) {
		return builddomain.JobCanceled{JobRef: l.ref(exchangeFrom(ctx).token.Organization.Slug)}, nil
	})
}

func (s *service) JobsUnblockJob(ctx context.Context, _ oas.JobsUnblockJobParams) (*oas.Job, error) {
	return s.unblock(ctx)
}

func (s *service) JobsUnblockJobInBuild(ctx context.Context, _ oas.JobsUnblockJobInBuildParams) (*oas.Job, error) {
	return s.unblock(ctx)
}

func (s *service) unblock(ctx context.Context) (*oas.Job, error) {
	x := exchangeFrom(ctx)
	return s.change(ctx, builddomain.JobFacts.UnblockRefusal, func(l located) (eventlog.Payload, error) {
		var in struct {
			Unblocker string `json:"unblocker"`
			Fields    kept   `json:"fields"`
		}
		if err := x.body(&in, reading{}); err != nil {
			return nil, err
		}
		p := builddomain.JobUnblocked{JobRef: l.ref(x.token.Organization.Slug)}
		if in.Unblocker != "" {
			who, err := s.Read.Who.MemberByID(ctx, x.token.Organization.ID, in.Unblocker)
			if err != nil {
				if errors.Is(err, orgproj.ErrNotFound) {
					return nil, x.fail(http.StatusUnprocessableEntity, "Unblocker is not a valid user id for this organization")
				}
				return nil, fmt.Errorf("an unblocker: %w", err)
			}
			if who.ID != x.token.User.ID { // "Default value: the user making the API request"
				p.Unblocker = who.Email
			}
		}
		given, faults := in.Fields.chosen(l.job.Fields).texts("fields")
		if len(given) > 0 {
			p.Fields = given
		}
		if len(faults) == 0 { // or a value that was refused would be missing
			_, refusals := builddomain.FillFields(l.job.Fields, given)
			faults = faultsOf(refusals)
		}
		if len(faults) > 0 {
			return nil, x.refuse(faults)
		}
		return p, nil
	})
}

// chosen are the values with each list of texts, for a choice of several, as the text that
// is kept of it: "delimited in the meta-data field by a newline". That the API takes a list
// is believed.
func (k kept) chosen(fields []steps.Field) kept {
	out := maps.Clone(k)
	for _, f := range fields {
		var several []string
		if f.Multiple && json.Unmarshal(k[f.Key], &several) == nil && several != nil {
			out[f.Key], _ = json.Marshal(strings.Join(several, "\n")) //nolint:errchkjson // a text always does
		}
	}
	return out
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
		if j.UnblockedBy != nil && j.UnblockedAt != nil { // the example of one has them, and none has them null
			o["unblocked_by"], o["unblocked_at"] = user(*j.UnblockedBy), millis(*j.UnblockedAt)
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
	o["created_at"], o["scheduled_at"], o["runnable_at"] = millis(j.CreatedAt), millis(j.ScheduledAt), maybeMillis(j.RunnableAt)
	o["started_at"], o["finished_at"], o["expired_at"], o["concurrency_wait_time_ms"] = maybeMillis(j.StartedAt), maybeMillis(j.FinishedAt), nil, nil
	if j.State == jobs.Expired {
		o["expired_at"] = maybeMillis(j.FinishedAt)
	}
	retryFields(o, j)
	// Nothing makes several jobs of a step yet.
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

// retryFields are a job's of its retries. The job that was retried says in which, how and by
// whom, and the retry of which. The examples have the count on the retry, and null on a
// first job (K47).
func retryFields(o object, j buildproj.Job) {
	o["retried"], o["retried_in_job_id"], o["retry_type"], o["retried_by"] = j.RetriedIn != nil, j.RetriedIn, j.RetryType, nil
	if j.RetriedBy != nil {
		o["retried_by"] = user(*j.RetriedBy)
	}
	o["retries_count"], o["retry_source"] = nil, nil
	if j.Source != nil {
		o["retries_count"], o["retry_source"] = j.Attempt, object{"job_id": j.Source.UUID, "retry_type": j.Source.Type}
	}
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
