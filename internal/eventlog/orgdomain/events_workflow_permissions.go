package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// TypeWorkflowPermissionsSet is a change to what the token of a workflow's jobs may do
// where the workflow doesn't say.
const TypeWorkflowPermissionsSet eventlog.Type = "workflow_permissions_set"

func workflowPermissionsPayloads() []eventlog.Payload {
	return []eventlog.Payload{WorkflowPermissionsSet{}}
}

// ErrWorkflowPermissionsHeld means a repository asked for more than its organisation
// lets its repositories have ("Conflict response when changing a setting is prevented by
// the owning organization").
var ErrWorkflowPermissionsHeld = errors.New("the organization's setting for workflow permissions is more restrictive")

// WorkflowPermissions are GitHub's two settings of an organisation or a repository
// (docs/actions.md#job-tokens). The zero value is what a new organisation and a person's
// new repository have: "GITHUB_TOKEN only has read access for the contents and packages
// scopes", and "workflows are not allowed to create or approve pull requests".
type WorkflowPermissions struct {
	// Write gives a job's token write to everything unless its workflow says otherwise.
	Write bool
	// Approve lets it create and approve pull requests.
	Approve bool
}

// Level is the default as REST has it.
func (w WorkflowPermissions) Level() string {
	if w.Write {
		return levelWrite
	}
	return levelRead
}

// Of is what a repository has, own being its own setting, nil if nobody set it, and w its
// organisation's: "inherited from what is configured in the organization settings", and if
// that is the restrictive one "the same option is selected" in the repository. That both
// settings are held so is believed: the pages say it of the first.
func (w WorkflowPermissions) Of(own *WorkflowPermissions) WorkflowPermissions {
	if own == nil {
		return w
	}
	return WorkflowPermissions{Write: own.Write && w.Write, Approve: own.Approve && w.Approve}
}

// WorkflowPermissionsSet is an administrator of a repository, or an owner of an
// organisation, choosing them. What isn't set stays.
type WorkflowPermissionsSet struct {
	// Repo, "owner/name", or Org: one of them.
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	// Default is "read" or "write".
	Default *string `json:"default_workflow_permissions,omitempty"`
	Approve *bool   `json:"can_approve_pull_request_reviews,omitempty"`
}

// EventType implements eventlog.Payload.
func (WorkflowPermissionsSet) EventType() eventlog.Type { return TypeWorkflowPermissionsSet }

// Change is the settings after the event, given those before it.
func (p WorkflowPermissionsSet) Change(w WorkflowPermissions) WorkflowPermissions {
	if p.Default != nil {
		w.Write = *p.Default == levelWrite
	}
	if p.Approve != nil {
		w.Approve = *p.Approve
	}
	return w
}

func (p WorkflowPermissionsSet) check(d *Domain, ev eventlog.Event) error {
	switch {
	case (p.Repo == "") == (p.Org == ""):
		return fmt.Errorf("%w: workflow permissions are a repository's or an organisation's, not both or neither", eventlog.ErrInvalid)
	case p.Default == nil && p.Approve == nil:
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	case p.Default != nil && *p.Default != levelRead && *p.Default != levelWrite:
		return fmt.Errorf("%w: default workflow permissions %q (want read or write)", eventlog.ErrInvalid, *p.Default)
	case p.Org != "":
		_, err := d.requireOwner(p.Org, ev)
		return err
	}
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if o := d.orgs[fold(r.owner)]; r.ownerIsOrg && (p.Default != nil && *p.Default == levelWrite && !o.workflows.Write || p.Approve != nil && *p.Approve && !o.workflows.Approve) {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrWorkflowPermissionsHeld, r.owner)
	}
	return nil
}

func (p WorkflowPermissionsSet) apply(d *Domain, _ eventlog.Event) {
	if p.Org != "" {
		o := d.orgs[fold(p.Org)]
		o.workflows = p.Change(o.workflows)
		return
	}
	r := d.repos[fold(p.Repo)]
	now := p.Change(d.workflowPermissions(r))
	r.workflows = &now
}

func (d *Domain) workflowPermissions(r *repo) WorkflowPermissions {
	if !r.ownerIsOrg {
		if r.workflows == nil {
			return WorkflowPermissions{}
		}
		return *r.workflows
	}
	return d.orgs[fold(r.owner)].workflows.Of(r.workflows)
}

// WorkflowPermissions are those a repository has now, from its own settings and its
// organisation's.
func (d *Domain) WorkflowPermissions(fullName string) WorkflowPermissions {
	if r := d.repos[fold(fullName)]; r != nil {
		return d.workflowPermissions(r)
	}
	return WorkflowPermissions{}
}
