package hookdomain

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/jay-aye-see-kay/digital-twins/internal/buildkite/pipedomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/engine/refusal"
)

// Provider is the kind of notification service that is modelled.
const Provider = "webhook"

// MaxServices is how many webhook services an organisation has at most
// (docs/buildkite.md, B6).
const MaxServices = 15

// Version is the latest of the payloads' versions, which a new webhook has and none can
// go back from.
const Version = 3

// TokenMode is how a webhook proves that it is Buildkite's.
type TokenMode string

// The modes.
const (
	ModeToken     TokenMode = "token" // the default
	ModeSignature TokenMode = "signature"
)

// Scope is which pipelines a service is told of.
type Scope string

// The scopes.
const (
	ScopeAll             Scope = "all" // the default
	ScopeSomePipelines   Scope = "some_projects"
	ScopeExceptPipelines Scope = "exclude_projects"
	ScopeSomeTeams       Scope = "some_teams"
	ScopeSomeClusters    Scope = "some_clusters"
)

// The webhook events that the twin sends.
const (
	EventPing              = "ping"
	EventBuildScheduled    = "build.scheduled"
	EventBuildRunning      = "build.running"
	EventBuildFailing      = "build.failing"
	EventBuildFinished     = "build.finished"
	EventJobScheduled      = "job.scheduled"
	EventJobStarted        = "job.started"
	EventJobFinished       = "job.finished"
	EventJobActivated      = "job.activated"
	EventAgentConnected    = "agent.connected"
	EventAgentLost         = "agent.lost"
	EventAgentDisconnected = "agent.disconnected"
	EventAgentStopping     = "agent.stopping"
	EventAgentStopped      = "agent.stopped"
)

// Events are those that a webhook can ask for, in the page's order. Nothing that the
// twin models causes build.skipped, job.promised_exit_status, agent.blocked or
// cluster_token.registration_blocked: what would is refused where it is told.
func Events() []string {
	return []string{
		EventPing,
		EventBuildScheduled, EventBuildRunning, EventBuildFailing, EventBuildFinished, "build.skipped",
		EventJobScheduled, EventJobStarted, EventJobFinished, EventJobActivated, "job.promised_exit_status",
		EventAgentConnected, EventAgentLost, EventAgentDisconnected, EventAgentStopping, EventAgentStopped, "agent.blocked",
		"cluster_token.registration_blocked",
	}
}

// BuildStates are the keys of a service's build_states, in the page's order.
func BuildStates() []string {
	return []string{"build_passed", "build_fixed", "build_failed", "build_blocked", "build_canceled", "build_failing", "job_activated"}
}

// QueueRef names a queue by its cluster's name and its key.
type QueueRef struct {
	Cluster string `json:"cluster"`
	Queue   string `json:"queue"`
}

// Options are what a service is made with or changed to. What is left out is
// Buildkite's default of a new one, and stays as it is of an update.
type Options struct {
	Description *string `json:"description,omitempty"`
	URL         *string `json:"url,omitempty"`
	// Token is sent with each webhook, or signs it.
	Token     *string    `json:"token,omitempty"`
	TokenMode *TokenMode `json:"token_mode,omitempty"`
	TLSVerify *bool      `json:"tls_verify,omitempty"` // true
	// Events, Queues, Pipelines, Clusters and BuildStates are all it has: an update
	// replaces them.
	Events []string `json:"events,omitzero"`
	// Queues are those whose jobs it is told of: none for all.
	Queues []QueueRef `json:"queues,omitzero"`
	// Branches is a filter such as "main feature/*", and empty for every branch.
	Branches *string `json:"branch_configuration,omitempty"`
	Scope    *Scope  `json:"scope,omitempty"`
	// Pipelines are the slugs, and Clusters the names, of those that Scope is about.
	Pipelines []string `json:"pipelines,omitzero"`
	Clusters  []string `json:"clusters,omitzero"`
	// BuildStates are kept and shown, and nothing asks them (docs/buildkite.md, K64).
	BuildStates map[string]bool `json:"build_states,omitzero"`
}

// Service is a webhook notification service. Its queues, pipelines and clusters are as
// they were named.
type Service struct {
	Description         *string
	URL                 string
	Token               *string // nil if none was given
	TokenMode           TokenMode
	TLSVerify           bool
	Events              []string
	Queues              []QueueRef
	Branches            string
	Scope               Scope
	Pipelines, Clusters []string
	BuildStates         map[string]bool // those that are true
	Enabled             bool
}

// Made is a new service.
func Made(o Options) Service {
	return Service{TokenMode: ModeToken, TLSVerify: true, Scope: ScopeAll, Enabled: true}.With(o)
}

// With is the service with a change made to it.
func (s Service) With(o Options) Service {
	if o.Description != nil {
		s.Description = o.Description
	}
	if o.URL != nil {
		s.URL = *o.URL
	}
	if o.Token != nil {
		s.Token = o.Token
	}
	if o.TokenMode != nil {
		s.TokenMode = *o.TokenMode
	}
	if o.TLSVerify != nil {
		s.TLSVerify = *o.TLSVerify
	}
	if o.Events != nil {
		s.Events = o.Events
	}
	if o.Queues != nil {
		s.Queues = o.Queues
	}
	if o.Branches != nil {
		s.Branches = *o.Branches
	}
	if o.Scope != nil && *o.Scope != s.Scope { // what the scope before was about isn't what this one is
		s.Scope, s.Pipelines, s.Clusters = *o.Scope, nil, nil
	}
	if o.Pipelines != nil {
		s.Pipelines = o.Pipelines
	}
	if o.Clusters != nil {
		s.Clusters = o.Clusters
	}
	if o.BuildStates != nil {
		s.BuildStates = nil
		for state, on := range o.BuildStates {
			if on || !slices.Contains(BuildStates(), state) { // which is refused
				if s.BuildStates == nil {
					s.BuildStates = map[string]bool{}
				}
				s.BuildStates[state] = on
			}
		}
	}
	return s
}

// refuse is a refusal of Buildkite's. refusal.Own is for where no page says.
func refuse(field, words string) refusal.Reason {
	return refusal.Reason{Field: field, Words: words}
}

// The fields of the API that name what a service is narrowed to.
const (
	fieldQueues = "settings.cluster_queue_ids"
	fieldScope  = "scope_uuids"
)

const wordsNotListed = "is not included in the list"

// CheckProvider refuses a provider but webhook: one that the API can make isn't
// modelled, and there is no other.
func CheckProvider(provider string) []refusal.Reason {
	switch provider {
	case Provider:
		return nil
	case "":
		return []refusal.Reason{refuse("provider", pipedomain.WordsBlank)}
	case "slack", "aws_event_bridge", "datadog_pipeline_visibility", "open_telemetry_tracing":
		return []refusal.Reason{refusal.Own("provider", "of the notification services the twin models webhooks alone")}
	}
	return []refusal.Reason{refuse("provider", wordsNotListed)}
}

// checkLimit refuses one more service: there is how many the organisation has.
func checkLimit(there int) []refusal.Reason {
	if there >= MaxServices {
		return []refusal.Reason{refuse("provider", fmt.Sprintf("has reached its limit of %d webhook services in the organization", MaxServices))}
	}
	return nil
}

// Rescoped says whether the service is about other things than it was.
func (s Service) Rescoped(was Service) bool {
	return s.Scope != was.Scope || !slices.Equal(s.Pipelines, was.Pipelines) || !slices.Equal(s.Clusters, was.Clusters)
}

// refusals is why a service can't be made so, or changed to be, if was isn't nil. What it was
// about already is let be: the pipelines that a scope named may have been deleted since.
func (s Service) refusals(was *Service) []refusal.Reason {
	var all []refusal.Reason
	at, err := url.Parse(s.URL)
	switch {
	case strings.TrimSpace(s.URL) == "":
		all = append(all, refuse("settings.url", pipedomain.WordsBlank))
	case err != nil || at.Host == "" || at.Scheme != "http" && at.Scheme != "https":
		all = append(all, refuse("settings.url", "is not a valid URL"))
	}
	if s.TokenMode != ModeToken && s.TokenMode != ModeSignature {
		all = append(all, refuse("settings.token_mode", wordsNotListed))
	}
	for i, event := range s.Events {
		if !slices.Contains(Events(), event) {
			all = append(all, refuse(fmt.Sprintf("settings.events[%d]", i), wordsNotListed))
		} else if slices.Contains(s.Events[:i], event) {
			all = append(all, refusal.Own(fmt.Sprintf("settings.events[%d]", i), "no page says what an event asked for twice does"))
		}
	}
	for _, state := range slices.Sorted(maps.Keys(s.BuildStates)) {
		if !slices.Contains(BuildStates(), state) {
			all = append(all, refuse("build_states."+state, "is unknown"))
		}
	}
	if was == nil || s.Rescoped(*was) {
		all = append(all, s.scopeRefusals()...)
	}
	switch {
	case s.Token == nil || *s.Token == "":
		all = append(all, refusal.Own("settings.token", "no page says which token a webhook has that was given none"))
	case strings.ContainsFunc(*s.Token, func(r rune) bool { return r < '!' || r > '~' }):
		all = append(all, refusal.Own("settings.token", "it is sent in a header, and no page says what becomes of one with a space or a letter that isn't ASCII"))
	}
	if len(s.Events) == 0 {
		all = append(all, refusal.Own("settings.events", "no page says which events a webhook is sent that asks for none"))
	}
	return all
}

func (s Service) scopeRefusals() []refusal.Reason {
	of := func(pipelines, clusters bool) []refusal.Reason {
		if len(s.Pipelines) > 0 && !pipelines || len(s.Clusters) > 0 && !clusters {
			return []refusal.Reason{refuse(fieldScope, "must be of what the scope is about")}
		}
		if s.Scope != ScopeExceptPipelines && (pipelines && len(s.Pipelines) == 0 || clusters && len(s.Clusters) == 0) {
			return []refusal.Reason{refusal.Own(fieldScope, "no page says what a scope of some things is with none of them")}
		}
		return nil
	}
	switch s.Scope {
	case ScopeAll:
		return of(false, false)
	case ScopeSomePipelines, ScopeExceptPipelines:
		return of(true, false)
	case ScopeSomeClusters:
		return of(false, true)
	case ScopeSomeTeams:
		return []refusal.Reason{refusal.Own("scope", "teams aren't modelled")}
	}
	return []refusal.Reason{refuse("scope", wordsNotListed)}
}
