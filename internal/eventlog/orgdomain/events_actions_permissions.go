package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Whether GitHub Actions is on (card 382, docs/actions-config.md#whether-actions-is-on): a
// repository's own setting, and its organisation's policy of which repositories may have
// it on. Which actions a workflow may use isn't modelled: every one is allowed.

// Event types for whether Actions is on.
const (
	TypeActionsPermissionsSet     eventlog.Type = "actions_permissions_set"
	TypeActionsRepositoryEnabled  eventlog.Type = "actions_repository_enabled"
	TypeActionsRepositoryDisabled eventlog.Type = "actions_repository_disabled"
)

func actionsPermissionsPayloads() []eventlog.Payload {
	return []eventlog.Payload{ActionsPermissionsSet{}, ActionsRepositoryEnabled{}, ActionsRepositoryDisabled{}}
}

// The repositories of an organisation that may have Actions on (documented: the
// description's enabled-repositories).
const (
	ActionsReposAll      = "all"
	ActionsReposNone     = "none"
	ActionsReposSelected = "selected"
)

var (
	// ErrActionsHeld means a repository's Actions was to be turned on where its
	// organisation's policy has it off: what GitHub answers isn't documented.
	ErrActionsHeld = errors.New("the organization's policy has Actions off for the repository")
	// ErrActionsReposNotSelected means an organisation's selected repositories were to be
	// changed where its policy isn't "selected".
	ErrActionsReposNotSelected = errors.New("the organization's policy of enabled repositories is not selected")
)

// ActionsPermissionsSet is an administrator of a repository turning Actions on or off
// there, or an owner of an organisation choosing which of its repositories may have it on.
type ActionsPermissionsSet struct {
	// Repo, "owner/name", with Enabled; or Org, with EnabledRepositories.
	Repo    string `json:"repo,omitempty"`
	Org     string `json:"org,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
	// EnabledRepositories is "all", "none" or "selected".
	EnabledRepositories string `json:"enabled_repositories,omitempty"`
	// SelectedRepositories, if not nil, are an organisation's selected ones from now on,
	// by "owner/name": for a policy that is "selected", or is to be.
	SelectedRepositories []string `json:"selected_repositories,omitzero"`
}

// EventType implements eventlog.Payload.
func (ActionsPermissionsSet) EventType() eventlog.Type { return TypeActionsPermissionsSet }

// CheckOfOrg refuses what isn't an organisation's to say, given its policy before.
func (p ActionsPermissionsSet) CheckOfOrg(org, policy string) error {
	switch p.EnabledRepositories {
	case "":
	case ActionsReposAll, ActionsReposNone, ActionsReposSelected:
		policy = p.EnabledRepositories
	default:
		return fmt.Errorf("%w: enabled repositories %q (want all, none or selected)", eventlog.ErrInvalid, p.EnabledRepositories)
	}
	switch {
	case p.Enabled != nil:
		return fmt.Errorf("%w: an organisation has enabled repositories, and no switch of its own", eventlog.ErrInvalid)
	case p.EnabledRepositories == "" && p.SelectedRepositories == nil:
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	case p.SelectedRepositories != nil && policy != ActionsReposSelected:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrActionsReposNotSelected, org)
	}
	return nil
}

func (p ActionsPermissionsSet) apply(d *Domain, _ eventlog.Event) {
	if p.Repo != "" {
		d.repos[fold(p.Repo)].actionsOff = !*p.Enabled
		return
	}
	o := d.orgs[fold(p.Org)]
	if p.EnabledRepositories != "" {
		o.actionsRepos = p.EnabledRepositories
	}
	if p.SelectedRepositories != nil {
		o.actionsSelected = d.selection(p.SelectedRepositories)
	}
}

// actionsPolicy is an organisation's policy: "all" until somebody chooses (documented:
// Actions is "enabled on all repositories and organizations" by default).
func (o *org) actionsPolicy() string {
	if o.actionsRepos == "" {
		return ActionsReposAll
	}
	return o.actionsRepos
}

// ActionsRepositoryEnabled is an owner selecting one more repository of an organisation
// whose policy is "selected", and ActionsRepositoryDisabled the reverse.
type ActionsRepositoryEnabled struct {
	Org  string `json:"org"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsRepositoryEnabled) EventType() eventlog.Type { return TypeActionsRepositoryEnabled }

func (p ActionsRepositoryEnabled) apply(d *Domain, _ eventlog.Event) {
	o := d.orgs[fold(p.Org)]
	if o.actionsSelected == nil {
		o.actionsSelected = map[int64]bool{}
	}
	o.actionsSelected[d.repos[fold(p.Repo)].id] = true
}

// ActionsRepositoryDisabled takes a repository out of those an organisation selected.
type ActionsRepositoryDisabled struct {
	Org  string `json:"org"`
	Repo string `json:"repo"`
}

// EventType implements eventlog.Payload.
func (ActionsRepositoryDisabled) EventType() eventlog.Type { return TypeActionsRepositoryDisabled }

func (p ActionsRepositoryDisabled) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[fold(p.Org)].actionsSelected, d.repos[fold(p.Repo)].id)
}

// actionsAllowed says whether a repository's organisation lets it have Actions on. A
// person's repository is its own to say.
func (d *Domain) actionsAllowed(r *repo) bool {
	if !r.ownerIsOrg {
		return true
	}
	o := d.orgs[fold(r.owner)]
	switch o.actionsPolicy() {
	case ActionsReposNone:
		return false
	case ActionsReposSelected:
		return o.actionsSelected[r.id]
	}
	return true
}

// ActionsEnabled says whether GitHub Actions is on in a repository: by its own setting,
// and its organisation's policy.
func (d *Domain) ActionsEnabled(fullName string) bool {
	r := d.repos[fold(fullName)]
	return r != nil && !r.actionsOff && d.actionsAllowed(r)
}
