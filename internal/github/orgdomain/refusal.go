package orgdomain

import (
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// ErrAppPermission is an App's bot whose installation, or job whose token, doesn't have the
// permission that a write needs on the repository (GitHub: "Resource not accessible by
// integration"). It wraps write.ErrNotAllowed.
var ErrAppPermission = fmt.Errorf("%w: the App's installation doesn't grant this", write.ErrNotAllowed)

// Refusal is the kind of refusal a domain gave an API write's write: what
// each API's command handler maps to its own answer (REST's service.command,
// GraphQL's Resolver.command, docs/writes.md#writes). It is classified
// here, once, so the two APIs can't read the same refusal differently.
type Refusal int

// The kinds of refusal, from package write's sentinels a domain's check wraps.
const (
	// NotRefused is no refusal: nil, or a fault of the twin's, answered as one.
	NotRefused Refusal = iota
	// RefusedBlocked is ErrBlocked: refused because of a block (card 078).
	// It is wrapped beside write.ErrInvalid, so an API that doesn't
	// answer a block on its own answers it as RefusedInvalid.
	RefusedBlocked
	// RefusedFlagged is ErrFlagged: refused because the account is
	// flagged. It is wrapped beside write.ErrNotAllowed, so an API that
	// doesn't answer a flag on its own answers it as RefusedNotAllowed.
	RefusedFlagged
	// RefusedNotAllowed is write.ErrNotAllowed: a rule says no.
	RefusedNotAllowed
	// RefusedExists is write.ErrExists: the name or thing is taken.
	RefusedExists
	// RefusedInvalid is write.ErrInvalid: a value the check refuses.
	RefusedInvalid
	// RefusedReference is write.ErrReference: something named isn't
	// there.
	RefusedReference
)

// RefusalOf classifies an error from making a write. A refusal that
// wraps several sentinels is the first kind above it matches.
func RefusalOf(err error) Refusal {
	switch {
	case err == nil:
		return NotRefused
	case errors.Is(err, ErrBlocked):
		return RefusedBlocked
	case errors.Is(err, ErrFlagged):
		return RefusedFlagged
	case errors.Is(err, write.ErrNotAllowed):
		return RefusedNotAllowed
	case errors.Is(err, write.ErrExists):
		return RefusedExists
	case errors.Is(err, write.ErrInvalid):
		return RefusedInvalid
	case errors.Is(err, write.ErrReference):
		return RefusedReference
	}
	return NotRefused
}
