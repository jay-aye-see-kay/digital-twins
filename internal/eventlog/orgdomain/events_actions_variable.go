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

func (p ActionsVariableCreated) check(d *Domain, ev eventlog.Event) error {
	k := variablesKind()
	at, err := d.requireActionsWriter(k, p.Repo, p.Org, ev)
	if err != nil {
		return err
	}
	if err := k.checkNew(at, p.Name); err != nil {
		return err
	}
	if err := checkVariableValue(p.Value); err != nil {
		return err
	}
	return d.checkVisibility(at, p.Visibility, p.SelectedRepositories)
}

// checkVariableValue refuses an empty value too: whether GitHub takes one isn't said
// (V2), and gh refuses to send one.
func checkVariableValue(value string) error {
	if value == "" {
		return fmt.Errorf("%w: a variable without a value", eventlog.ErrInvalid)
	}
	return checkActionsValue(value)
}

func (p ActionsVariableCreated) apply(d *Domain, _ eventlog.Event) {
	k := variablesKind()
	at := d.actionsOwnerOf(p.Repo, p.Org)
	v := &actionsValue{value: p.Value, visibility: p.Visibility}
	if at.org != nil {
		v.selected, _ = d.selection(at.org, p.SelectedRepositories)
	}
	k.put(at, p.Name, v)
}

// actionsOwnerOf is the repository or the organisation of an event that was checked.
func (d *Domain) actionsOwnerOf(repoName, orgLogin string) actionsOwner {
	if orgLogin != "" {
		return actionsOwner{org: d.orgs[fold(orgLogin)]}
	}
	return actionsOwner{repo: d.repos[fold(repoName)]}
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

func (p ActionsVariableUpdated) check(d *Domain, ev eventlog.Event) error {
	k := variablesKind()
	at, v, err := d.requireActionsValue(k, p.Repo, p.Org, p.Name, ev)
	if err != nil {
		return err
	}
	if p.NewName == nil && p.Value == nil && p.Visibility == nil && p.SelectedRepositories == nil {
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	}
	if p.NewName != nil && ActionsName(*p.NewName) != ActionsName(p.Name) {
		if err := k.checkNew(at, *p.NewName); err != nil {
			return err
		}
	}
	if p.Value != nil {
		if err := checkVariableValue(*p.Value); err != nil {
			return err
		}
	}
	return d.checkVisibility(at, p.visibilityAfter(at, v), p.selectedAfter(at, v))
}

// visibilityAfter is the variable's visibility once the event is applied, and
// selectedAfter the repositories it names for it: nil if it keeps those it has.
func (p ActionsVariableUpdated) visibilityAfter(at actionsOwner, v *actionsValue) string {
	if p.Visibility != nil || at.repo != nil && p.SelectedRepositories != nil {
		return valueOf(p.Visibility)
	}
	return v.visibility
}

func (p ActionsVariableUpdated) selectedAfter(at actionsOwner, v *actionsValue) []string {
	if p.SelectedRepositories != nil || at.repo != nil || p.visibilityAfter(at, v) != ActionsVisibilitySelected {
		return p.SelectedRepositories
	}
	return []string{}
}

func valueOf(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (p ActionsVariableUpdated) apply(d *Domain, _ eventlog.Event) {
	k := variablesKind()
	at := d.actionsOwnerOf(p.Repo, p.Org)
	have := *k.values(at)
	v := have[ActionsName(p.Name)]
	if p.Value != nil {
		v.value = *p.Value
	}
	if at.org != nil {
		was := v.visibility
		v.visibility = p.visibilityAfter(at, v)
		switch {
		case p.SelectedRepositories != nil:
			v.selected, _ = d.selection(at.org, p.SelectedRepositories)
		case v.visibility != was:
			v.selected = map[int64]bool{}
		}
	}
	if p.NewName != nil {
		delete(have, ActionsName(p.Name))
		have[ActionsName(*p.NewName)] = v
	}
}

// ActionsVariableDeleted deletes a variable.
type ActionsVariableDeleted struct {
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	Name string `json:"name"`
}

// EventType implements eventlog.Payload.
func (ActionsVariableDeleted) EventType() eventlog.Type { return TypeActionsVariableDeleted }

func (p ActionsVariableDeleted) check(d *Domain, ev eventlog.Event) error {
	_, _, err := d.requireActionsValue(variablesKind(), p.Repo, p.Org, p.Name, ev)
	return err
}

func (p ActionsVariableDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(*variablesKind().values(d.actionsOwnerOf(p.Repo, p.Org)), ActionsName(p.Name))
}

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

func (p ActionsVariableRepositoryAdded) check(d *Domain, ev eventlog.Event) error {
	return d.checkSelect(variablesKind(), p.Org, p.Name, p.Repo, true, ev)
}

func (p ActionsVariableRepositoryAdded) apply(d *Domain, _ eventlog.Event) {
	d.applySelect(variablesKind(), p.Org, p.Name, p.Repo, true)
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

func (p ActionsVariableRepositoryRemoved) check(d *Domain, ev eventlog.Event) error {
	return d.checkSelect(variablesKind(), p.Org, p.Name, p.Repo, false, ev)
}

func (p ActionsVariableRepositoryRemoved) apply(d *Domain, _ eventlog.Event) {
	d.applySelect(variablesKind(), p.Org, p.Name, p.Repo, false)
}

// checkSelect refuses selecting a repository that is selected, and the reverse: an API
// answers those without an event.
func (d *Domain) checkSelect(k actionsKind, orgLogin, name, repoName string, add bool, ev eventlog.Event) error {
	v, r, err := d.requireSelected(k, orgLogin, name, repoName, ev)
	if err != nil {
		return err
	}
	if v.selected[r.id] == add {
		if add {
			return fmt.Errorf("%w: %s is selected for %s %q", eventlog.ErrExists, r.fullName(), k.what, name)
		}
		return fmt.Errorf("%w: %s is not selected for %s %q", eventlog.ErrReference, r.fullName(), k.what, name)
	}
	return nil
}

func (d *Domain) applySelect(k actionsKind, orgLogin, name, repoName string, add bool) {
	v := (*k.values(actionsOwner{org: d.orgs[fold(orgLogin)]}))[ActionsName(name)]
	id := d.repos[fold(repoName)].id
	if add {
		v.selected[id] = true
		return
	}
	delete(v.selected, id)
}
