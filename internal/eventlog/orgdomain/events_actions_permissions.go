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

func (p ActionsPermissionsSet) check(d *Domain, ev eventlog.Event) error {
	switch {
	case (p.Repo == "") == (p.Org == ""):
		return fmt.Errorf("%w: Actions' permissions are a repository's or an organisation's, not both or neither", eventlog.ErrInvalid)
	case p.Org != "":
		return p.checkOrg(d, ev)
	case p.Enabled == nil || p.EnabledRepositories != "" || p.SelectedRepositories != nil:
		return fmt.Errorf("%w: a repository's Actions is enabled, or not", eventlog.ErrInvalid)
	}
	r, err := d.requireRepoAdmin(p.Repo, ev)
	if err != nil {
		return err
	}
	if *p.Enabled && !d.actionsAllowed(r) {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrNotAllowed, ErrActionsHeld, r.fullName())
	}
	return nil
}

func (p ActionsPermissionsSet) checkOrg(d *Domain, ev eventlog.Event) error {
	o, err := d.requireOrgAdministration(p.Org, ev)
	if err != nil {
		return err
	}
	policy := p.EnabledRepositories
	switch policy {
	case "":
		policy = o.actionsPolicy()
	case ActionsReposAll, ActionsReposNone, ActionsReposSelected:
	default:
		return fmt.Errorf("%w: enabled repositories %q (want all, none or selected)", eventlog.ErrInvalid, p.EnabledRepositories)
	}
	switch {
	case p.Enabled != nil:
		return fmt.Errorf("%w: an organisation has enabled repositories, and no switch of its own", eventlog.ErrInvalid)
	case p.EnabledRepositories == "" && p.SelectedRepositories == nil:
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	case p.SelectedRepositories != nil && policy != ActionsReposSelected:
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrActionsReposNotSelected, o.login)
	}
	_, err = d.selection(o, p.SelectedRepositories)
	return err
}

// requireOrgAdministration finds an organisation for a setting of its own: for an owner,
// and an App with organization_administration at write (documented: "Permissions required
// for GitHub Apps").
func (d *Domain) requireOrgAdministration(orgLogin string, ev eventlog.Event) (*org, error) {
	if !d.isBot(ev.Actor) {
		return d.requireOwner(orgLogin, ev)
	}
	o, err := d.org(orgLogin)
	if err != nil {
		return nil, err
	}
	if LevelRank(d.OrgGrant(ev, orgLogin, "organization_administration")) < LevelRank(levelWrite) {
		return nil, fmt.Errorf("%w: %q has no organization_administration: write on %s", eventlog.ErrNotAllowed, ev.Actor, o.login)
	}
	return o, nil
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
		o.actionsSelected, _ = d.selection(o, p.SelectedRepositories)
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

func (p ActionsRepositoryEnabled) check(d *Domain, ev eventlog.Event) error {
	return d.checkActionsRepo(p.Org, p.Repo, true, ev)
}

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

func (p ActionsRepositoryDisabled) check(d *Domain, ev eventlog.Event) error {
	return d.checkActionsRepo(p.Org, p.Repo, false, ev)
}

func (p ActionsRepositoryDisabled) apply(d *Domain, _ eventlog.Event) {
	delete(d.orgs[fold(p.Org)].actionsSelected, d.repos[fold(p.Repo)].id)
}

func (d *Domain) checkActionsRepo(orgLogin, repoName string, add bool, ev eventlog.Event) error {
	o, err := d.requireOrgAdministration(orgLogin, ev)
	if err != nil {
		return err
	}
	if o.actionsPolicy() != ActionsReposSelected {
		return fmt.Errorf("%w: %w: %s", eventlog.ErrInvalid, ErrActionsReposNotSelected, o.login)
	}
	ids, err := d.selection(o, []string{repoName})
	if err != nil {
		return err
	}
	for id := range ids {
		switch {
		case add && o.actionsSelected[id]:
			return fmt.Errorf("%w: Actions is enabled for %s", eventlog.ErrExists, repoName)
		case !add && !o.actionsSelected[id]:
			return fmt.Errorf("%w: Actions is not enabled for %s", eventlog.ErrReference, repoName)
		}
	}
	return nil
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
