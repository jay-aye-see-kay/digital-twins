package prdomain

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowfile"
	"github.com/jay-aye-see-kay/digital-twins/internal/github/workflowplan"
	"github.com/jay-aye-see-kay/digital-twins/internal/gitmodel"
)

// Runs that somebody asks for (card 338, docs/actions.md#dispatches): a workflow by its file
// on a branch or a tag, and whatever workflows are for an event of the caller's own. The run
// follows the event, as a push's does (startRuns). "workflow_dispatch and repository_dispatch
// events always create workflow runs", so a job's own token starts them too.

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
	msgNoRef          = "No ref found for: %s"
	msgNoTrigger      = "Workflow does not have 'workflow_dispatch' trigger"
	msgDispatchOff    = "Cannot trigger a 'workflow_dispatch' on a disabled workflow"
	msgFileRefused    = "failed to parse workflow: %s" // its reasons are the twin's words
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

func refusedDispatch(kind error, format string, args ...any) error {
	return fmt.Errorf("%w: %w: %s", kind, ErrDispatchRefused, fmt.Sprintf(format, args...))
}

func unmodelledDispatch(format string, args ...any) error {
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

func (p WorkflowDispatched) check(d *Domain, ev eventlog.Event) error {
	a, err := d.actionsWriter(ev, p.Repo)
	if err != nil {
		return err
	}
	starts := d.org.StartsRuns(p.Repo)
	if err := p.checkAsked(d, a, starts); err != nil {
		return err
	}
	t, at, err := d.dispatched(ev, p)
	if err != nil || !starts {
		return err
	}
	// Whether the run can be made is asked of what will make it.
	missing := d.trial(ev, t, at)
	switch {
	case missing == nil:
		return nil
	case missing.Whose == workflowfile.GitHub:
		return refusedDispatch(eventlog.ErrInvalid, msgFileRefused, strings.Join(missing.Why, "; "))
	}
	return unmodelledDispatch("%s: %s", p.Path, strings.Join(missing.Why, "; "))
}

// checkAsked checks the workflow and the request, before its file is looked at.
func (p WorkflowDispatched) checkAsked(d *Domain, a access, starts bool) error {
	wf := a.rs.checks().workflow(p.Path)
	// "This event will only trigger a workflow run if the workflow file exists on the default
	// branch", and "Once a workflow has run at least once, you can dispatch it against any
	// branch or tag via the GitHub API".
	if !d.hasWorkflowFile(a, p.Path) && (wf == nil || wf.maxRun == 0) {
		return fmt.Errorf("%w: workflow %q in %s, whose default branch hasn't the file, and which never ran", eventlog.ErrReference, p.Path, p.Repo)
	}
	_, told := d.org.RunsSwitch()
	_, said := told[a.info.FullName]
	switch {
	case a.info.Fork && !starts && !said:
		return unmodelledDispatch("%s is a fork whose workflows nobody has turned on (open question A33)", p.Repo)
	case !starts && p.ReturnRunDetails:
		return unmodelledDispatch("the answer names the run, and the harness said that it tells of the runs of %s itself", p.Repo)
	case wf != nil && wf.disabled:
		return fmt.Errorf("%w: %w: %w: %s", eventlog.ErrNotAllowed, ErrWorkflowDisabled, ErrDispatchRefused, msgDispatchOff)
	case len(p.Inputs) > maxDispatchInputs:
		return refusedDispatch(eventlog.ErrInvalid, msgManyProperties, maxDispatchInputs, len(p.Inputs))
	case jsonLength(p.Inputs) > maxDispatchPayload:
		return refusedDispatch(eventlog.ErrInvalid, msgInputsTooLarge)
	}
	return nil
}

func (WorkflowDispatched) apply(*Domain, eventlog.Event) {}

func (p RepositoryDispatched) check(d *Domain, ev eventlog.Event) error {
	need := orgdomain.Write
	if d.org.IsBot(ev.Actor) {
		need = orgdomain.Read
	}
	a, err := d.repoAccess(ev, p.Repo, need)
	if err != nil {
		return err
	}
	if d.org.IsBot(ev.Actor) && orgdomain.LevelRank(d.org.BotGrant(ev, p.Repo, "contents")) < orgdomain.LevelRank("write") {
		return fmt.Errorf("%w: %q needs contents at write on %s", eventlog.ErrNotAllowed, ev.Actor, a.info.FullName)
	}
	var members map[string]json.RawMessage
	switch n := utf8.RuneCountInString(p.Type); {
	case n == 0:
		return refusedDispatch(eventlog.ErrInvalid, msgShortText)
	case n > maxEventType:
		return refusedDispatch(eventlog.ErrInvalid, msgLongText, maxEventType, n)
	case p.ClientPayload == nil:
		return nil
	case json.Unmarshal(p.ClientPayload, &members) != nil || members == nil:
		return fmt.Errorf("%w: client_payload isn't a JSON object", eventlog.ErrInvalid)
	case len(members) > maxClientPayload:
		return refusedDispatch(eventlog.ErrInvalid, msgManyProperties, maxClientPayload, len(members))
	case jsonLength(p.ClientPayload) > maxDispatchPayload:
		return refusedDispatch(eventlog.ErrInvalid, msgPayloadLarge)
	}
	return nil
}

func (RepositoryDispatched) apply(*Domain, eventlog.Event) {}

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

// refAsked is the commit of a branch or a tag by its full name, its short name, and which of
// the two it is.
func (d *Domain) refAsked(rs *repoState, ref string) (c *gitmodel.Commit, name, kind string, ok bool) {
	name, isBranch := strings.CutPrefix(ref, gitmodel.HeadsPrefix)
	kind = refBranch
	if !isBranch {
		kind = refTag
		if name, ok = strings.CutPrefix(ref, gitmodel.TagsPrefix); !ok {
			return nil, "", "", false
		}
	}
	g := d.git(rs)
	object, there := g.RefMap()[ref]
	if !there {
		return nil, "", "", false
	}
	c, ok = commitAt(g, object)
	return c, name, kind, ok
}

// fileDispatched is the file that a dispatch runs, at a commit, with what was sent for the
// inputs it declares, or why GitHub makes no run of it.
func (d *Domain) fileDispatched(c *gitmodel.Commit, p WorkflowDispatched) (workflowAt, workflowplan.Dispatched, error) {
	var none workflowplan.Dispatched
	files := d.workflowsOf(c)
	i := slices.IndexFunc(files, func(at workflowAt) bool { return at.path == p.Path })
	if i < 0 {
		return workflowAt{}, none, refusedDispatch(eventlog.ErrInvalid, msgNoTrigger)
	}
	at := files[i]
	if len(at.unread) > 0 && at.unread[0].Reason.Whose() == workflowfile.GitHub {
		return at, none, refusedDispatch(eventlog.ErrInvalid, msgFileRefused, strings.Join(texts(at.unread), "; "))
	}
	on := slices.IndexFunc(at.on, func(on workflowfile.Trigger) bool { return on.Event == workflowfile.EventDispatch })
	switch {
	case on < 0 && at.known:
		return at, none, refusedDispatch(eventlog.ErrInvalid, msgNoTrigger)
	case len(at.unread) > 0:
		return at, none, unmodelledDispatch("%s: %s", p.Path, strings.Join(texts(at.unread), "; "))
	}
	inputs, err := workflowplan.Dispatch(at.on[on].Inputs, p.Inputs)
	switch {
	case errors.Is(err, workflowplan.ErrInputRefused):
		return at, none, refusedDispatch(eventlog.ErrInvalid, "%s", caseOf(err, workflowplan.ErrInputRefused))
	case err != nil:
		return at, none, unmodelledDispatch("%v", err)
	}
	return at, inputs, nil
}

// dispatched is a workflow_dispatch as something one workflow runs for, with its file, or
// why GitHub makes no run of it.
func (d *Domain) dispatched(ev eventlog.Event, p WorkflowDispatched) (trigger, workflowAt, error) {
	rs := d.state(p.Repo)
	c, name, kind, ok := d.refAsked(rs, p.Ref)
	if !ok {
		return trigger{}, workflowAt{}, refusedDispatch(eventlog.ErrReference, msgNoRef, p.Ref)
	}
	at, inputs, err := d.fileDispatched(c, p)
	if err != nil {
		return trigger{}, at, err
	}
	t := trigger{
		rs: rs, event: workflowfile.EventDispatch, actor: ev.Actor, sha: c.SHA, branch: name, from: c, ref: p.Ref, path: p.Path,
		title:  cmp.Or(at.workflow.Name, p.Path), // remembered (A72)
		admits: anyDispatch, dispatch: &inputs.Context,
	}
	sent := workflowplan.Null()
	if inputs.Texts != nil {
		sent = workflowplan.Texts(inputs.Texts)
	}
	t.known = func() map[string]workflowplan.Value {
		known := d.knownOf(rs, c, name, kind)
		return d.withEvent(rs, t.event, ev.Actor, known, "", field("inputs", sent), field("ref", workflowplan.Text(p.Ref)), field("workflow", workflowplan.Text(p.Path)))
	}
	return t, at, nil
}

// knownOf is what `github` has of the ref that a dispatch runs on.
func (d *Domain) knownOf(rs *repoState, c *gitmodel.Commit, name, kind string) map[string]workflowplan.Value {
	known := map[string]workflowplan.Value{ctxSHA: workflowplan.Text(c.SHA), ctxRefType: workflowplan.Text(kind)}
	if kind == refBranch {
		known["ref_protected"] = workflowplan.Bool(len(d.layers(rs, name)) > 0)
	}
	return known
}

func anyDispatch(workflowfile.Trigger) (bool, error) { return true, nil }

// trial is why startFile wouldn't start the run, nil if it would. Nothing is kept of it.
func (d *Domain) trial(ev eventlog.Event, t trigger, at workflowAt) *NotStarted {
	starting, notStarted, standing := d.starting, t.rs.notStarted, t.rs.standing
	defer func() { d.starting, t.rs.notStarted, t.rs.standing = starting, notStarted, standing }()
	d.starting, t.rs.notStarted, t.rs.standing = nil, nil, nil // whoever asks for a run minds
	d.startFile(ev, t, at)
	if len(t.rs.notStarted) == 0 {
		return nil
	}
	return &t.rs.notStarted[0]
}

// dispatchTriggers are what a dispatch starts.
func (d *Domain) dispatchTriggers(ev eventlog.Event) []trigger {
	switch p := ev.Payload.(type) {
	case WorkflowDispatched:
		if !d.org.StartsRuns(p.Repo) {
			return nil
		}
		if t, _, err := d.dispatched(ev, p); err == nil { // as it was checked
			return []trigger{t}
		}
	case RepositoryDispatched:
		return d.repositoryDispatched(ev, p)
	}
	return nil
}

// repositoryDispatched is a repository_dispatch: "Last commit on default branch", and the
// files that are there.
func (d *Domain) repositoryDispatched(ev eventlog.Event, p RepositoryDispatched) []trigger {
	rs := d.state(p.Repo)
	info, _ := d.org.Repo(p.Repo)
	tip, ok := d.git(rs).Tip(info.DefaultBranch)
	if !ok || !d.org.StartsRuns(p.Repo) {
		return nil
	}
	t := trigger{
		rs: rs, event: workflowfile.EventRepoDispatch, activity: p.Type, actor: ev.Actor, sha: tip.SHA, branch: info.DefaultBranch, from: tip,
		ref: gitmodel.HeadsPrefix + info.DefaultBranch, title: p.Type, admits: anyDispatch,
	}
	t.known = func() map[string]workflowplan.Value {
		sent := workflowplan.Null()
		if p.ClientPayload != nil {
			sent, _ = workflowplan.FromJSON(string(p.ClientPayload)) // not known where it can't be told
		}
		return d.withEvent(rs, t.event, ev.Actor, d.knownOf(rs, tip, info.DefaultBranch, refBranch), p.Type,
			field("branch", workflowplan.Text(info.DefaultBranch)), field("client_payload", sent))
	}
	return []trigger{t}
}
