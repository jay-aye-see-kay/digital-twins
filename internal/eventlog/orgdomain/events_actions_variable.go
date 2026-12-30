package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Configuration variables of GitHub Actions (card 379, docs/actions-config.md#variables):
// a repository's and an organisation's, which a workflow reads as `vars`. Events name one
// by its name, in any case, as both of GitHub's ways to change one do.

// Event types for configuration variables.
const (
	TypeActionsVariableCreated           eventlog.Type = "actions_variable_created"
	TypeActionsVariableUpdated           eventlog.Type = "actions_variable_updated"
	TypeActionsVariableDeleted           eventlog.Type = "actions_variable_deleted"
	TypeActionsVariableRepositoryAdded   eventlog.Type = "actions_variable_repository_added"
	TypeActionsVariableRepositoryRemoved eventlog.Type = "actions_variable_repository_removed"
)

func actionsVariablePayloads() []eventlog.Payload {
	return []eventlog.Payload{
		ActionsVariableCreated{}, ActionsVariableUpdated{}, ActionsVariableDeleted{},
		ActionsVariableRepositoryAdded{}, ActionsVariableRepositoryRemoved{},
	}
}

// ActionsVariableCreated is somebody who can write to a repository, or an owner of an
// organisation, making a variable.
type ActionsVariableCreated struct {
	// Repo, "owner/name", or Org: one of them.
	Repo  string `json:"repo,omitempty"`
	Org   string `json:"org,omitempty"`
	Name  string `json:"name"`
	Value string `json:"value"`
	// Visibility is an organisation's alone: "all", "private" or "selected", and then
	// SelectedRepositories, by "owner/name".
	Visibility           string   `json:"visibility,omitempty"`
	SelectedRepositories []string `json:"selected_repositories,omitzero"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableCreated) EventType() eventlog.Type { return TypeActionsVariableCreated }

// CheckVariableValue refuses an empty value too: whether GitHub takes one isn't said
// (V2), and gh refuses to send one.
func CheckVariableValue(value string) error {
	if value == "" {
		return fmt.Errorf("%w: a variable without a value", eventlog.ErrInvalid)
	}
	return checkActionsValue(value)
}

// ActionsVariableUpdated changes a variable: what isn't set stays. A new visibility
// other than "selected" forgets the selected repositories, and "selected" without them
// selects none (believed: the description lets them be left out).
type ActionsVariableUpdated struct {
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	Name string `json:"name"`
	// NewName renames it.
	NewName    *string `json:"new_name,omitempty"`
	Value      *string `json:"value,omitempty"`
	Visibility *string `json:"visibility,omitempty"`
	// SelectedRepositories, if not nil, are those selected from now on.
	SelectedRepositories []string `json:"selected_repositories,omitzero"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableUpdated) EventType() eventlog.Type { return TypeActionsVariableUpdated }

// ActionsVariableDeleted deletes a variable.
type ActionsVariableDeleted struct {
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	Name string `json:"name"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableDeleted) EventType() eventlog.Type { return TypeActionsVariableDeleted }

// ActionsVariableRepositoryAdded is an owner selecting one more repository for an
// organisation's variable whose visibility is "selected".
type ActionsVariableRepositoryAdded struct {
	Org  string `json:"org"`
	Name string `json:"name"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableRepositoryAdded) EventType() eventlog.Type {
	return TypeActionsVariableRepositoryAdded
}

// ActionsVariableRepositoryRemoved is the reverse.
type ActionsVariableRepositoryRemoved struct {
	Org  string `json:"org"`
	Name string `json:"name"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableRepositoryRemoved) EventType() eventlog.Type {
	return TypeActionsVariableRepositoryRemoved
}
