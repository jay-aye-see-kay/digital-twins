package builddomain

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Event types of builds.
const (
	TypeBuildCreated  eventlog.Type = "build_created"
	TypeBuildCanceled eventlog.Type = "build_canceled"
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
// at that point of the log, and its number is one more than the pipeline's last.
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
	// steps, commit, branch, message, variables and first meta-data it has. The event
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

// resolve is the build to be made whole, and what it is made of: the pipeline as it is,
// but for a rebuild's steps.
func (d *Domain) resolve(p BuildCreated) (BuildCreated, int, pipedomain.Buildable, error) {
	id, b, err := d.pipes.Buildable(p.Organization, p.Pipeline)
	if err != nil || p.RebuiltFrom == nil {
		return p, id, b, err //nolint:wrapcheck // it says what it is
	}
	from, err := d.build(BuildRef{Organization: p.Organization, Pipeline: p.Pipeline, Build: *p.RebuiltFrom})
	if err != nil {
		return p, id, b, err
	}
	if !reflect.DeepEqual(p, BuildCreated{Organization: p.Organization, Pipeline: p.Pipeline, Source: p.Source, RebuiltFrom: p.RebuiltFrom}) {
		return p, id, b, fmt.Errorf("%w: a rebuild copies what it is made of, and says nothing of it", eventlog.ErrInvalid)
	}
	b.Configuration = from.configuration
	return p.Rebuilt(from.asked), id, b, nil
}

// EventType implements eventlog.Payload.
func (BuildCreated) EventType() eventlog.Type { return TypeBuildCreated }

func (p BuildCreated) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	p, id, b, err := d.resolve(p)
	if err != nil {
		return err
	}
	if p.Author != "" {
		if err := d.org.RequireMember(p.Organization, p.Author); err != nil {
			return err //nolint:wrapcheck // as above
		}
	}
	switch p.Source {
	case "", SourceAPI, SourceUI, SourceWebhook, SourceSchedule:
	case "trigger_job":
		return fmt.Errorf("%w: %w: a build of a trigger step", eventlog.ErrInvalid, orgdomain.ErrNotImplemented)
	default:
		return fmt.Errorf("%w: source %q", eventlog.ErrInvalid, p.Source)
	}
	var earlier []string
	if b.Replaces() {
		earlier = d.shown(id, p.Branch)
	}
	refusals := p.refusals(b, earlier)
	if !slices.ContainsFunc(refusals, func(r refusal.Reason) bool { return !r.Twin }) {
		// Buildkite's other reasons come before this one (believed), and it before the twin's.
		if err := p.unqualified(b); err != nil {
			return err
		}
	}
	return refusal.Because(refusals...)
}

func (p BuildCreated) apply(d *Domain, ev eventlog.Event) {
	p, id, b, err := d.resolve(p)
	if err != nil {
		return
	}
	settings := d.settingsOf(p.Organization)
	planned, _ := PlanSteps(b)
	planned.Limit(b.Timeouts.Over(settings.Timeouts))
	made := &build{
		number: len(d.builds[id]) + 1, pipeline: id, asked: p, configuration: b.Configuration, cluster: d.pipes.ClusterOf(p.Organization, p.Pipeline),
		created: ev.At, lifetime: MinutesAfter(ev.At, settings.Lifetime), place: -1, order: len(d.all) + 1,
	}
	if err := made.add(planned, nil, MinutesAfter(ev.At, settings.Expiry)); err != nil {
		return // which check refuses
	}
	d.builds[id], d.all = append(d.builds[id], made), append(d.all, made)
	d.derive(made)
}

// refusals is why there can be no such build of a pipeline as it is. earlier are the
// states, as REST has them, of its other builds of the branch, which are asked for only if
// b.Replaces.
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
	_, refusals := PlanSteps(b)
	return append(all, refusals...)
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

// EventType implements eventlog.Payload.
func (BuildCanceled) EventType() eventlog.Type { return TypeBuildCanceled }

func (p BuildCanceled) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	b, err := d.build(p.BuildRef)
	if err != nil {
		return err
	}
	switch p.Reason {
	case "", ReasonAPI, ReasonUI:
	case ReasonLifetime: // which nobody gives: BuildLifetimeReached
		fallthrough
	default:
		return fmt.Errorf("%w: reason %q", eventlog.ErrInvalid, p.Reason)
	}
	if !Cancelable(b.now.REST()) {
		return why(BuildOver, fmt.Sprintf("a build that is %s can't be cancelled", b.now.State))
	}
	return nil
}

func (p BuildCanceled) apply(d *Domain, _ eventlog.Event) {
	if b, err := d.build(p.BuildRef); err == nil {
		b.told.Canceled = true
		d.derive(b)
	}
}

// Why is the reason.
func (p BuildCanceled) Why() Reason {
	if p.Reason == "" {
		return ReasonAPI
	}
	return p.Reason
}

// Cancelable says whether a build in a state, as REST has it, can be cancelled: "if its
// state is either scheduled, running, or failing". One that is blocked with a
// blocked_state of running is one of them.
func Cancelable(state string) bool {
	return slices.Contains([]string{string(jobs.BuildScheduled), string(jobs.BuildRunning), string(jobs.BuildFailing)}, state)
}
