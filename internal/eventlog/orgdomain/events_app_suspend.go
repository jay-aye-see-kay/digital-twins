package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// Cases of a suspended installation that no document settles
// (docs/webhooks.md#open-questions): the twin's refusals, not GitHub's, each in
// the words an API's "not implemented" gives.
var (
	// ErrInstallationSuspended is an App making a token for a suspended
	// installation, or using one.
	ErrInstallationSuspended = errors.New("GitHub's answer to an App whose installation is suspended (open question W160)")
	// ErrAlreadySuspended is suspending an installation that is suspended.
	ErrAlreadySuspended = errors.New("GitHub's answer to suspending an installation that is suspended already (open question W161)")
	// ErrNotSuspended is unsuspending one that isn't.
	ErrNotSuspended = errors.New("GitHub's answer to unsuspending an installation that isn't suspended (open question W161)")
	// ErrOthersSuspension is an App unsuspending what the organisation
	// suspended, or the other way round.
	ErrOthersSuspension = errors.New("whether an App may lift the organisation's suspension of its installation, or the organisation the App's (open question W162)")
)

// suspender is which side suspended an installation.
type suspender int

const (
	nobody suspender = iota // it isn't suspended
	theOrganisation
	theApp
)

// AppInstallationSuspended is an installation being suspended, by the App as
// itself (its bot, through no installation: PUT
// /app/installations/{id}/suspended) or by an owner of the organisation, from
// its settings, which no API does. The App keeps what it holds there and can use
// none of it: "the app's access to the GitHub API or webhook events is blocked
// for that account" (GitHub's description of the operation).
type AppInstallationSuspended struct {
	App string `json:"app"`
	Org string `json:"org"`
}

// EventType implements eventlog.Payload.
func (AppInstallationSuspended) EventType() eventlog.Type { return TypeAppInstallationSuspended }

func (p AppInstallationSuspended) check(d *Domain, ev eventlog.Event) error {
	in, _, err := d.suspendable(p.App, p.Org, ev)
	if err != nil {
		return err
	}
	if in.suspended != nobody {
		return fmt.Errorf("%w: %s on %s: %w", ErrAlreadySuspended, p.App, p.Org, eventlog.ErrInvalid)
	}
	return nil
}

func (p AppInstallationSuspended) apply(d *Domain, ev eventlog.Event) {
	d.installations[installKey(p.Org, p.App)].suspended = sideOf(p.App, ev)
}

// AppInstallationUnsuspended is the suspension being lifted, by the side that
// made it.
type AppInstallationUnsuspended struct {
	App string `json:"app"`
	Org string `json:"org"`
}

// EventType implements eventlog.Payload.
func (AppInstallationUnsuspended) EventType() eventlog.Type { return TypeAppInstallationUnsuspended }

func (p AppInstallationUnsuspended) check(d *Domain, ev eventlog.Event) error {
	in, by, err := d.suspendable(p.App, p.Org, ev)
	switch {
	case err != nil:
		return err
	case in.suspended == nobody:
		return fmt.Errorf("%w: %s on %s: %w", ErrNotSuspended, p.App, p.Org, eventlog.ErrInvalid)
	case in.suspended != by:
		return fmt.Errorf("%w: %s on %s: %w", ErrOthersSuspension, p.App, p.Org, eventlog.ErrInvalid)
	}
	return nil
}

func (p AppInstallationUnsuspended) apply(d *Domain, _ eventlog.Event) {
	d.installations[installKey(p.Org, p.App)].suspended = nobody
}

// sideOf is the side an event about the App's installation is from.
func sideOf(app string, ev eventlog.Event) suspender {
	if fold(ev.Actor) == fold(app+BotSuffix) {
		return theApp
	}
	return theOrganisation
}

// suspendable is the App's installation on the organisation, when the event's
// actor may suspend or unsuspend it, and the side they are on.
func (d *Domain) suspendable(app, orgLogin string, ev eventlog.Event) (*installation, suspender, error) {
	by := sideOf(app, ev)
	if by == theOrganisation {
		if _, err := d.requireOwner(orgLogin, ev); err != nil {
			return nil, by, err
		}
	} else if ev.Installation != 0 {
		return nil, by, fmt.Errorf("%w: an App suspends its installation as itself, not through one", eventlog.ErrNotAllowed)
	}
	in := d.installations[installKey(orgLogin, app)]
	if in == nil {
		return nil, by, fmt.Errorf("%w: %s is not installed on %s", eventlog.ErrReference, app, orgLogin)
	}
	return in, by, nil
}
