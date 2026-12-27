// Package consistdomain is the event-log domain of the twin's consistency
// settings (card 023): the toggles that turn on real GitHub's
// inconsistencies, which the twin leaves off by default ("consistent by
// default, inconsistent on request", AGENTS.md). Its events are the twin's
// own, not GitHub's, so only the harness ("twin") causes them.
//
// A setting is an event so that it goes through the one append function: a
// seed can carry it, GET /_twin/events saves it, and a future-dated one takes
// effect when the clock reaches it. A setting applies to the events after it:
// a delay is fixed in the tick of the event it delays, so changing a setting
// never changes what an earlier event did.
package consistdomain

import (
	"fmt"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// TypeConsistencySet is the one event type.
const TypeConsistencySet eventlog.Type = "consistency_set"

// MaxDelay is the longest delay a setting takes, in seconds: an hour, far
// beyond anything observed (about 10 s), so a typo in a seed fails loudly
// rather than hiding a pull request's updates for a day.
const MaxDelay = 3600

// MaxEventsDelay is EventsDelay's own: GitHub's docs give the events feed a
// latency of up to 6 hours.
const MaxEventsDelay = 6 * 3600

// Settings are the inconsistencies in force. Zero is consistent: every
// value is readable in the tick that computes it. Default is what a world
// starts with.
type Settings struct {
	// UpdatedAtDelay is how many seconds after a delayed cause (a review, a
	// reply, a dismissal, a review comment deleted: the rows marked delayed
	// in docs/domain-pull-requests.md "updatedAt") the pull request's
	// updatedAt bump becomes readable; a delayed bump arriving while one is
	// pending is dropped. Lists ordered by updated sort, and build cursors,
	// on the readable value. 0 bumps at once.
	UpdatedAtDelay int `json:"updated_at_delay"`
	// MergeableDelay is how many seconds mergeable reads null (UNKNOWN)
	// after a pull request is opened or reopened (captured: null at once,
	// known 2 s later).
	MergeableDelay int `json:"mergeable_delay"`
	// MergeablePushDelay is the same after a push to its head or base
	// branch reaches it (PushVisibilityDelay), or a merge moves its head
	// (captured: null for about a second after the push shows, known by the
	// next; once known only 6 s later).
	MergeablePushDelay int `json:"mergeable_push_delay"`
	// PushVisibilityDelay is how many seconds after a push the open pull
	// requests whose head or base it moved see it (card 032): until then
	// they read the old head SHA, commits, changed files and counts, the old
	// mergeable, and no bump; then all of it at once, with updatedAt the
	// moment it showed. Clones see the push at once. 0 applies it at once.
	PushVisibilityDelay int `json:"push_visibility_delay"`
	// SearchDelay is how many seconds after an issue or a pull request is
	// opened the search index has it: until then GET /search/issues and
	// GraphQL's search(type: ISSUE) don't find it (card 098). Fixed in the
	// tick that opens it, like the other delays. 0 indexes it at once. An
	// edit is searchable at once whatever the delay: the twin keeps no
	// earlier version of an issue to show instead. A change to a
	// repository's star count reaches repository search's stars: and
	// sort=stars after the same delay (orgproj's star_index).
	SearchDelay int `json:"search_delay"`
	// IssueListsExcludePulls leaves pull requests out of REST's issue lists
	// (issues/list-for-repo, issues/list, issues/list-for-authenticated-user
	// and issues/list-for-org), which list them as issues, with a
	// pull_request object: always, on GitHub (captured: every recording),
	// and by default here. Unlike the delays, whose zero is consistent, its
	// zero is GitHub's behaviour, so a harness that wants the lists
	// GitHub's API doesn't give, plain issues only, turns it on (card 093,
	// docs/consistency.md). A read at the clock's now sees the setting in
	// force; issues/get of a pull request's number is unaffected.
	IssueListsExcludePulls bool `json:"issue_lists_exclude_pulls"`
	// AnonymousCache is how many seconds GitHub's shared cache answers an
	// anonymous REST read with the answer an earlier identical one got
	// (captured: org-writes-repo-1 016, the public answer of 013 seven
	// seconds after the repository was made private, Date and ETag
	// included; the cache-control says max-age=60). The request still
	// spends the caller's budget and gets its own request ID. 0, the
	// default, answers every read from the projection.
	AnonymousCache int `json:"anonymous_cache"`
	// WebhookDelay is how many seconds after its cause every webhook delivery
	// is due (card 190, docs/webhooks.md#faults-and-disorder). Fixed in the tick
	// that derives the delivery, like the other delays. 0 is due at once.
	WebhookDelay int `json:"webhook_delay"`
	// EventsDelay is how many seconds after its cause an event reaches the events
	// feed (card 265, docs/events-feed.md#reading-it), up to MaxEventsDelay. Fixed
	// in the tick, like the other delays. 0 is at once.
	EventsDelay int `json:"events_delay"`
	// RepoSetupDelay is how many seconds after a repository's created_at
	// GitHub finishes creating it (card 281): its updated_at, its pushed_at and
	// its initial commit are then, nothing can be pushed to it before, and its
	// default labels follow. Fixed in the tick that creates it, like the other
	// delays. Unlike them it is on by default (orgdomain.SetupTime, as
	// captured), because the order of those times is GitHub's in every
	// recording. 0 makes them all created_at.
	RepoSetupDelay int `json:"repo_setup_delay"`
	// WorkflowRunDelay is how many seconds after a push, or whatever else starts
	// them, the runs of workflow files come, with their checks (card 346): until
	// then there are none. Fixed in the tick that starts them. A dispatch's and a
	// schedule's come at once. 0 is at once.
	WorkflowRunDelay int `json:"workflow_run_delay"`
}

// Default is the settings of a world nobody has set any of.
func Default() Settings {
	return Settings{RepoSetupDelay: int(orgdomain.SetupTime / time.Second)}
}

// ConsistencySet changes the settings. A field left out keeps its value.
type ConsistencySet struct {
	UpdatedAtDelay      *int `json:"updated_at_delay,omitempty"`
	MergeableDelay      *int `json:"mergeable_delay,omitempty"`
	MergeablePushDelay  *int `json:"mergeable_push_delay,omitempty"`
	PushVisibilityDelay *int `json:"push_visibility_delay,omitempty"`
	// SearchDelay is Settings'.
	SearchDelay *int `json:"search_delay,omitempty"`
	// IssueListsExcludePulls is Settings'.
	IssueListsExcludePulls *bool `json:"issue_lists_exclude_pulls,omitempty"`
	// AnonymousCache is Settings'.
	AnonymousCache *int `json:"anonymous_cache,omitempty"`
	// WebhookDelay is Settings'.
	WebhookDelay *int `json:"webhook_delay,omitempty"`
	// EventsDelay is Settings'.
	EventsDelay *int `json:"events_delay,omitempty"`
	// RepoSetupDelay is Settings'.
	RepoSetupDelay *int `json:"repo_setup_delay,omitempty"`
	// WorkflowRunDelay is Settings'.
	WorkflowRunDelay *int `json:"workflow_run_delay,omitempty"`
}

// EventType implements eventlog.Payload.
func (ConsistencySet) EventType() eventlog.Type { return TypeConsistencySet }

// Unstepped implements eventlog.Unstepped: a setting isn't a GitHub write, so
// it doesn't move a step clock.
func (ConsistencySet) Unstepped() {}

// fields pairs each of the event's fields with its name and the setting it
// changes, in a fixed order.
func (c ConsistencySet) fields(s *Settings) []struct {
	name    string
	v       *int
	setting *int
} {
	return []struct {
		name    string
		v       *int
		setting *int
	}{
		{"updated_at_delay", c.UpdatedAtDelay, &s.UpdatedAtDelay},
		{"mergeable_delay", c.MergeableDelay, &s.MergeableDelay},
		{"mergeable_push_delay", c.MergeablePushDelay, &s.MergeablePushDelay},
		{"push_visibility_delay", c.PushVisibilityDelay, &s.PushVisibilityDelay},
		{"search_delay", c.SearchDelay, &s.SearchDelay},
		{"anonymous_cache", c.AnonymousCache, &s.AnonymousCache},
		{"webhook_delay", c.WebhookDelay, &s.WebhookDelay},
		{"events_delay", c.EventsDelay, &s.EventsDelay},
		{"repo_setup_delay", c.RepoSetupDelay, &s.RepoSetupDelay},
		{"workflow_run_delay", c.WorkflowRunDelay, &s.WorkflowRunDelay},
	}
}

// Apply returns s with the event's fields changed.
func (c ConsistencySet) Apply(s Settings) Settings {
	for _, f := range c.fields(&s) {
		if f.v != nil {
			*f.setting = *f.v
		}
	}
	if c.IssueListsExcludePulls != nil {
		s.IssueListsExcludePulls = *c.IssueListsExcludePulls
	}
	return s
}

// Validate reports what is wrong with the event, wrapping eventlog.ErrInvalid.
func (c ConsistencySet) Validate() error {
	var s Settings
	given := c.IssueListsExcludePulls != nil
	for _, f := range c.fields(&s) {
		if f.v == nil {
			continue
		}
		given = true
		limit := MaxDelay
		if f.v == c.EventsDelay {
			limit = MaxEventsDelay
		}
		if *f.v < 0 || *f.v > limit {
			return fmt.Errorf("%w: consistency_set: %s must be 0 to %d seconds, not %d", eventlog.ErrInvalid, f.name, limit, *f.v)
		}
	}
	if !given {
		return fmt.Errorf("%w: consistency_set: give at least one of updated_at_delay, mergeable_delay, mergeable_push_delay, push_visibility_delay, search_delay, anonymous_cache, webhook_delay, events_delay, repo_setup_delay, workflow_run_delay and issue_lists_exclude_pulls", eventlog.ErrInvalid)
	}
	return nil
}

// Domain implements eventlog.Domain. A setting depends on nothing, so it
// keeps no state, but tells the organisation domain those that rules turn on.
type Domain struct{ org *orgdomain.Domain }

var _ eventlog.Domain = Domain{}

// New returns the domain of a log whose organisation domain is org.
func New(org *orgdomain.Domain) Domain { return Domain{org: org} }

// Payloads implements eventlog.Domain.
func (Domain) Payloads() []eventlog.Payload { return []eventlog.Payload{ConsistencySet{}} }

// Check implements eventlog.Domain.
func (Domain) Check(ev eventlog.Event) error {
	if ev.Actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: only the harness (%q) sets consistency, not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, ev.Actor)
	}
	if p, ok := ev.Payload.(ConsistencySet); ok {
		return p.Validate()
	}
	return nil
}

// Apply implements eventlog.Domain.
func (d Domain) Apply(ev eventlog.Event) {
	p, ok := ev.Payload.(ConsistencySet)
	if ok && p.RepoSetupDelay != nil {
		d.org.SetSetupDelay(time.Duration(*p.RepoSetupDelay) * time.Second)
	}
	if ok && p.WorkflowRunDelay != nil {
		d.org.SetRunDelay(time.Duration(*p.WorkflowRunDelay) * time.Second)
	}
}
