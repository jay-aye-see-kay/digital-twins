package builddomain

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/jobs"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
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
}

// EventType implements eventlog.Payload.
func (BuildCreated) EventType() eventlog.Type { return TypeBuildCreated }

func (p BuildCreated) check(d *Domain, ev eventlog.Event) error {
	if err := d.org.RequireAdministrator(ev, p.Organization); err != nil {
		return err //nolint:wrapcheck // it says what it is
	}
	id, b, err := d.pipes.Buildable(p.Organization, p.Pipeline)
	if err != nil {
		return err //nolint:wrapcheck // as above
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
	refusals := p.Refusals(b, earlier)
	if code, words := p.Unqualified(b, refusals); code != "" {
		return fmt.Errorf("%w: %s: %s", eventlog.ErrInvalid, code, words)
	}
	return pipedomain.Refused(refusals) //nolint:wrapcheck // as above
}

func (p BuildCreated) apply(d *Domain, _ eventlog.Event) {
	id, b, err := d.pipes.Buildable(p.Organization, p.Pipeline)
	if err != nil {
		return
	}
	planned, _ := PlanSteps(b)
	made := &build{branch: p.Branch, cluster: d.pipes.ClusterOf(p.Organization, p.Pipeline)}
	if err := made.add(planned, nil); err != nil {
		return // which check refuses
	}
	made.derive()
	d.builds[id] = append(d.builds[id], made)
}

// Refusals is why there can be no such build of a pipeline as it is. earlier are the
// states, as REST has them, of its other builds of the branch, which are asked for only if
// b.Replaces.
func (p BuildCreated) Refusals(b pipedomain.Buildable, earlier []string) []pipedomain.Refusal {
	var all []pipedomain.Refusal
	for _, f := range [][2]string{{"commit", p.Commit}, {"branch", p.Branch}} {
		if strings.TrimSpace(f[1]) == "" {
			all = append(all, pipedomain.Refusal{Field: f[0], Words: pipedomain.WordsBlank})
		}
	}
	if b.Archived { // "won't run new builds"
		all = append(all, pipedomain.Refusal{Field: "pipeline", Words: "is archived, and archived pipelines don't run new builds"})
	}
	if b.Filtered && !p.IgnoreFilters {
		all = append(all, pipedomain.Refusal{Field: "provider_settings.filter_enabled", Words: "a pipeline's condition for its builds isn't modelled", Twin: true})
	}
	if b.SkipQueued.For(p.Branch) && slices.Contains(earlier, string(jobs.BuildScheduled)) {
		all = append(all, pipedomain.Refusal{Field: "skip_queued_branch_builds", Words: "an earlier build of the branch would be skipped, which isn't modelled", Twin: true})
	}
	// "started, failing, blocked … whose blocked_state attribute is running"
	if b.CancelRunning.For(p.Branch) && (slices.Contains(earlier, string(jobs.BuildRunning)) || slices.Contains(earlier, string(jobs.BuildFailing))) {
		all = append(all, pipedomain.Refusal{Field: "cancel_running_branch_builds", Words: "an earlier build of the branch would be cancelled, which isn't modelled", Twin: true})
	}
	_, refusals := PlanSteps(b)
	return append(all, refusals...)
}

// Unqualified is why a build "doesn't qualify to run", as the code that REST gives it
// and words of the twin's, or two empty texts. It is asked with the Refusals: those of
// Buildkite's come before it (believed), and it before the twin's own.
func (p BuildCreated) Unqualified(b pipedomain.Buildable, refusals []pipedomain.Refusal) (code, words string) {
	switch {
	case slices.ContainsFunc(refusals, func(r pipedomain.Refusal) bool { return !r.Twin }):
		return "", ""
	case p.IgnoreFilters: // "These codes aren't returned"
		return "", ""
	case p.Message != nil && skips(*p.Message):
		return "ci_skip", "The commit message asks for no build"
	case !b.BuildBranches:
		return "branches_disabled", "Branch builds are turned off for this pipeline"
	case !pipedomain.MatchBranch(b.Branches, p.Branch):
		return "branch_mismatch", "The branch doesn't match the pipeline's branch filtering"
	}
	return "", ""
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

// The reasons of those that a person gives. The others are the twin's to give, and
// come with what gives them.
const (
	ReasonAPI Reason = "user_canceled_via_api"
	ReasonUI  Reason = "user_canceled_via_ui"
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
	default:
		return fmt.Errorf("%w: reason %q", eventlog.ErrInvalid, p.Reason)
	}
	if !Cancelable(b.now.REST()) {
		return fmt.Errorf("%w: a build that is %s can't be cancelled", eventlog.ErrInvalid, b.now.State)
	}
	return nil
}

func (p BuildCanceled) apply(d *Domain, _ eventlog.Event) {
	if b, err := d.build(p.BuildRef); err == nil {
		b.canceled = true
		b.derive()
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
