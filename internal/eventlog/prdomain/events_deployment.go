package prdomain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Deployments and their statuses (card 370, docs/domain-deployments.md): a
// request to deploy a commit to an environment, and what a deployment system
// then says of it. Nothing names a deployment system: a user with write or an
// App with the deployments permission does it the same way. Every rule here
// is believed, from GitHub's pinned description, its documentation and what
// people report of its answers; no capture has a deployment.

// The deployment domain's event types.
const (
	TypeDeploymentCreated       eventlog.Type = "deployment_created"
	TypeDeploymentStatusCreated eventlog.Type = "deployment_status_created"
	TypeDeploymentDeleted       eventlog.Type = "deployment_deleted"
)

func deploymentPayloads() []eventlog.Payload {
	return []eventlog.Payload{DeploymentCreated{}, DeploymentStatusCreated{}, DeploymentDeleted{}}
}

// What a deployment is given when its request doesn't say (the create body's
// defaults, documented).
const (
	DefaultDeploymentTask        = "deploy"
	DefaultDeploymentEnvironment = "production"
	// MaxDeploymentStatusDescription is the longest description a
	// deployment status may have (documented: "The maximum description
	// length is 140 characters").
	MaxDeploymentStatusDescription = 140
)

// DeploymentStatusState is a deployment status's state.
type DeploymentStatusState string

// The states a deployment status may be created with (the create body's
// enum). GraphQL's WAITING is an Actions job's, which waits for an
// environment's reviewers, and no API posts it.
const (
	DeploymentError      DeploymentStatusState = "error"
	DeploymentFailure    DeploymentStatusState = "failure"
	DeploymentInactive   DeploymentStatusState = "inactive"
	DeploymentInProgress DeploymentStatusState = "in_progress"
	DeploymentQueued     DeploymentStatusState = "queued"
	DeploymentPending    DeploymentStatusState = "pending"
	DeploymentSuccess    DeploymentStatusState = "success"
	// DeploymentWaiting is of a job's deployment while the job waits for its environment:
	// the twin's to say, and nobody else's (REST's enum hasn't got it).
	DeploymentWaiting DeploymentStatusState = "waiting"
)

// Deployment refusals, each beside the eventlog sentinel that classifies it.
var (
	// ErrDeploymentContexts is a deployment of a commit whose statuses and
	// check runs aren't all successful, among those it requires (GitHub's
	// 409 "Conflict: Commit status checks failed for <ref>.").
	ErrDeploymentContexts = errors.New("commit status checks failed")
	// ErrDeploymentActive is a deployment that can't be deleted, as it is
	// active and not the only one (GitHub's 422).
	ErrDeploymentActive = errors.New("an active deployment that isn't the only one")
	// ErrDeploymentUnmodelled is a case no source settles: the twin's
	// refusal, not GitHub's. An API answers it as not implemented
	// (DeploymentCase).
	ErrDeploymentUnmodelled = errors.New("deployment not modelled")
	// errDeploymentState is a state outside those a status may have.
	errDeploymentState = errors.New("deployment status state")
)

// UnmodelledDeployment refuses a case that no source settles, and says which.
func UnmodelledDeployment(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrDeploymentUnmodelled, fmt.Sprintf(format, args...))
}

// DeploymentCase is what an ErrDeploymentUnmodelled is about: what an API
// names in its own refusal.
func DeploymentCase(err error) string { return "deployments: " + caseOf(err, ErrDeploymentUnmodelled) }

// DeploymentCreated is someone asking for a commit to be deployed to an
// environment. Ref is what they named, a branch, a tag or a SHA, and SHA the
// commit it named then, which the deployment keeps. Task and Environment are
// never empty: the handler fills in GitHub's defaults.
//
// RequiredContexts is what the request asked GitHub to verify before it made
// the deployment: nil for every context the commit has, an empty list for
// none. AutoMerge is the request's auto_merge, nil for GitHub's default,
// true: the twin makes no merge, and refuses a deployment that would call for
// one (docs/domain-deployments.md#auto-merge).
//
// Payload is the request's payload as JSON, an object or a string; empty for
// none. ProductionEnvironment is nil when the request didn't say: it is then
// true for the environment "production" alone (Production).
type DeploymentCreated struct {
	Repo                  string          `json:"repo"`
	Ref                   string          `json:"ref"`
	SHA                   string          `json:"sha"`
	Task                  string          `json:"task"`
	Environment           string          `json:"environment"`
	Description           *string         `json:"description,omitempty"`
	Payload               json.RawMessage `json:"payload,omitempty"`
	TransientEnvironment  bool            `json:"transient_environment,omitempty"`
	ProductionEnvironment *bool           `json:"production_environment,omitempty"`
	RequiredContexts      []string        `json:"required_contexts,omitzero"`
	AutoMerge             *bool           `json:"auto_merge,omitempty"`
	// Job is the job of a workflow run, by its check run, whose deployment this is: one
	// that the twin makes as the job is queued (actions_environment.go), 0 for any other.
	Job int64 `json:"job,omitempty"`
}

// EventType implements eventlog.Payload.
func (DeploymentCreated) EventType() eventlog.Type { return TypeDeploymentCreated }

// Production is whether the deployment's environment is one that end users
// use: what the request said, or "true when environment is production and
// false otherwise" (documented).
func (p DeploymentCreated) Production() bool {
	if p.ProductionEnvironment != nil {
		return *p.ProductionEnvironment
	}
	return p.Environment == DefaultDeploymentEnvironment
}

// DeploymentStatusCreated is a deployment system saying how a deployment
// goes. Environment, when set, renames the deployment's environment from then
// on (documented: it "can be changed when setting a deploy status").
// LogURL is also the status's target_url, which it replaces; TargetURL is
// the older parameter, used when no LogURL is given. AutoInactive is nil when
// the request didn't say, which is true (AutoInactivates).
type DeploymentStatusCreated struct {
	Repo           string                `json:"repo"`
	Deployment     int64                 `json:"deployment"`
	State          DeploymentStatusState `json:"state"`
	Description    *string               `json:"description,omitempty"`
	Environment    *string               `json:"environment,omitempty"`
	EnvironmentURL *string               `json:"environment_url,omitempty"`
	LogURL         *string               `json:"log_url,omitempty"`
	TargetURL      *string               `json:"target_url,omitempty"`
	AutoInactive   *bool                 `json:"auto_inactive,omitempty"`
}

// EventType implements eventlog.Payload.
func (DeploymentStatusCreated) EventType() eventlog.Type { return TypeDeploymentStatusCreated }

// AutoInactivates is whether the status, once successful, makes the earlier
// deployments to its environment inactive: "Default: true" (documented).
func (p DeploymentStatusCreated) AutoInactivates() bool {
	return p.State == DeploymentSuccess && (p.AutoInactive == nil || *p.AutoInactive)
}

// DeploymentDeleted is someone deleting a deployment, with its statuses.
type DeploymentDeleted struct {
	Repo       string `json:"repo"`
	Deployment int64  `json:"deployment"`
}

// EventType implements eventlog.Payload.
func (DeploymentDeleted) EventType() eventlog.Type { return TypeDeploymentDeleted }

// Valid is what is wrong with the request itself.
func (p DeploymentCreated) Valid() error {
	if p.Ref == "" || p.Task == "" || p.Environment == "" {
		return fmt.Errorf("%w: a deployment needs a ref, a task and an environment", eventlog.ErrInvalid)
	}
	if len(p.Payload) > 0 {
		return checkDeploymentPayload(p.Payload)
	}
	return nil
}

// Merges says that the request is for GitHub to merge the default branch into what it deploys first, if
// that is behind.
func (p DeploymentCreated) Merges() bool { return p.AutoMerge == nil || *p.AutoMerge }

// checkDeploymentPayload takes a JSON object or a JSON string (the body's
// oneOf).
func checkDeploymentPayload(raw json.RawMessage) error {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("%w: a deployment's payload isn't JSON: %w", eventlog.ErrInvalid, err)
	}
	switch v.(type) {
	case map[string]any, string:
		return nil
	}
	return fmt.Errorf("%w: a deployment's payload is an object or a string", eventlog.ErrInvalid)
}

// DeploymentContext is one of a commit's contexts as the 409 lists it: the
// latest status of a context, or a check run.
type DeploymentContext struct {
	Context string
	State   StatusState
}

// failedDeploymentContexts says whether the contexts a deployment's request
// requires aren't all successful. required is the request's
// required_contexts, nil for all of them. A context is matched ignoring case,
// as statuses are. A required context that the commit doesn't have is
// unmodelled: GitHub's documentation lets a request "specify contexts that
// have not yet been submitted", and doesn't say what comes of it.
func failedDeploymentContexts(all []DeploymentContext, required []string) (bool, error) {
	failed := func(c DeploymentContext) bool { return c.State != StatusSuccess }
	if required == nil {
		return slices.ContainsFunc(all, failed), nil
	}
	bad := false
	for _, name := range required {
		named := slices.DeleteFunc(slices.Clone(all), func(c DeploymentContext) bool { return !strings.EqualFold(c.Context, name) })
		if len(named) == 0 {
			return false, UnmodelledDeployment("required context %q, which the commit doesn't have: what GitHub answers isn't known", name)
		}
		bad = bad || slices.ContainsFunc(named, failed)
	}
	return bad, nil
}

// deploymentContextsError carries the commit's contexts as they were when
// the deployment was refused: a later read can find others.
type deploymentContextsError struct {
	ref      string
	contexts []DeploymentContext
}

func (e *deploymentContextsError) Error() string {
	return fmt.Sprintf("%v for %s", ErrDeploymentContexts, e.ref)
}
func (*deploymentContextsError) Unwrap() error { return ErrDeploymentContexts }

// RefusedDeploymentContexts are the commit's contexts that an
// ErrDeploymentContexts found, all of them, as GitHub's 409 lists them.
func RefusedDeploymentContexts(err error) []DeploymentContext {
	if refusal, ok := errors.AsType[*deploymentContextsError](err); ok {
		return slices.Clone(refusal.contexts)
	}
	return nil
}

// Meets refuses a deployment of a commit with these contexts, all that it has.
func (p DeploymentCreated) Meets(all []DeploymentContext) error {
	failed, err := failedDeploymentContexts(all, p.RequiredContexts)
	if err != nil {
		return err
	}
	if failed {
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, &deploymentContextsError{ref: p.Ref, contexts: all})
	}
	return nil
}

// Valid is what is wrong with the status itself. own says that the twin makes it.
func (p DeploymentStatusCreated) Valid(own bool) error {
	switch p.State {
	case DeploymentError, DeploymentFailure, DeploymentInactive, DeploymentInProgress, DeploymentQueued, DeploymentPending, DeploymentSuccess:
	case DeploymentWaiting:
		if !own {
			return fmt.Errorf("%w: %w %q is GitHub Actions' to say, of a job that waits", eventlog.ErrInvalid, errDeploymentState, p.State)
		}
	default:
		return fmt.Errorf("%w: %w %q", eventlog.ErrInvalid, errDeploymentState, p.State)
	}
	if p.Description != nil && utf8.RuneCountInString(*p.Description) > MaxDeploymentStatusDescription {
		return fmt.Errorf("%w: a deployment status's description is at most %d characters", eventlog.ErrInvalid, MaxDeploymentStatusDescription)
	}
	if p.Environment != nil && *p.Environment == "" {
		return fmt.Errorf("%w: a deployment status's environment, when named, isn't empty", eventlog.ErrInvalid)
	}
	return nil
}

// Refuses is GitHub's rule for deleting a deployment (documented): the
// repository's only one whatever its state, else only one that isn't active.
// Active is one whose latest status is successful. Two cases are unmodelled:
// one with no status at all, which the documentation's "inactive" doesn't
// cover, and an active one that is the only one of its environment and not of
// its repository, where GitHub's message ("unless it is the only deployment
// in a given environment", reported) and its documentation ("if the
// repository only has one deployment") disagree.
func (p DeploymentDeleted) Refuses(state DeploymentStatusState, only, onlyInEnvironment bool) error {
	if only {
		return nil
	}
	switch state {
	case "":
		return UnmodelledDeployment("deleting a deployment that has no status and isn't the repository's only one")
	case DeploymentSuccess:
		if onlyInEnvironment {
			return UnmodelledDeployment("deleting an active deployment that is the only one of its environment and not of its repository")
		}
		return fmt.Errorf("%w: %w: deployment %d", eventlog.ErrInvalid, ErrDeploymentActive, p.Deployment)
	case DeploymentError, DeploymentFailure, DeploymentInactive, DeploymentInProgress, DeploymentQueued, DeploymentPending, DeploymentWaiting:
	}
	return nil
}

// CompactDeploymentPayload is a deployment's payload as its event keeps it:
// the JSON without insignificant space, so one request has one event.
func CompactDeploymentPayload(raw []byte) (json.RawMessage, error) {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return nil, fmt.Errorf("%w: a deployment's payload isn't JSON: %w", eventlog.ErrInvalid, err)
	}
	return b.Bytes(), nil
}
