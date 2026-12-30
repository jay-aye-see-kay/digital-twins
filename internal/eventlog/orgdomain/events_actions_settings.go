package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Two settings of GitHub Actions (card 383, docs/actions-config.md#retention and
// #fork-pull-requests-that-wait-for-approval): for how many days artifacts and logs are
// kept, and whose pull requests from forks wait for somebody to approve their runs.

// TypeActionsSettingsChanged is a change of them, of a repository or an organisation.
const TypeActionsSettingsChanged eventlog.Type = "actions_settings_changed"

func actionsSettingsPayloads() []eventlog.Payload {
	return []eventlog.Payload{ActionsSettingsChanged{}}
}

// The days that artifacts and logs are kept (documented: "retained for 90 days", and "For
// public repositories: you can change this retention period to anywhere between 1 day or
// 90 days. For private repositories: … between 1 day or 400 days").
const (
	DefaultRetentionDays = 90
	MaxPublicRetention   = 90
	MaxPrivateRetention  = 400
)

// Whose pull requests from forks wait for approval (documented: the description's enum,
// and "By default, all first-time contributors require approval to run workflows").
const (
	ApproveFirstTimeNew = "first_time_contributors_new_to_github"
	ApproveFirstTime    = "first_time_contributors"
	ApproveAllExternal  = "all_external_contributors"
)

var (
	// ErrRetentionHeld means more days than a repository may keep by its organisation's
	// setting: what GitHub answers isn't documented.
	ErrRetentionHeld = errors.New("more days than the organization keeps")
	// ErrApprovalUnmodelled means the policy for contributors who are new to GitHub, which
	// the twin can't tell: no page says how new that is.
	ErrApprovalUnmodelled = errors.New("who is new to GitHub isn't modelled")
)

// ActionsSettingsChanged is an administrator of a repository, or an owner of an
// organisation, choosing one of them or both. What isn't set stays.
type ActionsSettingsChanged struct {
	// Repo, "owner/name", or Org: one of them.
	Repo string `json:"repo,omitempty"`
	Org  string `json:"org,omitempty"`
	// RetentionDays is for how long artifacts and logs are kept from now on.
	RetentionDays *int `json:"retention_days,omitempty"`
	// ForkApproval is "first_time_contributors" or "all_external_contributors".
	ForkApproval *string `json:"fork_approval,omitempty"`
}

// EventType implements eventlog.Payload.
func (ActionsSettingsChanged) EventType() eventlog.Type { return TypeActionsSettingsChanged }

// Valid refuses what nobody can choose.
func (p ActionsSettingsChanged) Valid() error {
	switch {
	case (p.Repo == "") == (p.Org == ""):
		return fmt.Errorf("%w: Actions' settings are a repository's or an organisation's, not both or neither", eventlog.ErrInvalid)
	case p.RetentionDays == nil && p.ForkApproval == nil:
		return fmt.Errorf("%w: changes nothing", eventlog.ErrInvalid)
	case p.ForkApproval != nil && *p.ForkApproval == ApproveFirstTimeNew:
		return fmt.Errorf("%w: %w", eventlog.ErrInvalid, ErrApprovalUnmodelled)
	case p.ForkApproval != nil && *p.ForkApproval != ApproveFirstTime && *p.ForkApproval != ApproveAllExternal:
		return fmt.Errorf("%w: approval policy %q", eventlog.ErrInvalid, *p.ForkApproval)
	}
	return nil
}

// CheckDays refuses more days of retention, or fewer, than may be chosen: in a repository of an
// organisation that chose held, 0 if none did, and whose visibility allows most.
func (p ActionsSettingsChanged) CheckDays(repo string, held, most int) error {
	switch days := p.RetentionDays; {
	case days == nil:
	case held != 0 && *days > held && *days <= most:
		return fmt.Errorf("%w: %w: %d days in %s, whose organisation keeps %d", eventlog.ErrNotAllowed, ErrRetentionHeld, *days, repo, held)
	case *days < 1 || *days > most:
		return fmt.Errorf("%w: %d days of retention: from 1 to %d", eventlog.ErrInvalid, *days, most)
	}
	return nil
}

func (p ActionsSettingsChanged) apply(d *Domain, _ eventlog.Event) {
	switch {
	case p.ForkApproval == nil:
	case p.Org != "":
		d.orgs[fold(p.Org)].forkApproval = *p.ForkApproval
	default:
		d.repos[fold(p.Repo)].forkApproval = *p.ForkApproval
	}
}

// RetentionOf is for how many days a repository keeps artifacts and logs, and the most it may:
// its own choice, else its organisation's, 0 for none, else 90, and never more than its
// organisation's or than its visibility allows. That an organisation's choice is the most its
// repositories may keep, and what they keep until they choose, is believed: the page says only that a
// repository's period can be configured, and D that a repository reads its
// maximum_allowed_days.
func RetentionOf(own, held int, public bool) (days, most int) {
	most = MaxPrivateRetention
	if public {
		most = MaxPublicRetention
	}
	if held != 0 {
		most = min(most, held)
	}
	days = DefaultRetentionDays
	switch {
	case own != 0:
		days = own
	case held != 0:
		days = held
	}
	return min(days, most), most
}

// ForkApproval is whose pull requests from forks wait for approval in a repository: its
// own choice ("Modifying this setting overrides the configuration set at the organization
// or enterprise level", documented), else its organisation's, else first-time
// contributors'.
func (d *Domain) ForkApproval(fullName string) string {
	r := d.repos[fold(fullName)]
	if r == nil {
		return ApproveFirstTime
	}
	held := ""
	if r.ownerIsOrg {
		held = d.orgs[fold(r.owner)].forkApproval
	}
	return ForkApprovalOf(r.forkApproval, held)
}

// ForkApprovalOf is the rule of ForkApproval.
func ForkApprovalOf(own, held string) string {
	switch {
	case own != "":
		return own
	case held != "":
		return held
	}
	return ApproveFirstTime
}
