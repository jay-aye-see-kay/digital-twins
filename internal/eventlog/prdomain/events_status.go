package prdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeStatusPosted is a commit status posted on a commit of a repository
// (POST /repos/{owner}/{repo}/statuses/{sha}, card 139).
const TypeStatusPosted eventlog.Type = "status_posted"

func statusPayloads() []eventlog.Payload {
	return []eventlog.Payload{StatusPosted{}}
}

// StatusState is a commit status's state.
type StatusState string

// The states a commit status may be posted with (the create body's enum).
const (
	StatusError   StatusState = "error"
	StatusFailure StatusState = "failure"
	StatusPending StatusState = "pending"
	StatusSuccess StatusState = "success"
)

// MaxStatusesPerContext is how many statuses one commit may have for one
// context (GitHub's docs: "a maximum of 1000 statuses per sha and context
// within a repository").
const MaxStatusesPerContext = 1000

// ErrStatusLimit is a status beyond MaxStatusesPerContext for its commit
// and context. It wraps eventlog.ErrInvalid.
var ErrStatusLimit = fmt.Errorf("%w: this commit has the most statuses its context may have", eventlog.ErrInvalid)

// errStatusState is a state outside the four a status may have.
var errStatusState = errors.New("status state")

// StatusPosted is someone posting a commit status: a state for one context
// on one commit, with an optional description and link. Who produces it is
// not modelled: any CI system, App or person with the right to post does it
// the same way (docs/domain-checks.md). What the commit's combined state is,
// and which status is the latest for its context, the projection derives.
//
// Context is never empty: the handler fills in GitHub's "default". It is
// matched case-insensitively (the docs: "This field is case-insensitive"),
// so "CI/build" and "ci/build" are one context, named as its latest status
// names it.
type StatusPosted struct {
	Repo        string      `json:"repo"`
	SHA         string      `json:"sha"`
	State       StatusState `json:"state"`
	Context     string      `json:"context"`
	Description *string     `json:"description,omitempty"`
	TargetURL   *string     `json:"target_url,omitempty"`
}

// EventType implements eventlog.Payload.
func (StatusPosted) EventType() eventlog.Type { return TypeStatusPosted }

// Valid is what is wrong with the status itself.
func (p StatusPosted) Valid() error {
	switch p.State {
	case StatusError, StatusFailure, StatusPending, StatusSuccess:
	default:
		return fmt.Errorf("%w: %w %q (want error, failure, pending or success)", eventlog.ErrInvalid, errStatusState, p.State)
	}
	if p.Context == "" {
		return fmt.Errorf("%w: a status needs a context", eventlog.ErrInvalid)
	}
	return nil
}

func (p StatusPosted) apply(d *Domain, ev eventlog.Event) {
	rs := d.state(p.Repo)
	if rs.statuses == nil {
		rs.statuses = map[string]int{}
	}
	rs.statuses[statusKey(p.SHA, p.Context)]++
	app := ""
	if d.org.IsBot(ev.Actor) {
		app = appSlug(ev.Actor)
	}
	rs.noteStatus(p, app)
}

// statusKey is a commit's context, case-folded, as the limit counts it.
func statusKey(sha, context string) string { return sha + "\x00" + fold(context) }
