package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
)

// ErrAppPermission is an App's bot whose installation, or job whose token, doesn't have the
// permission that a write needs on the repository (GitHub: "Resource not accessible by
// integration"). It wraps eventlog.ErrNotAllowed.
var ErrAppPermission = fmt.Errorf("%w: the App's installation doesn't grant this", eventlog.ErrNotAllowed)

// Refusal is the kind of refusal a domain gave an API write's event: what
// each API's command handler maps to its own answer (REST's service.command,
// GraphQL's Resolver.command, docs/event-log.md#writes). It is classified
// here, once, so the two APIs can't read the same refusal differently.
type Refusal int

// The kinds of refusal, from the eventlog sentinels a domain's check wraps.
const (
	// NotRefused is no refusal: nil, or a failure of the log or the
	// projection (a twin fault, answered as one).
	NotRefused Refusal = iota
	// RefusedBlocked is ErrBlocked: refused because of a block (card 078).
	// It is wrapped beside eventlog.ErrInvalid, so an API that doesn't
	// answer a block on its own answers it as RefusedInvalid.
	RefusedBlocked
	// RefusedFlagged is ErrFlagged: refused because the account is
	// flagged. It is wrapped beside eventlog.ErrNotAllowed, so an API that
	// doesn't answer a flag on its own answers it as RefusedNotAllowed.
	RefusedFlagged
	// RefusedNotAllowed is eventlog.ErrNotAllowed: a rule says no.
	RefusedNotAllowed
	// RefusedExists is eventlog.ErrExists: the name or thing is taken.
	RefusedExists
	// RefusedInvalid is eventlog.ErrInvalid: a value the domain refuses.
	RefusedInvalid
	// RefusedReference is eventlog.ErrReference: something named isn't
	// there.
	RefusedReference
)

// RefusalOf classifies an error from appending an event. A refusal that
// wraps several sentinels is the first kind above it matches.
func RefusalOf(err error) Refusal {
	switch {
	case err == nil:
		return NotRefused
	case errors.Is(err, ErrBlocked):
		return RefusedBlocked
	case errors.Is(err, ErrFlagged):
		return RefusedFlagged
	case errors.Is(err, eventlog.ErrNotAllowed):
		return RefusedNotAllowed
	case errors.Is(err, eventlog.ErrExists):
		return RefusedExists
	case errors.Is(err, eventlog.ErrInvalid):
		return RefusedInvalid
	case errors.Is(err, eventlog.ErrReference):
		return RefusedReference
	}
	return NotRefused
}
