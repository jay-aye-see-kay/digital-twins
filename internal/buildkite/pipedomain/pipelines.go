package pipedomain

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/steps"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of pipelines.
const (
	TypePipelineCreated    write.Type = "pipeline_created"
	TypePipelineUpdated    write.Type = "pipeline_updated"
	TypePipelineArchived   write.Type = "pipeline_archived"
	TypePipelineUnarchived write.Type = "pipeline_unarchived"
	TypePipelineDeleted    write.Type = "pipeline_deleted"
)

// Options are what a pipeline can be made with or changed to besides what it has to
// have. One left out is Buildkite's default of a new pipeline, and stays as it is of
// an update.
type Options struct {
	Description *string `json:"description,omitempty"`
	// Emoji, Color and the two timeouts are taken and kept, and no page has them in
	// an answer.
	Emoji         *string `json:"emoji,omitempty"`
	Color         *string `json:"color,omitempty"`
	DefaultBranch *string `json:"default_branch,omitempty"` // main
	// BranchConfiguration and the two filters are patterns, such as "main feature/*".
	BranchConfiguration             Nullable[string] `json:"branch_configuration,omitzero"`
	AllowRebuilds                   *bool            `json:"allow_rebuilds,omitempty"` // true
	SkipQueuedBranchBuilds          *bool            `json:"skip_queued_branch_builds,omitempty"`
	SkipQueuedBranchBuildsFilter    Nullable[string] `json:"skip_queued_branch_builds_filter,omitzero"`
	CancelRunningBranchBuilds       *bool            `json:"cancel_running_branch_builds,omitempty"`
	CancelRunningBranchBuildsFilter Nullable[string] `json:"cancel_running_branch_builds_filter,omitzero"`
	// DefaultCommandStepTimeout and MaximumCommandStepTimeout are in minutes.
	DefaultCommandStepTimeout *int `json:"default_command_step_timeout,omitempty"`
	MaximumCommandStepTimeout *int `json:"maximum_command_step_timeout,omitempty"`
	// Tags are all it has: an update replaces them.
	Tags []string `json:"tags,omitzero"`
	// ProviderSettings are those given: the others are the defaults, or stay.
	ProviderSettings Settings `json:"provider_settings,omitzero"`
}

func (o Options) refusals() []refusal.Reason {
	all := checkColor(o.Color)
	for _, timeout := range []struct {
		field   string
		minutes *int
	}{{"default_command_step_timeout", o.DefaultCommandStepTimeout}, {"maximum_command_step_timeout", o.MaximumCommandStepTimeout}} {
		if timeout.minutes != nil && (*timeout.minutes < 1 || *timeout.minutes > steps.MaxInteger) {
			all = append(all, refusal.Own(timeout.field, fmt.Sprintf("no page says what becomes of less than a minute, or of more than %d", steps.MaxInteger)))
		}
	}
	return append(append(all, checkTags(o.Tags)...), o.ProviderSettings.check()...)
}

// PipelineCreated is a pipeline being made, with its steps as YAML.
type PipelineCreated struct {
	Organization string `json:"organization"`
	Name         string `json:"name"`
	// Slug is the one given. Left out, it is the name's (Resolve).
	Slug       *string `json:"slug,omitempty"`
	Cluster    string  `json:"cluster"` // its name
	Repository string  `json:"repository"`
	// Configuration is the text exactly as it was given. It has to be one that
	// steps.Read reads, as what is shown of a pipeline is partly read from it.
	Configuration string `json:"configuration"`
	Options
}

// WriteType implements write.Payload.
func (PipelineCreated) WriteType() write.Type { return TypePipelineCreated }

func (p PipelineCreated) organization() string { return p.Organization }

func checkPipelineCreated(db statedb.DB, _ write.Write, p PipelineCreated) error {
	_, refusals := p.Resolve(takenIn(db, p.Organization, ""))
	return refusal.Because(append(refusals, checkCluster(db, p.Organization, p.Cluster)...)...)
}

// checkCluster refuses a pipeline's cluster that isn't there.
func checkCluster(db statedb.DB, organization, name string) []refusal.Reason {
	if _, err := ClusterID(db, organization, name); err == nil {
		return nil
	}
	missing := noCluster(organization, name)
	missing.Field = "cluster_id"
	return []refusal.Reason{missing}
}

// Resolve is the pipeline's slug, or why it can't be made.
func (p PipelineCreated) Resolve(taken Taken) (slug string, refusals []refusal.Reason) {
	refusals = checkName(p.Name, taken)
	if len(refusals) == 0 {
		slug, refusals = resolveSlug(p.Slug, p.Name, taken)
	}
	refusals = append(refusals, checkRepository(p.Repository)...)
	refusals = append(refusals, checkConfiguration(p.Configuration)...)
	return slug, append(refusals, p.refusals()...)
}

func applyPipelineCreated(tx statedb.Tx, w write.Write, p PipelineCreated) {
	slug, _ := p.Resolve(takenIn(tx.DB, p.Organization, ""))
	tx.Exec(`INSERT INTO pipelines (id, uuid, organization_id, cluster_id, slug, name, name_key, repository, repository_key, configuration,
			default_branch, allow_rebuilds, skip_queued_branch_builds, cancel_running_branch_builds, tags, provider_settings, created_at, created_by)
		VALUES (?, ?, `+organizationID+`, `+clusterID+`, ?, ?, ?, ?, ?, ?, 'main', 1, 0, 0, '[]', '{}', ?, `+userID+`)`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), p.Organization, p.Organization, p.Cluster, slug, p.Name, strings.ToLower(p.Name),
		p.Repository, strings.ToLower(p.Repository), p.Configuration, statedb.FormatTime(w.At), orgdomain.Fold(w.Actor))
	p.set(tx, w.Seq, DefaultSettings())
}

// set sets the options that are given. settings are the provider's before them.
func (o Options) set(tx statedb.Tx, pipeline int64, settings Settings) {
	encoded, _ := json.Marshal(settings.With(o.ProviderSettings)) //nolint:errchkjson // as JSON gave them
	var tags any
	if o.Tags != nil {
		list, _ := json.Marshal(o.Tags) //nolint:errchkjson // texts always do
		tags = string(list)
	}
	for _, f := range []struct {
		column string
		value  Nullable[string]
	}{
		{"branch_configuration", o.BranchConfiguration},
		{"skip_queued_branch_builds_filter", o.SkipQueuedBranchBuildsFilter},
		{"cancel_running_branch_builds_filter", o.CancelRunningBranchBuildsFilter},
	} {
		if f.value.Given {
			tx.Exec(`UPDATE pipelines SET `+f.column+` = ? WHERE id = ?`, f.value.Value, pipeline)
		}
	}
	tx.Exec(`UPDATE pipelines SET provider_settings = ?, tags = coalesce(?, tags), description = coalesce(?, description),
			emoji = coalesce(?, emoji), color = coalesce(?, color), default_branch = coalesce(?, default_branch), allow_rebuilds = coalesce(?, allow_rebuilds),
			skip_queued_branch_builds = coalesce(?, skip_queued_branch_builds), cancel_running_branch_builds = coalesce(?, cancel_running_branch_builds),
			default_command_step_timeout = coalesce(?, default_command_step_timeout), maximum_command_step_timeout = coalesce(?, maximum_command_step_timeout)
		WHERE id = ?`,
		string(encoded), tags, o.Description, o.Emoji, o.Color, o.DefaultBranch, o.AllowRebuilds, o.SkipQueuedBranchBuilds, o.CancelRunningBranchBuilds,
		o.DefaultCommandStepTimeout, o.MaximumCommandStepTimeout, pipeline)
}

// checkName refuses a name that another pipeline has: "Any attempt to create a new
// pipeline with a name that matches an existing pipeline's name results in an error".
// Another name that comes to the same slug is no such case.
func checkName(name string, taken Taken) []refusal.Reason {
	switch {
	case strings.TrimSpace(name) == "":
		return []refusal.Reason{{Field: fieldName, Words: WordsBlank}}
	case taken.name != nil && taken.name(name):
		return []refusal.Reason{{Field: fieldName, Words: WordsTaken}}
	}
	return nil
}

// msgNoConfiguration is what the page quotes for one that is missing or blank.
const msgNoConfiguration = "Step configuration is missing, expected `steps: { yaml: \"...\" }`"

func checkConfiguration(text string) []refusal.Reason {
	_, reasons := steps.Read([]byte(text))
	all := make([]refusal.Reason, len(reasons))
	for i, r := range reasons {
		all[i] = refusal.Reason{Field: "configuration", Words: r.String(), Twin: r.Reason.Whose() == steps.Twin}
		switch {
		case r.Reason == steps.Blank:
			all[i].Words = msgNoConfiguration
		case r.Quoted:
			all[i].Words = r.Detail
		}
	}
	return all
}

// PipelineUpdated is a pipeline being changed. What is left out stays.
type PipelineUpdated struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"` // its slug before
	// Name that is another than it had changes the slug too, unless Slug is given.
	Name       *string `json:"name,omitempty"`
	Slug       *string `json:"slug,omitempty"`
	Repository *string `json:"repository,omitempty"`
	// Cluster is a cluster's name, or null for none.
	Cluster       Nullable[string] `json:"cluster,omitzero"`
	Configuration *string          `json:"configuration,omitempty"`
	Options
}

// WriteType implements write.Payload.
func (PipelineUpdated) WriteType() write.Type { return TypePipelineUpdated }

func (p PipelineUpdated) organization() string { return p.Organization }

func checkPipelineUpdated(db statedb.DB, _ write.Write, p PipelineUpdated) error {
	id, err := PipelineID(db, p.Organization, p.Pipeline)
	if err != nil {
		return err
	}
	var (
		name     string
		archived bool
	)
	db.Get(`SELECT name, archived_at IS NOT NULL FROM pipelines WHERE id = ?`, []any{id}, &name, &archived)
	_, refusals := p.Resolve(name, archived, takenIn(db, p.Organization, p.Pipeline))
	if p.Cluster.Value != nil {
		refusals = append(refusals, checkCluster(db, p.Organization, *p.Cluster.Value)...)
	}
	return refusal.Because(refusals...)
}

// Resolve is the pipeline's slug after the update, or why it can't be changed so.
// name is what it is called now, and archived whether it is.
func (p PipelineUpdated) Resolve(name string, archived bool, taken Taken) (slug string, refusals []refusal.Reason) {
	if archived { // "Archived pipelines are read-only"
		return "", []refusal.Reason{{Field: "pipeline", Words: "is archived, and archived pipelines are read-only"}}
	}
	slug = p.Pipeline
	renamed := p.Name != nil && *p.Name != name
	if renamed {
		name, refusals = *p.Name, checkName(*p.Name, taken)
	}
	if len(refusals) == 0 && (renamed || p.Slug != nil) {
		slug, refusals = resolveSlug(p.Slug, name, taken)
	}
	if p.Repository != nil {
		refusals = append(refusals, checkRepository(*p.Repository)...)
	}
	if p.Configuration != nil {
		refusals = append(refusals, checkConfiguration(*p.Configuration)...)
	}
	return slug, append(refusals, p.refusals()...)
}

func applyPipelineUpdated(tx statedb.Tx, _ write.Write, p PipelineUpdated) {
	var (
		id       int64
		name     string
		settings Settings
	)
	tx.Get(`SELECT id, name, provider_settings FROM pipelines`+thePipeline, []any{p.Organization, p.Pipeline}, &id, &name, statedb.ScanJSON(&settings))
	slug, _ := p.Resolve(name, false, takenIn(tx.DB, p.Organization, p.Pipeline))
	tx.Exec(`UPDATE pipelines SET slug = ?, name = coalesce(?, name), name_key = coalesce(?, name_key),
			repository = coalesce(?, repository), repository_key = coalesce(?, repository_key), configuration = coalesce(?, configuration) WHERE id = ?`,
		slug, p.Name, lower(p.Name), p.Repository, lower(p.Repository), p.Configuration, id)
	if p.Cluster.Given {
		tx.Exec(`UPDATE pipelines SET cluster_id = `+clusterID+` WHERE id = ?`, p.Organization, p.Cluster.Value, id)
	}
	p.set(tx, id, settings)
}

func lower(s *string) *string {
	if s == nil {
		return nil
	}
	return new(strings.ToLower(*s))
}

// PipelineArchived is a pipeline being put away: it can be read, and neither changed
// nor built.
type PipelineArchived struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"` // its slug
}

// WriteType implements write.Payload.
func (PipelineArchived) WriteType() write.Type { return TypePipelineArchived }

func (p PipelineArchived) organization() string { return p.Organization }

func checkPipelineArchived(db statedb.DB, _ write.Write, p PipelineArchived) error {
	archived, err := isArchived(db, p.Organization, p.Pipeline)
	if err == nil && archived {
		return refusal.Because(refusal.Reason{Kind: AlreadyArchived, Words: fmt.Sprintf("pipeline %q is already archived", p.Pipeline)})
	}
	return err
}

func isArchived(db statedb.DB, organization, slug string) (archived bool, err error) {
	id, err := PipelineID(db, organization, slug)
	return db.Has(`SELECT 1 FROM pipelines WHERE id = ? AND archived_at IS NOT NULL`, id), err
}

func applyPipelineArchived(tx statedb.Tx, w write.Write, p PipelineArchived) {
	tx.Exec(`UPDATE pipelines SET archived_at = ?`+thePipeline, statedb.FormatTime(w.At), p.Organization, p.Pipeline)
}

// PipelineUnarchived is an archived pipeline being taken back.
type PipelineUnarchived struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"` // its slug
}

// WriteType implements write.Payload.
func (PipelineUnarchived) WriteType() write.Type { return TypePipelineUnarchived }

func (p PipelineUnarchived) organization() string { return p.Organization }

func checkPipelineUnarchived(db statedb.DB, _ write.Write, p PipelineUnarchived) error {
	archived, err := isArchived(db, p.Organization, p.Pipeline)
	if err == nil && !archived {
		return refusal.Because(refusal.Reason{Kind: NotArchived, Words: fmt.Sprintf("pipeline %q is not archived", p.Pipeline)})
	}
	return err
}

func applyPipelineUnarchived(tx statedb.Tx, _ write.Write, p PipelineUnarchived) {
	tx.Exec(`UPDATE pipelines SET archived_at = NULL`+thePipeline, p.Organization, p.Pipeline)
}

// PipelineDeleted is a pipeline going for good, with all it had. Its name and its slug
// are free again.
type PipelineDeleted struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"` // its slug
}

// WriteType implements write.Payload.
func (PipelineDeleted) WriteType() write.Type { return TypePipelineDeleted }

func (p PipelineDeleted) organization() string { return p.Organization }

func checkPipelineDeleted(db statedb.DB, _ write.Write, p PipelineDeleted) error {
	_, err := PipelineID(db, p.Organization, p.Pipeline)
	return err
}

func applyPipelineDeleted(tx statedb.Tx, _ write.Write, p PipelineDeleted) {
	tx.Exec(`DELETE FROM pipelines`+thePipeline, p.Organization, p.Pipeline)
}
