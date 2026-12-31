package rest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/builddomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/rest/oas"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
)

// ErrConfiguration means that a pipeline in the state has a configuration that
// can't be read, which its event's check prevents.
var ErrConfiguration = errors.New("a pipeline's configuration can't be read")

// deliveries is where a pipeline's webhook is, followed by its secret. Buildkite's is
// on a host of its own, and the twin's is on the one it has (K16).
const deliveries = "/deliver/"

func (s *service) PipelinesListPipelines(ctx context.Context, _ oas.PipelinesListPipelinesParams) ([]oas.Pipeline, error) {
	x := exchangeFrom(ctx)
	p := x.page()
	filter := pipedomain.PipelineFilter{Name: x.query.Get("name"), Repository: x.query.Get("repository")}
	got := pipedomain.Pipelines(x.db, x.token.Organization.ID, filter, p.args())
	x.link(p, got.Total)
	pipelines := make([]int64, len(got.Items))
	for i, one := range got.Items {
		pipelines[i] = one.ID
	}
	counts, all := builddomain.CountsOf(x.db, pipelines...), make([]object, len(got.Items))
	for i, one := range got.Items {
		var err error
		if all[i], err = x.pipeline(one, counts[one.ID]); err != nil {
			return nil, err
		}
	}
	return representAll[oas.Pipeline](all)
}

func (s *service) PipelinesGetPipeline(ctx context.Context, params oas.PipelinesGetPipelineParams) (*oas.Pipeline, error) {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	return exchangeFrom(ctx).showPipeline(p)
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

// faults are what is wrong with the request but isn't the write's to say: a feature
// that an organisation of the twin's doesn't have.
func (in pipelineRequest) faults() (own wrong) {
	if in.CloneMirrorURL != nil && strings.TrimSpace(*in.CloneMirrorURL) != "" {
		// "Create and update requests reject clone_mirror_url values that are not blank
		// when the feature is disabled", as it is.
		own.after = append(own.after, fault{Field: "clone_mirror_url", Words: "can't be set, as clone mirrors aren't enabled for this organization"})
	}
	if in.Visibility == "public" {
		own.after = append(own.after, fault{"visibility", "a public pipeline isn't modelled", true})
	}
	return own
}

// clusterNamed is what a write has for a request's cluster_id: the cluster's name, which is
// empty for one that isn't there. No cluster has that name, so the check refuses it.
func (x *exchange) clusterNamed(id pipedomain.Nullable[string]) pipedomain.Nullable[string] {
	if id.Value != nil {
		c, _ := pipedomain.ClusterByUUID(x.db, x.token.Organization.ID, *id.Value)
		id.Value = &c.Name
	}
	return id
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
	made.Cluster = *x.clusterNamed(in.ClusterID).Value // which the body has to have
	w, err := s.writeUnless(ctx, in.faults(), made)
	if err != nil {
		return nil, err
	}
	return x.answerPipeline(w.Seq)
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
	change.Cluster = x.clusterNamed(in.ClusterID)
	if reflect.DeepEqual(change, pipedomain.PipelineUpdated{Organization: change.Organization, Pipeline: change.Pipeline}) {
		err = x.refused(s.judge(ctx, change), in.faults()) // it can be refused, and is nothing to record
	} else {
		_, err = s.writeUnless(ctx, in.faults(), change)
	}
	if err != nil {
		return nil, err
	}
	return x.answerPipeline(was.ID)
}

func (s *service) PipelinesArchivePipeline(ctx context.Context, params oas.PipelinesArchivePipelineParams) (*oas.Pipeline, error) {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	x := exchangeFrom(ctx)
	if _, err := s.write(ctx, pipedomain.PipelineArchived{Organization: x.token.Organization.Slug, Pipeline: p.Slug}); err != nil {
		return nil, err
	}
	return x.answerPipeline(p.ID)
}

func (s *service) PipelinesUnarchivePipeline(ctx context.Context, params oas.PipelinesUnarchivePipelineParams) (*oas.Pipeline, error) {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return nil, err
	}
	x := exchangeFrom(ctx)
	if _, err := s.write(ctx, pipedomain.PipelineUnarchived{Organization: x.token.Organization.Slug, Pipeline: p.Slug}); err != nil {
		return nil, err
	}
	return x.answerPipeline(p.ID)
}

func (s *service) PipelinesDeletePipeline(ctx context.Context, params oas.PipelinesDeletePipelineParams) error {
	p, err := s.pipeline(ctx, params.PipelineSlug)
	if err != nil {
		return err
	}
	x := exchangeFrom(ctx)
	gone := pipedomain.PipelineDeleted{Organization: x.token.Organization.Slug, Pipeline: p.Slug}
	if err := s.stands(ctx, gone); err != nil {
		return err
	}
	// "Deleting a pipeline deletes all associated builds". Of one that isn't over somebody may
	// wait to hear.
	if underWay := builddomain.UnderWay(x.db, p.ID); len(underWay) > 0 {
		return x.notImplemented(fmt.Sprintf("build %d of the pipeline isn't over, and no page says whether it is cancelled, or told of, as the pipeline is deleted (K73): cancel it first, and end its jobs", underWay[0]))
	}
	_, err = s.write(ctx, gone)
	return err
}

// pipeline is the token's organisation's pipeline with a slug, or the 404.
func (s *service) pipeline(ctx context.Context, slug string) (pipedomain.Pipeline, error) {
	x := exchangeFrom(ctx)
	p, there := pipedomain.PipelineBySlug(x.db, x.token.Organization.ID, slug)
	return p, x.found(there, msgNoPipeline)
}

// answerPipeline answers a write with the pipeline as it then is.
func (x *exchange) answerPipeline(id int64) (*oas.Pipeline, error) {
	return x.showPipeline(pipedomain.PipelinesByID(x.db, id)[id])
}

func (x *exchange) showPipeline(p pipedomain.Pipeline) (*oas.Pipeline, error) {
	o, err := x.pipeline(p, builddomain.CountsOf(x.db, p.ID)[p.ID])
	if err != nil {
		return nil, err
	}
	return represent[oas.Pipeline](o)
}

func (x *exchange) pipeline(p pipedomain.Pipeline, counts builddomain.Counts) (object, error) {
	read, err := x.configured.read(p.Configuration)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Slug, err)
	}
	o := x.pipelineSummary(p, counts)
	maps.Copy(o, object{
		"description": p.Description, "cluster_id": p.Cluster, "pipeline_template_uuid": nil, "allow_rebuilds": p.AllowRebuilds,
		"created_by": user(p.CreatedBy), "archived_at": nil, "env": read.env,
		"visibility": "private", "tags": nil, "configuration": p.Configuration, "steps": read.steps,
	})
	if p.ArchivedAt != nil {
		o["archived_at"] = millis(*p.ArchivedAt)
	}
	if len(p.Tags) > 0 {
		o["tags"] = p.Tags
	}
	return o, nil
}

func (x *exchange) pipelineURL(p pipedomain.Pipeline) string {
	return x.api + "/v2/organizations/" + x.token.Organization.Slug + "/pipelines/" + p.Slug
}

// provider is where a pipeline's code comes from. The address of its webhook is for a
// token that may change it.
func (x *exchange) provider(p pipedomain.Pipeline) object {
	webhook := ""
	if x.token.Has([]string{"write_pipelines"}) {
		webhook = x.api + deliveries + ids.Secret(p.ID, "webhook")
	}
	settings := object(maps.Clone(p.ProviderSettings))
	settings["repository"], _ = pipedomain.GitHubRepository(p.Repository)
	return object{"id": "github", "webhook_url": webhook, "settings": settings}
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
