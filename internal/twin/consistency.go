package twin

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
)

// Settings are the consistency settings in force, as an API request reads
// them (card 023). Only use it inside Exclusive.
func (t *Twin) Settings(ctx context.Context) (consistdomain.Settings, error) {
	s, err := t.consistency.Settings(ctx)
	if err != nil {
		return consistdomain.Settings{}, fmt.Errorf("consistency: %w", err)
	}
	return s, nil
}

// InvitationLimits are the invitation rate limit the harness set, nil for
// none, and the lifetime (seconds, 0 for never) in force at the clock's now (orgdomain.InvitationLimitsSet,
// card 076). Only use it inside Exclusive.
func (t *Twin) InvitationLimits(ctx context.Context) (rateLimit *int, lifetimeSeconds int, err error) {
	rateLimit, lifetimeSeconds, err = t.reader.InvitationLimits(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("invitation limits: %w", err)
	}
	return rateLimit, lifetimeSeconds, nil
}
