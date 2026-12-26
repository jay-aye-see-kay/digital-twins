package rest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/buildproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
)

// BuildsListBuilds lists the builds of what the token reaches, which is its
// organisation.
func (s *service) BuildsListBuilds(ctx context.Context) ([]oas.Build, error) {
	return s.listBuilds(ctx, buildproj.Filter{})
}

func (s *service) BuildsListBuildsForOrganization(ctx context.Context, _ oas.BuildsListBuildsForOrganizationParams) ([]oas.Build, error) {
	return s.listBuilds(ctx, buildproj.Filter{})
}

func (s *service) BuildsListBuildsForPipeline(ctx context.Context, params oas.BuildsListBuildsForPipelineParams) ([]oas.Build, error) {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	return s.listBuilds(ctx, buildproj.Filter{Pipeline: p.ID})
}

func (s *service) listBuilds(ctx context.Context, f buildproj.Filter) ([]oas.Build, error) {
	x := exchangeFrom(ctx)
	if err := x.buildFilter(&f); err != nil {
		return nil, err
	}
	with, err := x.buildParts()
	if err != nil {
		return nil, err
	}
	with.atWork = f.AtWork
	p := x.page()
	got, err := s.Read.Builds.Builds(ctx, x.token.Organization.ID, f, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all, err := s.builds(ctx, got.Items, with)
	if err != nil {
		return nil, err
	}
	return representAll[oas.Build](all)
}

// buildStates are what a list of builds can be asked for by.
func buildStates() []string {
	return []string{"creating", "scheduled", "running", "passed", "failing", "failed", "blocked", "canceling", "canceled", "skipped", "not_run", "finished"}
}

// buildFilter reads what a list of builds is narrowed by. A state is the build's own,
// so one that is blocked is found as that, and not as what REST shows of it
// (believed; K36). No page says what a value that can't be is answered with.
func (x *exchange) buildFilter(f *buildproj.Filter) error {
	f.Branches, f.Commits, f.Creator = x.anyOf("branch"), x.anyOf("commit"), x.query.Get("creator")
	for _, state := range x.anyOf("state") {
		if !slices.Contains(buildStates(), state) {
			return x.notImplemented("the state `" + state + "`, which no page has")
		}
		f.States = append(f.States, state)
		if state == "finished" { // "a shortcut to automatically search for"
			f.States = append(f.States, string(jobs.BuildPassed), string(jobs.BuildFailed), string(jobs.BuildBlocked), string(jobs.BuildCanceled))
		}
	}
	for _, bound := range []struct {
		name string
		to   **time.Time
	}{{"created_from", &f.CreatedFrom}, {"created_to", &f.CreatedTo}, {"finished_from", &f.FinishedFrom}} {
		text := x.query.Get(bound.name)
		if text == "" {
			continue
		}
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return x.notImplemented("a `" + bound.name + "` that isn't a time such as 2025-01-08T23:22:05Z")
		}
		*bound.to = &at
	}
	for name, values := range x.query {
		if key, ok := strings.CutPrefix(name, "meta_data["); ok && strings.HasSuffix(key, "]") {
			if f.MetaData == nil {
				f.MetaData = map[string]string{}
			}
			f.MetaData[strings.TrimSuffix(key, "]")] = values[len(values)-1]
		}
	}
	paused, err := x.flag("include_paused", true)
	f.AtWork = !paused
	return err
}

// anyOf is each value that the query has for a name, given once or, as Rails has a
// list, with [] after it.
func (x *exchange) anyOf(name string) []string {
	all := slices.Concat(x.query[name], x.query[name+"[]"])
	return slices.DeleteFunc(all, func(v string) bool { return v == "" })
}

// flag is a parameter that is true or false.
func (x *exchange) flag(name string, otherwise bool) (bool, error) {
	switch x.query.Get(name) {
	case "":
		return otherwise, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, x.notImplemented("a `" + name + "` that is neither true nor false")
}

// parts is what of a build is shown.
type parts struct {
	jobs, pipeline bool
	// jobStates are those of the jobs shown, or none for all.
	jobStates []string
	atWork    bool // jobs of a paused queue are left out
	retried   bool // those that were retried are shown too
	counts    bool // of the jobs' states
}

// buildParts reads what a build is shown without. "You'll see only the most recently run
// job for each step", unless it is asked for the others.
func (x *exchange) buildParts() (parts, error) {
	without, err := x.flag("exclude_jobs", false)
	withoutPipeline, err2 := x.flag("exclude_pipeline", false)
	retried, err3 := x.flag("include_retried_jobs", false)
	return parts{jobs: !without, pipeline: !withoutPipeline, retried: retried}, errors.Join(err, err2, err3)
}

func (s *service) BuildsGetBuild(ctx context.Context, params oas.BuildsGetBuildParams) (*oas.Build, error) {
	x := exchangeFrom(ctx)
	_, b, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	with, err := x.buildParts()
	if err != nil {
		return nil, err
	}
	if engine, err := x.flag("include_test_engine", false); err != nil || engine {
		return nil, errors.Join(err, x.notImplemented("Test Engine"))
	}
	with.jobStates, with.counts = x.anyOf("job_states"), true
	for _, state := range with.jobStates {
		if !slices.Contains(jobStates(), state) {
			return nil, x.notImplemented("the job state `" + state + "`, which no page has")
		}
	}
	return s.answerBuild(ctx, b, with)
}

// buildRequest is the body of a build's creation.
type buildRequest struct {
	Commit   string  `json:"commit"`
	Branch   string  `json:"branch"`
	Message  *string `json:"message"`
	Clean    bool    `json:"clean_checkout"`
	Ignore   bool    `json:"ignore_pipeline_branch_filters"`
	Env      kept    `json:"env"`
	MetaData kept    `json:"meta_data"`
	Author   *struct {
		Name  *string `json:"name"`
		Email *string `json:"email"`
	} `json:"author"`
}

// kept is an object that the description takes with anything in it.
type kept map[string]json.RawMessage

// texts are the values as texts, which environment variables and meta-data are: a
// number and a flag as they are written (believed; K37). What has no such text is the
// twin's to refuse.
func (k kept) texts(field string) (map[string]string, []fault) {
	var faults []fault
	out := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(k)) {
		var v any
		if err := json.Unmarshal(k[name], &v); err != nil {
			v = nil // it was read as JSON before
		}
		switch v := v.(type) {
		case string:
			out[name] = v
		case float64, bool:
			out[name] = string(k[name])
		default:
			faults = append(faults, fault{within(field, name), "no page says what becomes of null, a list or an object", true})
		}
	}
	return out, faults
}

func (s *service) BuildsCreateBuild(ctx context.Context, params oas.BuildsCreateBuildParams) (*oas.Build, error) {
	x := exchangeFrom(ctx)
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	var in buildRequest
	// What a build shows of a pull request, no page does (K20).
	if err := x.body(&in, reading{unmodelled: []string{"pull_request_base_branch", "pull_request_id", "pull_request_labels", "pull_request_repository"}}); err != nil {
		return nil, err
	}
	made := builddomain.BuildCreated{
		Organization: x.token.Organization.Slug, Pipeline: p.Slug, Commit: in.Commit, Branch: in.Branch, Message: in.Message,
		CleanCheckout: in.Clean, IgnoreFilters: in.Ignore,
	}
	env, faults := in.Env.texts("env")
	metaData, more := in.MetaData.texts("meta_data")
	made.Env, made.MetaData = env, metaData
	faults = append(faults, more...)
	// Buildkite's own Go client, and bk with it, send an empty author with every build that
	// has none, so one is as none (believed).
	if in.Author != nil && (in.Author.Name != nil || in.Author.Email != nil) {
		author, f, err := s.author(ctx, in.Author.Name, in.Author.Email)
		if err != nil {
			return nil, err
		}
		made.Author, faults = author, append(faults, f...)
	}
	buildable, err := s.Read.Pipelines.Buildable(ctx, p.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	var earlier []string
	if buildable.Replaces() {
		if earlier, err = s.Read.Builds.StatesOf(ctx, p.ID, in.Branch); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
	}
	refusals := made.Refusals(buildable, earlier)
	if code, words := made.Unqualified(buildable, refusals); code != "" {
		return nil, x.failWithCode(http.StatusUnprocessableEntity, code, words)
	}
	if faults = append(faultsOf(refusals), faults...); len(faults) > 0 { // those read here are the twin's own
		return nil, x.refuse(faults)
	}
	ev, err := s.append(ctx, made)
	if err != nil {
		return nil, err
	}
	b, err := s.Read.Builds.ByID(ctx, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("read it back: %w", err)
	}
	return s.answerBuild(ctx, b, parts{jobs: true, pipeline: true})
}

// author is the address of who is to be shown as a build's creator: a member, as the
// answer has an ID, and no page shows it for somebody who has none.
func (s *service) author(ctx context.Context, name, email *string) (string, []fault, error) {
	const unknown = "it isn't a member's, and no page says what a build shows of somebody else"
	if email == nil {
		return "", []fault{{"author.email", "no page says what an author without one is", true}}, nil
	}
	user, err := s.Read.Who.Member(ctx, exchangeFrom(ctx).token.Organization.ID, *email)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return "", []fault{{"author.email", unknown, true}}, nil
	case err != nil:
		return "", nil, fmt.Errorf("a build's author: %w", err)
	case name != nil && *name != user.Name:
		return "", []fault{{"author.name", "it isn't the name of the member with that address, and no page says which is shown", true}}, nil
	case orgdomain.Fold(user.Email) == orgdomain.Fold(exchangeFrom(ctx).token.User.Email):
		return "", nil, nil // "Default value: the user making the API request"
	}
	return user.Email, nil, nil
}

func (s *service) BuildsCancelBuild(ctx context.Context, params oas.BuildsCancelBuildParams) (*oas.Build, error) {
	x := exchangeFrom(ctx)
	p, b, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	if !builddomain.Cancelable(b.REST) { // the page has no words for it
		return nil, x.fail(http.StatusUnprocessableEntity, "Only scheduled, running and failing builds can be canceled")
	}
	ref := builddomain.BuildRef{Organization: x.token.Organization.Slug, Pipeline: p.Slug, Build: b.Number}
	if _, err := s.append(ctx, builddomain.BuildCanceled{BuildRef: ref}); err != nil {
		return nil, err
	}
	if b, err = s.Read.Builds.ByID(ctx, b.ID); err != nil {
		return nil, fmt.Errorf("read it back: %w", err)
	}
	return s.answerBuild(ctx, b, parts{jobs: true, pipeline: true})
}

// build is a pipeline's build with a number, or the 404. A text that isn't a number is
// no build's.
func (s *service) build(ctx context.Context, slug, number string) (pipeproj.Pipeline, buildproj.Build, error) {
	p, err := s.pipeline(ctx, slug)
	if err != nil {
		return p, buildproj.Build{}, err
	}
	x := exchangeFrom(ctx)
	n, err := strconv.Atoi(number)
	if err != nil || strconv.Itoa(n) != number {
		return p, buildproj.Build{}, x.fail(http.StatusNotFound, msgNoBuild)
	}
	b, err := s.Read.Builds.Build(ctx, p.ID, n)
	return p, b, x.found(err, msgNoBuild)
}

func (s *service) answerBuild(ctx context.Context, b buildproj.Build, with parts) (*oas.Build, error) {
	all, err := s.builds(ctx, []buildproj.Build{b}, with)
	if err != nil {
		return nil, err
	}
	return represent[oas.Build](all[0])
}

// builds are the bodies of some builds. What they have in common is read once: their
// pipelines, and all their jobs together.
func (s *service) builds(ctx context.Context, list []buildproj.Build, with parts) ([]object, error) {
	x := exchangeFrom(ctx)
	buildIDs, pipelineIDs := make([]int64, len(list)), []int64{}
	for i, b := range list {
		buildIDs[i] = b.ID
		if !slices.Contains(pipelineIDs, b.PipelineID) {
			pipelineIDs = append(pipelineIDs, b.PipelineID)
		}
	}
	pipelines, err := s.Read.Pipelines.ByID(ctx, pipelineIDs)
	if err != nil {
		return nil, fmt.Errorf("the builds' pipelines: %w", err)
	}
	counts, err := s.Read.Builds.Counts(ctx, pipelineIDs)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	shown := map[int64]object{}
	for id, p := range pipelines {
		shown[id] = x.pipelineSummary(p, counts[id])
	}
	var jobsOf map[int64][]buildproj.Job
	if with.jobs || with.counts {
		if jobsOf, err = s.Read.Builds.JobsOf(ctx, buildIDs, with.atWork, with.retried); err != nil {
			return nil, err //nolint:wrapcheck // it says what it is
		}
	}
	agents, err := s.agentsOf(ctx, slices.Concat(slices.Collect(maps.Values(jobsOf))...))
	if err != nil {
		return nil, err
	}
	all := make([]object, len(list))
	for i, b := range list {
		at := x.buildAddress(pipelines[b.PipelineID], b)
		all[i] = build(at, b)
		if with.pipeline {
			all[i]["pipeline"] = shown[b.PipelineID]
		}
		bodies, states := []object{}, map[string]int{}
		for _, j := range jobsOf[b.ID] {
			states[j.REST]++
			if len(with.jobStates) == 0 || slices.Contains(with.jobStates, j.REST) {
				bodies = append(bodies, x.job(at, j, agents))
			}
		}
		if with.jobs {
			all[i]["jobs"] = bodies
		}
		if with.counts {
			all[i]["job_state_counts"] = object{"total": len(jobsOf[b.ID]), "states": states}
		}
	}
	return all, nil
}

// agentsOf are the agents that have or had some jobs, by their IDs.
func (s *service) agentsOf(ctx context.Context, list []buildproj.Job) (map[int64]buildproj.Agent, error) {
	var ids []int64
	for _, j := range list {
		if j.Agent != nil {
			ids = append(ids, *j.Agent)
		}
	}
	slices.Sort(ids)
	return s.Read.Builds.AgentsByID(ctx, slices.Compact(ids)) //nolint:wrapcheck // it says what it is
}

// address is where a build is, in the API and among Buildkite's pages.
type address struct{ api, web string }

func (x *exchange) buildAddress(p pipeproj.Pipeline, b buildproj.Build) address {
	number := "/builds/" + strconv.Itoa(b.Number)
	return address{api: x.pipelineURL(p) + number, web: web + x.token.Organization.Slug + "/" + p.Slug + number}
}

func build(at address, b buildproj.Build) object {
	o := object{
		"id": b.UUID, "graphql_id": ids.GraphQL(ids.Build, b.UUID), "url": at.api, "web_url": at.web, "number": b.Number,
		"state": b.REST, "blocked": b.State == jobs.BuildBlocked, "cancel_reason": b.CancelReason,
		"message": b.Message, "commit": b.Commit, "branch": b.Branch, "env": b.Env, "source": b.Source, "creator": user(b.Creator),
		"created_at": millis(b.CreatedAt), "scheduled_at": millis(b.CreatedAt), "max_lifetime_at": millis(b.MaxLifetimeAt),
		"started_at": maybeMillis(b.StartedAt), "failing_at": maybeMillis(b.FailingAt), "finished_at": maybeMillis(b.FinishedAt),
		// Every example has these so for a build of no pull request and no merge queue.
		"meta_data": b.MetaData, "pull_request": object{}, "merge_queue": nil, "rebuilt_from": nil,
	}
	if from := b.RebuiltFrom; from != nil {
		sibling := func(of string) string {
			return strings.TrimSuffix(of, strconv.Itoa(b.Number)) + strconv.Itoa(from.Number)
		}
		o["rebuilt_from"] = object{"id": from.UUID, "number": from.Number, "url": sibling(at.api)}
	}
	return o
}

// BuildsRebuildBuild makes a build again. Of what it would do to earlier builds of the
// branch, and what else a build is refused for, it is as any that is asked for.
func (s *service) BuildsRebuildBuild(ctx context.Context, params oas.BuildsRebuildBuildParams) (*oas.Build, error) {
	x := exchangeFrom(ctx)
	p, from, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	buildable, err := s.Read.Pipelines.Buildable(ctx, p.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	if buildable.Configuration, err = s.Read.Builds.Configuration(ctx, from.ID); err != nil {
		return nil, err //nolint:wrapcheck // as above
	}
	var earlier []string
	if buildable.Replaces() {
		if earlier, err = s.Read.Builds.StatesOf(ctx, p.ID, from.Branch); err != nil {
			return nil, err //nolint:wrapcheck // as above
		}
	}
	again := builddomain.BuildCreated{Organization: x.token.Organization.Slug, Pipeline: p.Slug, RebuiltFrom: &from.Number}
	if refusals := again.Rebuilt(builddomain.BuildCreated{Commit: from.Commit, Branch: from.Branch}).Refusals(buildable, earlier); len(refusals) > 0 {
		return nil, x.refuse(faultsOf(refusals))
	}
	ev, err := s.append(ctx, again)
	if err != nil {
		return nil, err
	}
	b, err := s.Read.Builds.ByID(ctx, ev.Seq)
	if err != nil {
		return nil, fmt.Errorf("read it back: %w", err)
	}
	return s.answerBuild(ctx, b, parts{jobs: true, pipeline: true})
}

// failures are what jobs can be retried together for, as the page has them, in its order.
func failures() []string {
	return []string{"canceled", "expired", "failed", "soft_failed", "timed_out"}
}

// failedAs is whether a job is of one of those kinds. Of failed the GraphQL schema says:
// "non-zero exit status not matching soft fail rules, or canceled/expired jobs with no exit
// status".
func failedAs(j buildproj.Job, kind string) bool {
	nonZero := j.ExitStatus != nil && *j.ExitStatus != 0
	switch kind {
	case "failed":
		return !j.SoftFailed && (nonZero || j.ExitStatus == nil && (j.State == jobs.Canceled || j.State == jobs.Expired))
	case "soft_failed":
		return j.SoftFailed && nonZero
	}
	return string(j.State) == kind
}

// BuildsRetryFailedJobsForBuild retries what failed of a build, all at once, but for the
// jobs that their steps don't allow it of (believed).
func (s *service) BuildsRetryFailedJobsForBuild(ctx context.Context, params oas.BuildsRetryFailedJobsForBuildParams) (*oas.Build, error) {
	x := exchangeFrom(ctx)
	p, b, err := s.build(ctx, params.PipelineSlug, params.BuildNumber)
	if err != nil {
		return nil, err
	}
	var in struct {
		States string `json:"states"`
	}
	if err := x.body(&in, reading{}); err != nil {
		return nil, err
	}
	kinds, unknown := kindsOf(in.States)
	switch {
	case slices.Contains(unknown, ""): // no page says what becomes of "failed,"; the words are the twin's
		return nil, x.fail(http.StatusBadRequest, "Invalid states: one of them is empty. Valid states are "+strings.Join(failures(), ", ")+".")
	case len(unknown) > 0:
		return nil, x.fail(http.StatusBadRequest, "Invalid states: "+strings.Join(unknown, ", ")+". Valid states are "+strings.Join(failures(), ", ")+".")
	case s.past(b):
		return nil, x.fail(http.StatusUnprocessableEntity, builddomain.WordsRetryPast)
	case b.Canceled:
		return nil, x.fail(http.StatusUnprocessableEntity, builddomain.WordsRetryCanceled)
	}
	failed, err := s.retriable(ctx, p, b, kinds)
	if err != nil {
		return nil, err
	}
	if len(failed) > 0 {
		ref := builddomain.BuildRef{Organization: x.token.Organization.Slug, Pipeline: p.Slug, Build: b.Number}
		if _, err := s.append(ctx, builddomain.JobsRetried{BuildRef: ref, Jobs: failed}); err != nil {
			return nil, err
		}
		if b, err = s.Read.Builds.ByID(ctx, b.ID); err != nil {
			return nil, fmt.Errorf("read it back: %w", err)
		}
	}
	bodies, err := s.builds(ctx, []buildproj.Build{b}, parts{jobs: true, pipeline: true})
	if err != nil {
		return nil, err
	}
	bodies[0]["retried_jobs_count"] = len(failed)
	return represent[oas.Build](bodies[0])
}

// kindsOf reads a list of failures: all of them if "this property is omitted (or its value
// is empty)". unknown are those that aren't any.
func kindsOf(text string) (kinds, unknown []string) {
	if strings.TrimSpace(text) == "" {
		return failures(), nil
	}
	for kind := range strings.SplitSeq(text, ",") {
		if kind = strings.TrimSpace(kind); !slices.Contains(failures(), kind) {
			unknown = append(unknown, kind)
		}
		kinds = append(kinds, kind)
	}
	return kinds, unknown
}

// retriable are the numbers of a build's jobs that failed in some of these ways and can be
// retried.
func (s *service) retriable(ctx context.Context, p pipeproj.Pipeline, b buildproj.Build, kinds []string) ([]int, error) {
	all, err := s.Read.Builds.JobsOf(ctx, []int64{b.ID}, false, false)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	var out []int
	for _, j := range all[b.ID] {
		if !slices.ContainsFunc(kinds, func(kind string) bool { return failedAs(j, kind) }) {
			continue
		}
		facts := s.facts(located{pipeline: p, build: b, job: j})
		facts.Jobs += len(out)
		if why := facts.QuotaRefusal(); why != nil {
			return nil, exchangeFrom(ctx).fail(why.Status, why.Words)
		}
		if facts.RetryRefusal() == nil {
			out = append(out, j.Number)
		}
	}
	return out, nil
}

// past is whether a build has reached its maximum lifetime, over or not.
func (s *service) past(b buildproj.Build) bool { return !s.Clock.Now().Before(b.MaxLifetimeAt) }
