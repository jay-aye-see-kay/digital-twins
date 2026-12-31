package builddomain

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/ids"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Write types of builds.
const (
	TypeBuildCreated  write.Type = "build_created"
	TypeBuildCanceled write.Type = "build_canceled"
)

// Source is how a build came to be asked for.
type Source string

// The sources there are, but for a trigger step's, which isn't modelled.
const (
	SourceAPI      Source = "api"
	SourceUI       Source = "ui"
	SourceWebhook  Source = "webhook"
	SourceSchedule Source = "schedule"
)

// BuildCreated is a build being asked for. Its steps are its pipeline's configuration
// as it is asked for, and its number is one more than the pipeline's last.
type BuildCreated struct {
	Organization string `json:"organization"`
	Pipeline     string `json:"pipeline"` // its slug
	Commit       string `json:"commit"`   // a SHA, a tag or a ref, such as HEAD
	Branch       string `json:"branch"`
	// Message is nil if none was given.
	Message *string `json:"message,omitempty"`
	// Source is api if it is left out.
	Source Source `json:"source,omitempty"`
	// Author is the email address of the member who is shown as its creator, if that
	// isn't who asked.
	Author   string            `json:"author,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	MetaData map[string]string `json:"meta_data,omitempty"`
	// CleanCheckout is for the agent, and nothing shows it yet.
	CleanCheckout bool `json:"clean_checkout,omitempty"`
	// IgnoreFilters is that the pipeline's filters of branches aren't asked.
	IgnoreFilters bool `json:"ignore_pipeline_branch_filters,omitempty"`
	// RebuiltFrom is the number of the build that this one is made again from, whose
	// steps, commit, branch, message, variables and first meta-data it has. The write
	// then says none of them.
	RebuiltFrom *int `json:"rebuilt_from,omitempty"`
}

// Rebuilt is a rebuild with what it copies put in. "To run a build against the current
// state … use Create a build instead": the pipeline's filters aren't asked (believed).
func (p BuildCreated) Rebuilt(from BuildCreated) BuildCreated {
	from.Organization, from.Pipeline, from.Source, from.RebuiltFrom = p.Organization, p.Pipeline, p.Source, p.RebuiltFrom
	from.Author, from.IgnoreFilters = "", true
	return from
}

// making is a build to be made whole, and what it is made of: its pipeline as it is, but for a
// rebuild's steps, and what is planned of those.
type making struct {
	BuildCreated

	pipeline int64
	of       pipedomain.Buildable
	planned  Planned
}

// resolve is all of a making but the plan.
func (p BuildCreated) resolve(db statedb.DB) (m making, err error) {
	m.BuildCreated = p
	if m.pipeline, err = pipedomain.PipelineID(db, p.Organization, p.Pipeline); err != nil {
		return m, err
	}
	m.of = pipedomain.BuildableOf(db, m.pipeline)
	if p.RebuiltFrom == nil {
		return m, nil
	}
	of, err := BuildRef{Organization: p.Organization, Pipeline: p.Pipeline, Build: *p.RebuiltFrom}.find(db)
	if err != nil {
		return m, err
	}
	if !reflect.DeepEqual(p, BuildCreated{Organization: p.Organization, Pipeline: p.Pipeline, Source: p.Source, RebuiltFrom: p.RebuiltFrom}) {
		return m, fmt.Errorf("%w: a rebuild copies what it is made of, and says nothing of it", write.ErrInvalid)
	}
	var from BuildCreated
	db.Get(`SELECT sha, branch, message, env, first_meta_data, configuration FROM builds WHERE id = ?`, []any{of.id},
		&from.Commit, &from.Branch, &from.Message, statedb.ScanJSON(&from.Env), statedb.ScanJSON(&from.MetaData), &m.of.Configuration)
	m.BuildCreated = p.Rebuilt(from)
	return m, nil
}

// WriteType implements write.Payload.
func (BuildCreated) WriteType() write.Type { return TypeBuildCreated }

func checkBuildCreated(db statedb.DB, w write.Write, p BuildCreated) (m making, err error) {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return m, err
	}
	if m, err = p.resolve(db); err != nil {
		return m, err
	}
	p = m.BuildCreated
	if p.Author != "" {
		if err := orgdomain.RequireMember(db, p.Organization, p.Author); err != nil {
			return m, err
		}
	}
	switch p.Source {
	case "", SourceAPI, SourceUI, SourceWebhook, SourceSchedule:
	case "trigger_job":
		return m, fmt.Errorf("%w: %w: a build of a trigger step", write.ErrInvalid, orgdomain.ErrNotImplemented)
	default:
		return m, fmt.Errorf("%w: source %q", write.ErrInvalid, p.Source)
	}
	var earlier []string
	if m.of.Replaces() {
		// Those that are over are never asked about.
		earlier = statedb.All(db, statedb.Column[string],
			`SELECT DISTINCT rest_state FROM builds WHERE pipeline_id = ? AND state IN ('scheduled', 'running', 'failing', 'blocked') AND branch = ?`, m.pipeline, p.Branch)
	}
	planned, unplanned := PlanSteps(m.of)
	m.planned = planned
	refusals := append(p.refusals(m.of, earlier), unplanned...)
	if !slices.ContainsFunc(refusals, func(r refusal.Reason) bool { return !r.Twin }) {
		// Buildkite's other reasons come before this one (believed), and it before the twin's.
		if err := p.unqualified(m.of); err != nil {
			return m, err
		}
	}
	return m, refusal.Because(refusals...)
}

func applyBuildCreated(tx statedb.Tx, w write.Write, _ BuildCreated, p making) {
	settings, planned := settingsOf(tx.DB, p.Organization), p.planned
	planned.Limit(p.of.Timeouts.Over(settings.Timeouts))
	creator := w.Actor
	if p.Author != "" {
		creator = p.Author
	}
	texts := func(m map[string]string) string {
		if m == nil {
			return "{}"
		}
		return encoded(m)
	}
	tx.Exec(`INSERT INTO builds (id, uuid, organization_id, pipeline_id, cluster_id, number, sha, branch, message, source, creator_id, env, meta_data, first_meta_data,
			configuration, rebuilt_from, lifetime, pipeline_env, created_at)
		SELECT ?, ?, p.organization_id, p.id, p.cluster_id, (SELECT coalesce(max(number), 0) + 1 FROM builds WHERE pipeline_id = p.id), ?, ?, ?, ?,
			(SELECT id FROM users WHERE email_key = ?), ?, ?, ?, ?, (SELECT id FROM builds WHERE pipeline_id = p.id AND number = ?), ?, ?, ? FROM pipelines p WHERE p.id = ?`,
		w.Seq, ids.UUID(w.At, w.Seq, 0), p.Commit, p.Branch, p.Message, string(p.From()), orgdomain.Fold(creator),
		texts(p.Env), texts(p.MetaData), texts(p.MetaData), p.of.Configuration, p.RebuiltFrom, settings.Lifetime, document(planned.Env), statedb.FormatTime(w.At), p.pipeline)
	planned.insert(tx, w, w.Seq, origin{scheduledAt: w.At}, settings.Expiry)
	derive(tx, w, w.Seq, cause{})
}

// refusals is why there can be no such build of a pipeline as it is. earlier are the
// states, as REST has them, of its other builds of the branch that can still go on, which are
// asked for only if b.Replaces.
func (p BuildCreated) refusals(b pipedomain.Buildable, earlier []string) []refusal.Reason {
	var all []refusal.Reason
	for _, f := range [][2]string{{"commit", p.Commit}, {"branch", p.Branch}} {
		if strings.TrimSpace(f[1]) == "" {
			all = append(all, refusal.Reason{Field: f[0], Words: pipedomain.WordsBlank})
		}
	}
	if b.Archived { // "won't run new builds"
		all = append(all, refusal.Reason{Field: "pipeline", Words: "is archived, and archived pipelines don't run new builds"})
	}
	if p.RebuiltFrom != nil && b.NoRebuilds {
		all = append(all, refusal.Reason{Field: "pipeline", Words: "doesn't allow its builds to be rebuilt"})
	}
	if b.Filtered && !p.IgnoreFilters {
		all = append(all, refusal.Own("provider_settings.filter_enabled", "a pipeline's condition for its builds isn't modelled"))
	}
	if b.SkipQueued.For(p.Branch) && slices.Contains(earlier, string(jobs.BuildScheduled)) {
		all = append(all, refusal.Own("skip_queued_branch_builds", "an earlier build of the branch would be skipped, which isn't modelled"))
	}
	// "started, failing, blocked … whose blocked_state attribute is running"
	if b.CancelRunning.For(p.Branch) && (slices.Contains(earlier, string(jobs.BuildRunning)) || slices.Contains(earlier, string(jobs.BuildFailing))) {
		all = append(all, refusal.Own("cancel_running_branch_builds", "an earlier build of the branch would be cancelled, which isn't modelled"))
	}
	for _, name := range slices.Sorted(maps.Keys(p.Env)) {
		if name == "" || strings.Contains(name, "=") { // which no environment can have
			all = append(all, refusal.Own("env."+name, "no page says what becomes of a variable whose name is empty or has a ="))
		}
	}
	if _, ok := p.MetaData[""]; ok {
		all = append(all, refusal.Own("meta_data.", "no page says what becomes of meta-data with an empty key"))
	}
	return all
}

// unqualified is why a build "doesn't qualify to run", by REST's code for it, or nil.
func (p BuildCreated) unqualified(b pipedomain.Buildable) error {
	switch {
	case p.IgnoreFilters: // "These codes aren't returned"
		return nil
	case p.Message != nil && skips(*p.Message):
		return why(MessageSkips, "ci_skip: the message asks for no build")
	case !b.BuildBranches:
		return why(BranchesDisabled, "branches_disabled: the pipeline builds no branches")
	case !pipedomain.MatchBranch(b.Branches, p.Branch):
		return why(BranchMismatch, "branch_mismatch: the pipeline's filter isn't for the branch")
	}
	return nil
}

// skips says whether a message has one of the four marks that say not to build it.
func skips(message string) bool {
	return slices.ContainsFunc([]string{"[ci skip]", "[skip ci]", "[ci-skip]", "[skip-ci]"}, func(mark string) bool { return strings.Contains(message, mark) })
}

// From is the build's source.
func (p BuildCreated) From() Source {
	if p.Source == "" {
		return SourceAPI
	}
	return p.Source
}

// Reason is why a build was cancelled, in Buildkite's words.
type Reason string

// The reasons of those that a person gives, and that of a build that is too old. The
// others are the twin's to give, and come with what gives them.
const (
	ReasonAPI      Reason = "user_canceled_via_api"
	ReasonUI       Reason = "user_canceled_via_ui"
	ReasonLifetime Reason = "maximum_lifetime_reached"
)

// BuildCanceled is a user stopping a build.
type BuildCanceled struct {
	BuildRef

	// Reason is user_canceled_via_api if it is left out.
	Reason Reason `json:"reason,omitempty"`
}

// WriteType implements write.Payload.
func (BuildCanceled) WriteType() write.Type { return TypeBuildCanceled }

func checkBuildCanceled(db statedb.DB, w write.Write, p BuildCanceled) (b build, err error) {
	if err := orgdomain.RequireAdministrator(db, w, p.Organization); err != nil {
		return b, err
	}
	if b, err = p.find(db); err != nil {
		return b, err
	}
	switch p.Reason {
	case "", ReasonAPI, ReasonUI:
	case ReasonLifetime: // which nobody gives: BuildLifetimeReached
		fallthrough
	default:
		return b, fmt.Errorf("%w: reason %q", write.ErrInvalid, p.Reason)
	}
	if !Cancelable(b.rest) {
		return b, why(BuildOver, fmt.Sprintf("a build that is %s can't be cancelled", b.state))
	}
	return b, nil
}

func applyBuildCanceled(tx statedb.Tx, w write.Write, p BuildCanceled, b build) {
	reason := p.Reason
	if reason == "" {
		reason = ReasonAPI
	}
	tx.Exec(cancelBuild, statedb.FormatTime(w.At), string(reason), b.id)
	derive(tx, w, b.id, cause{})
}

const cancelBuild = `UPDATE builds SET canceled_at = ?, cancel_reason = ? WHERE id = ?`

// Cancelable says whether a build in a state, as REST has it, can be cancelled: "if its
// state is either scheduled, running, or failing". One that is blocked with a
// blocked_state of running is one of them.
func Cancelable(state string) bool {
	return slices.Contains([]string{string(jobs.BuildScheduled), string(jobs.BuildRunning), string(jobs.BuildFailing)}, state)
}
