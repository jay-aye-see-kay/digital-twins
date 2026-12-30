package orgdomain

import (
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Secrets of GitHub Actions (card 381, docs/actions-config.md#secrets): a repository's and
// an organisation's. An event has the value itself, as a seed's author writes it and as the
// twin opened what an API's caller sealed for it: the log is a fixture, and its secrets are
// made up, as its tokens are. No API shows one.

// Event types for secrets.
const (
	TypeActionsSecretSet               eventlog.Type = "actions_secret_set"
	TypeActionsSecretDeleted           eventlog.Type = "actions_secret_deleted"
	TypeActionsSecretRepositoriesSet   eventlog.Type = "actions_secret_repositories_set"
	TypeActionsSecretRepositoryAdded   eventlog.Type = "actions_secret_repository_added"
	TypeActionsSecretRepositoryRemoved eventlog.Type = "actions_secret_repository_removed"
)

func actionsSecretPayloads() []eventlog.Payload {
	return []eventlog.Payload{
		ActionsSecretSet{}, ActionsSecretDeleted{}, ActionsSecretRepositoriesSet{},
		ActionsSecretRepositoryAdded{}, ActionsSecretRepositoryRemoved{},
	}
}

// ActionsSecretSet is somebody who can write to a repository, or an owner of an
// organisation, making a secret or giving one that is there a new value: GitHub has one
// operation for both.
type ActionsSecretSet struct {
	// Repo, "owner/name", or Org: one of them.
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	Name string `json:"name"`
	// Value is the secret, or Sealed says that nobody can read it: what was sent over the
	// API wasn't sealed for the key it named, which GitHub takes all the same (believed).
	Value  string `json:"value,omitempty"`
	Sealed bool   `json:"sealed,omitempty"`
	// Visibility is an organisation's alone: "all", "private" or "selected", and then
	// SelectedRepositories, by "owner/name": nil keeps those that it has.
	Visibility           string   `json:"visibility,omitempty"`
	SelectedRepositories []string `json:"selected_repositories,omitzero"`
}

// EventType implements eventlog.Payload.
func (ActionsSecretSet) EventType() eventlog.Type { return TypeActionsSecretSet }

// CheckValue refuses a secret that has neither a value nor a seal, or both, and a value that is
// too long. An empty secret is refused: whether GitHub takes one isn't said (V12).
func (p ActionsSecretSet) CheckValue() error {
	if (p.Value == "") != p.Sealed {
		return fmt.Errorf("%w: a secret has a value, or is sealed", eventlog.ErrInvalid)
	}
	return checkActionsValue(p.Value)
}

func (p ActionsSecretSet) apply(d *Domain, _ eventlog.Event) {
	k := secrets
	at := d.actionsOwnerOf(p.Repo, p.Org)
	v := (*k.values(at))[ActionsName(p.Name)]
	if v == nil {
		v = &actionsValue{selected: map[int64]bool{}}
		k.put(at, p.Name, v)
	}
	v.value, v.sealed = p.Value, p.Sealed
	if at.org == nil {
		return
	}
	was := v.visibility
	v.visibility = p.Visibility
	switch {
	case p.SelectedRepositories != nil:
		v.selected = d.selection(p.SelectedRepositories)
	case v.visibility != was:
		v.selected = map[int64]bool{}
	}
}

// ActionsSecretDeleted deletes a secret.
type ActionsSecretDeleted struct {
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	Name string `json:"name"`
}

// EventType implements eventlog.Payload.
func (ActionsSecretDeleted) EventType() eventlog.Type { return TypeActionsSecretDeleted }

func (p ActionsSecretDeleted) apply(d *Domain, _ eventlog.Event) {
	delete(*secrets.values(d.actionsOwnerOf(p.Repo, p.Org)), ActionsName(p.Name))
}

// ActionsSecretRepositoriesSet is an owner choosing the repositories of an organisation's
// secret whose visibility is "selected", all at once.
type ActionsSecretRepositoriesSet struct {
	Org  string `json:"org"`
	Name string `json:"name"`
	// Repositories are those selected from now on, by "owner/name".
	Repositories []string `json:"repositories"`
}

// EventType implements eventlog.Payload.
func (ActionsSecretRepositoriesSet) EventType() eventlog.Type {
	return TypeActionsSecretRepositoriesSet
}

func (p ActionsSecretRepositoriesSet) apply(d *Domain, _ eventlog.Event) {
	o := d.orgs[fold(p.Org)]
	o.secrets[ActionsName(p.Name)].selected = d.selection(p.Repositories)
}

// ActionsSecretRepositoryAdded is an owner selecting one more repository for an
// organisation's secret whose visibility is "selected".
type ActionsSecretRepositoryAdded struct {
	Org  string `json:"org"`
	Name string `json:"name"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsSecretRepositoryAdded) EventType() eventlog.Type {
	return TypeActionsSecretRepositoryAdded
}

func (p ActionsSecretRepositoryAdded) apply(d *Domain, _ eventlog.Event) {
	d.applySelect(secrets, p.Org, p.Name, p.Repo, true)
}

// ActionsSecretRepositoryRemoved is the reverse.
type ActionsSecretRepositoryRemoved struct {
	Org  string `json:"org"`
	Name string `json:"name"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsSecretRepositoryRemoved) EventType() eventlog.Type {
	return TypeActionsSecretRepositoryRemoved
}

func (p ActionsSecretRepositoryRemoved) apply(d *Domain, _ eventlog.Event) {
	d.applySelect(secrets, p.Org, p.Name, p.Repo, false)
}

// ActionsSecrets are the secrets that a repository's workflows have, but for
// GITHUB_TOKEN: the `secrets` context of a job that may have them. Whether a run may is its
// trigger's to say: one for a fork's pull request has none (documented: "secrets are not
// passed to the runner when a workflow is triggered from a forked repository").
func (d *Domain) ActionsSecrets(fullName string) []ActionsValue {
	return d.actionsFor(secrets, fullName)
}
