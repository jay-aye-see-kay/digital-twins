package prdomain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
)

// Runs that somebody asks for (card 338, docs/actions.md#dispatches): a workflow by its file
// on a branch or a tag, and whatever workflows are for an event of the caller's own. The run
// follows the event, as a push's does (prproj, run_starts.go). "workflow_dispatch and
// repository_dispatch events always create workflow runs", so a job's own token starts them too.

// Event types for dispatches.
const (
	// TypeWorkflowDispatched is somebody running a workflow by hand.
	TypeWorkflowDispatched eventlog.Type = "workflow_dispatched"
	// TypeRepositoryDispatched is somebody sending a repository an event of their own.
	TypeRepositoryDispatched eventlog.Type = "repository_dispatched"
)

// Why a dispatch isn't taken, each wrapped with an eventlog kind.
var (
	// ErrDispatchRefused is GitHub's refusal of a dispatch. What follows its words is
	// GitHub's message, remembered and not captured (A70; DispatchCase).
	ErrDispatchRefused = errors.New("dispatch refused")
	// ErrDispatchUnmodelled is a dispatch that GitHub takes, or may take, and the twin can't
	// make the run of: the twin's refusal, before anything is recorded.
	ErrDispatchUnmodelled = errors.New("dispatch not modelled")
)

// GitHub's messages for a dispatch it refuses (remembered, A70), but for those on an input
// (workflowplan.Dispatch).
const (
	MsgNoRef          = "No ref found for: %s"
	MsgNoTrigger      = "Workflow does not have 'workflow_dispatch' trigger"
	MsgDispatchOff    = "Cannot trigger a 'workflow_dispatch' on a disabled workflow"
	MsgFileRefused    = "failed to parse workflow: %s" // its reasons are the twin's words
	msgInputsTooLarge = "inputs are too large."
	msgManyProperties = "Invalid request.\n\nNo more than %d properties are allowed; %d were supplied." // as its schema check words it
	msgLongText       = "Invalid request.\n\nOnly %d characters are allowed; %d were supplied."
	msgShortText      = "Invalid request.\n\nAt least 1 characters are required; only 0 were supplied."
	msgPayloadLarge   = "client_payload is too large."
)

// The pages' limits on what a dispatch sends.
const (
	maxDispatchInputs  = 25
	maxDispatchPayload = 65535 // characters, of all inputs or of the client_payload
	maxClientPayload   = 10    // members
	maxEventType       = 100   // characters
)

// RefusedDispatch is a refusal of GitHub's, of an eventlog kind.
func RefusedDispatch(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", kind, ErrDispatchRefused, fmt.Sprintf(format, args...))
}

// UnmodelledDispatch is one of the twin's own.
func UnmodelledDispatch(format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrDispatchUnmodelled, fmt.Sprintf(format, args...))
}

// DispatchRefusal is GitHub's message for an ErrDispatchRefused.
func DispatchRefusal(err error) string { return caseOf(err, ErrDispatchRefused) }

// DispatchCase is what an ErrDispatchUnmodelled is about: what an API names in its own
// refusal.
func DispatchCase(err error) string { return "dispatch: " + caseOf(err, ErrDispatchUnmodelled) }

// WorkflowDispatched is someone with write, or an App or a job's token with actions at
// write, running a workflow of the repository by its file's path. It is refused where GitHub
// makes no run, and where the twin can't make the one GitHub does.
type WorkflowDispatched struct {
	Repo string `json:"repo"`
	Path string `json:"path"`
	// Ref is the branch or tag it runs on, whole: refs/heads/main. The file is that commit's.
	Ref string `json:"ref"`
	// Inputs are those sent, each as a text. A default isn't there: the file says it.
	Inputs map[string]string `json:"inputs,omitempty"`
	// ReturnRunDetails is that the caller asked which run it is. Where the harness tells of
	// the runs (orgdomain.WorkflowRunsSet) nobody can say, and it is refused.
	ReturnRunDetails bool `json:"return_run_details,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowDispatched) EventType() eventlog.Type { return TypeWorkflowDispatched }

// RepositoryDispatched is someone with write, or an App or a job's token with contents at
// write, sending the repository an event of a type of their own. The workflows of the default
// branch that listen for it run, and Apps are told. That none does is no refusal.
type RepositoryDispatched struct {
	Repo string `json:"repo"`
	// Type is the caller's `event_type`, which a workflow's `types` may name.
	Type string `json:"event_type"`
	// ClientPayload is any JSON object, nil if none was sent.
	ClientPayload json.RawMessage `json:"client_payload,omitempty"`
}

// EventType implements eventlog.Payload.
func (RepositoryDispatched) EventType() eventlog.Type { return TypeRepositoryDispatched }

// Valid is what is wrong with the inputs, before the file is looked at.
func (p WorkflowDispatched) Valid() error {
	switch {
	case len(p.Inputs) > maxDispatchInputs:
		return RefusedDispatch(eventlog.ErrInvalid, msgManyProperties, maxDispatchInputs, len(p.Inputs))
	case jsonLength(p.Inputs) > maxDispatchPayload:
		return RefusedDispatch(eventlog.ErrInvalid, msgInputsTooLarge)
	}
	return nil
}

// Valid is what is wrong with the event sent.
func (p RepositoryDispatched) Valid() error {
	var members map[string]json.RawMessage
	switch n := utf8.RuneCountInString(p.Type); {
	case n == 0:
		return RefusedDispatch(eventlog.ErrInvalid, msgShortText)
	case n > maxEventType:
		return RefusedDispatch(eventlog.ErrInvalid, msgLongText, maxEventType, n)
	case p.ClientPayload == nil:
		return nil
	case json.Unmarshal(p.ClientPayload, &members) != nil || members == nil:
		return fmt.Errorf("%w: client_payload isn't a JSON object", eventlog.ErrInvalid)
	case len(members) > maxClientPayload:
		return RefusedDispatch(eventlog.ErrInvalid, msgManyProperties, maxClientPayload, len(members))
	case jsonLength(p.ClientPayload) > maxDispatchPayload:
		return RefusedDispatch(eventlog.ErrInvalid, msgPayloadLarge)
	}
	return nil
}

// jsonLength is how many characters a value has as JSON.
func jsonLength(v any) int {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return 0 // of texts, or JSON already
	}
	return utf8.RuneCount(bytes.TrimSpace(b.Bytes()))
}

// isDispatch says that an event starts runs whoever caused it, a job with its own token too.
func isDispatch(event string) bool {
	return event == workflowfile.EventDispatch || event == workflowfile.EventRepoDispatch
}
