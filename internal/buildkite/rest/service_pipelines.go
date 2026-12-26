package rest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipeproj"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

// ErrConfiguration means that a pipeline in the projection has a configuration that
// can't be read, which its event's check prevents.
var ErrConfiguration = errors.New("a pipeline's configuration can't be read")

// deliveries is where a pipeline's webhook is, followed by its secret. Buildkite's is
// on a host of its own, and the twin's is on the one it has (K16).
const deliveries = "/deliver/"

func (s *service) PipelinesListPipelines(ctx context.Context, _ oas.PipelinesListPipelinesParams) ([]oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	p := x.page()
	filter := pipeproj.PipelineFilter{Name: x.query.Get("name"), Repository: x.query.Get("repository")}
	got, err := s.read.Pipelines.Pipelines(ctx, x.token.Organization.ID, filter, p.args())
	if err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	x.link(p, got.Total)
	all := make([]object, len(got.Items))
	for i, one := range got.Items {
		if all[i], err = x.pipeline(one); err != nil {
			return nil, err
		}
	}
	return representAll[oas.Pipeline](all)
}

func (s *service) PipelinesGetPipeline(ctx context.Context, params oas.PipelinesGetPipelineParams) (*oas.Pipeline, error) {
	return s.answerPipeline(ctx, params.PipelineSlug)
}

// pipelineRequest is the body of a pipeline's creation and of its update.
type pipelineRequest struct {
	pipedomain.Options

	Name           *string                     `json:"name"`
	Slug           *string                     `json:"slug"`
	ClusterID      pipedomain.Nullable[string] `json:"cluster_id"`
	Repository     *string                     `json:"repository"`
	Configuration  *string                     `json:"configuration"`
	CloneMirrorURL *string                     `json:"clone_mirror_url"`
	Visibility     string                      `json:"visibility"`
}

// faults are what is wrong with the request but isn't the event's to say: a feature
// that an organisation of the twin's doesn't have, and a cluster that isn't there. The
// cluster's name is what an event has for its ID.
func (s *service) faults(ctx context.Context, in pipelineRequest) (faults []fault, cluster pipedomain.Nullable[string], err error) {
	if in.CloneMirrorURL != nil && strings.TrimSpace(*in.CloneMirrorURL) != "" {
		// "Create and update requests reject clone_mirror_url values that are not blank
		// when the feature is disabled", as it is.
		faults = append(faults, fault{Field: "clone_mirror_url", Words: "can't be set, as clone mirrors aren't enabled for this organization"})
	}
	if in.Visibility == "public" {
		faults = append(faults, fault{"visibility", "a public pipeline isn't modelled", true})
	}
	cluster.Given = in.ClusterID.Given
	if in.ClusterID.Value == nil {
		return faults, cluster, nil
	}
	c, err := s.read.Pipelines.Cluster(ctx, exchangeFrom(ctx).token.Organization.ID, *in.ClusterID.Value)
	switch {
	case errors.Is(err, orgproj.ErrNotFound):
		return append(faults, fault{Field: "cluster_id", Words: "is not a cluster of this organization"}), cluster, nil
	case err != nil:
		return nil, cluster, fmt.Errorf("a pipeline's cluster: %w", err)
	}
	cluster.Value = &c.Name
	return faults, cluster, nil
}

// readOnlySettings are "ignored on create and update requests".
func readOnlySettings() []string {
	return []string{"provider_settings.commit_status_paused", "provider_settings.commit_status_error", "provider_settings.commit_status_error_at"}
}

// settings are a request's provider settings without the repository, which only an
// answer has, and a client that sends back what it read has as the pipeline does.
// Another one isn't taken out, and is refused.
func settings(given pipedomain.Settings, repository string) pipedomain.Settings {
	if name, _ := pipedomain.GitHubRepository(repository); given["repository"] == name {
		delete(given, "repository")
	}
	return given
}

func (s *service) PipelinesCreatePipeline(ctx context.Context, _ oas.PipelinesCreatePipelineParams) (*oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	var in pipelineRequest
	// Steps and env are of a pipeline with visual steps, which has no YAML.
	if err := x.body(&in, reading{ignored: readOnlySettings(), unmodelled: []string{"env", "pipeline_template_uuid", "steps", "teams"}}); err != nil {
		return nil, err
	}
	made := pipedomain.PipelineCreated{
		Organization: x.token.Organization.Slug, Name: *in.Name, Slug: in.Slug, Repository: *in.Repository, Options: in.Options,
	}
	made.ProviderSettings = settings(made.ProviderSettings, made.Repository)
	if in.Configuration != nil {
		made.Configuration = *in.Configuration
	}
	faults, cluster, err := s.faults(ctx, in)
	if err != nil {
		return nil, err
	}
	if cluster.Value != nil {
		made.Cluster = *cluster.Value
	}
	taken, err := s.read.Pipelines.Taken(ctx, made.Organization, 0)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	slug, refusals := made.Resolve(taken)
	if faults = append(faultsOf(refusals), faults...); len(faults) > 0 {
		return nil, x.refuse(faults)
	}
	if _, err := s.append(ctx, made); err != nil {
		return nil, err
	}
	return s.answerPipeline(ctx, slug)
}

func (s *service) PipelinesUpdatePipeline(ctx context.Context, params oas.PipelinesUpdatePipelineParams) (*oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	was, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	var in pipelineRequest
	if err := x.body(&in, reading{
		// "For pipelines with YAML steps, this endpoint ignores env."
		ignored: append(readOnlySettings(), "env"),
		// "this endpoint rejects steps with a 422 error when configuration is absent
		// from the request. If both are present, it ignores steps"
		replaced:   []replacement{{"steps", "configuration", "can't be set on a pipeline with YAML steps"}},
		unmodelled: []string{"pipeline_template_uuid", "teams"},
	}); err != nil {
		return nil, err
	}
	change := pipedomain.PipelineUpdated{
		Organization: x.token.Organization.Slug, Pipeline: was.Slug,
		Name: in.Name, Slug: in.Slug, Repository: in.Repository, Configuration: in.Configuration, Options: in.Options,
	}
	repository := was.Repository
	if in.Repository != nil {
		repository = *in.Repository
	}
	change.ProviderSettings = settings(change.ProviderSettings, repository)
	faults, cluster, err := s.faults(ctx, in)
	if err != nil {
		return nil, err
	}
	change.Cluster = cluster
	taken, err := s.read.Pipelines.Taken(ctx, change.Organization, was.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // it says what it is
	}
	slug, refusals := change.Resolve(was.Name, was.ArchivedAt != nil, taken)
	if faults = append(faultsOf(refusals), faults...); len(faults) > 0 {
		return nil, x.refuse(faults)
	}
	if !reflect.DeepEqual(change, pipedomain.PipelineUpdated{Organization: change.Organization, Pipeline: change.Pipeline}) {
		if _, err := s.append(ctx, change); err != nil {
			return nil, err
		}
	}
	return s.answerPipeline(ctx, slug)
}

func (s *service) PipelinesArchivePipeline(ctx context.Context, params oas.PipelinesArchivePipelineParams) (*oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt != nil { // when the page's refusal is made is believed
		return nil, x.fail(http.StatusUnprocessableEntity, "Pipeline could not be archived.")
	}
	if _, err := s.append(ctx, pipedomain.PipelineArchived{Organization: x.token.Organization.Slug, Pipeline: p.Slug}); err != nil {
		return nil, err
	}
	return s.answerPipeline(ctx, p.Slug)
}

func (s *service) PipelinesUnarchivePipeline(ctx context.Context, params oas.PipelinesUnarchivePipelineParams) (*oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	if p.ArchivedAt == nil { // as above
		return nil, x.fail(http.StatusUnprocessableEntity, "Pipeline could not be unarchived.")
	}
	if _, err := s.append(ctx, pipedomain.PipelineUnarchived{Organization: x.token.Organization.Slug, Pipeline: p.Slug}); err != nil {
		return nil, err
	}
	return s.answerPipeline(ctx, p.Slug)
}

func (s *service) PipelinesDeletePipeline(ctx context.Context, params oas.PipelinesDeletePipelineParams) error {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return err
	}
	_, err = s.append(ctx, pipedomain.PipelineDeleted{Organization: exchangeFrom(ctx).token.Organization.Slug, Pipeline: p.Slug})
	return err
}

// pipeline is the token's organisation's pipeline with a slug, or the 404.
func (s *service) pipeline(ctx context.Context, slug string) (pipeproj.Pipeline, error) {
	x := exchangeFrom(ctx)
	p, err := s.read.Pipelines.Pipeline(ctx, x.token.Organization.ID, slug)
	return p, x.found(err, msgNoPipeline)
}

func (s *service) answerPipeline(ctx context.Context, slug string) (*oas.Pipeline, error) {
	p, err := s.pipeline(ctx, slug)
	if err != nil {
		return nil, err
	}
	o, err := exchangeFrom(ctx).pipeline(p)
	if err != nil {
		return nil, err
	}
	return represent[oas.Pipeline](o)
}

func (x *exchange) pipeline(p pipeproj.Pipeline) (object, error) {
	read, refusals := steps.Read([]byte(p.Configuration))
	if len(refusals) > 0 {
		return nil, fmt.Errorf("%w: %s: %s", ErrConfiguration, p.Slug, refusals[0])
	}
	list := make([]object, len(read.Steps))
	for i, s := range read.Steps {
		list[i] = step(s)
	}
	url := x.api + "/v2/organizations/" + x.token.Organization.Slug + "/pipelines/" + p.Slug
	webhook := ""
	if x.token.Has([]string{"write_pipelines"}) {
		webhook = x.api + deliveries + ids.Secret(p.ID, "webhook")
	}
	shown := object(p.ProviderSettings)
	shown["repository"], _ = pipedomain.GitHubRepository(p.Repository)
	o := object{
		"id": p.UUID, "graphql_id": ids.GraphQL(ids.Pipeline, p.UUID), "url": url, "web_url": web + x.token.Organization.Slug + "/" + p.Slug,
		"name": p.Name, "description": p.Description, "slug": p.Slug, "repository": p.Repository,
		"cluster_id": p.Cluster, "pipeline_template_uuid": nil,
		"branch_configuration": p.BranchConfiguration, "default_branch": p.DefaultBranch,
		"skip_queued_branch_builds": p.SkipQueuedBranchBuilds, "skip_queued_branch_builds_filter": p.SkipQueuedBranchBuildsFilter,
		"cancel_running_branch_builds": p.CancelRunningBranchBuilds, "cancel_running_branch_builds_filter": p.CancelRunningBranchBuildsFilter,
		"allow_rebuilds": p.AllowRebuilds,
		"provider":       object{"id": "github", "webhook_url": webhook, "settings": shown},
		"builds_url":     url + "/builds", "badge_url": "https://badge.buildkite.com/" + ids.Secret(p.ID, "badge") + ".svg",
		"created_by": user(p.CreatedBy), "created_at": millis(p.CreatedAt), "archived_at": nil,
		"env": env(read.Kept),
		// There are no builds yet to be counted.
		"scheduled_builds_count": 0, "running_builds_count": 0,
		"scheduled_jobs_count": 0, "running_jobs_count": 0, "waiting_jobs_count": 0,
		"visibility": "private", "tags": nil, "configuration": p.Configuration, "steps": list,
	}
	if p.ArchivedAt != nil {
		o["archived_at"] = millis(*p.ArchivedAt)
	}
	if len(p.Tags) > 0 {
		o["tags"] = p.Tags
	}
	return o, nil
}

// env is the variables of a document or of a step, as they are written.
func env(kept []steps.Kept) any {
	for _, k := range kept {
		if k.Name == "env" {
			return k.Value
		}
	}
	return object{}
}

// step is a step of a configuration as REST shows it. The pages have it for command,
// wait and block steps, and an input is shown as a block is (believed). What else a
// step has, such as its key, no page shows.
func step(s steps.Step) object {
	switch s.Kind {
	case steps.KindWait:
		return object{"type": "waiter"}
	case steps.KindBlock, steps.KindInput:
		o := object{"type": "manual"}
		if s.Label != "" {
			o["label"] = s.Label
		}
		return o
	case steps.KindCommand:
	}
	o := object{
		"type": "script", "name": nil, "artifact_paths": nil, "branch_configuration": nil, "env": env(s.Kept),
		"timeout_in_minutes": nil, "agent_query_rules": append([]string{}, s.Command.Agents...), "concurrency": nil, "parallelism": nil,
	}
	if s.Label != "" {
		o["name"] = s.Label
	}
	if len(s.Command.Commands) > 0 { // a step can have plugins alone
		o["command"] = strings.Join(s.Command.Commands, "\n")
	}
	if len(s.Command.ArtifactPaths) > 0 {
		o["artifact_paths"] = strings.Join(s.Command.ArtifactPaths, ";")
	}
	if s.Command.Timeout > 0 {
		o["timeout_in_minutes"] = s.Command.Timeout
	}
	return o
}
