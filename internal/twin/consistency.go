package twin

import (
	"context"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
)

// Consistency reports the consistency settings in force at the clock's now
// (card 023). A setting scheduled for later isn't in force until the clock
// reaches it.
func (t *Twin) Consistency(ctx context.Context) (consistdomain.Settings, error) {
	t.held.Lock()
	defer t.held.Unlock()
	if err := t.held.CatchUp(); err != nil {
		return consistdomain.Settings{}, err //nolint:wrapcheck // the twin says what is wrong with it
	}
	s, err := t.consistency.Settings(ctx)
	if err != nil {
		return consistdomain.Settings{}, fmt.Errorf("consistency: %w", err)
	}
	return s, nil
}

// Settings are the consistency settings in force, as an API request reads
// them: only call it inside Exclusive, which holds the lock Consistency
// takes.
func (t *Twin) Settings(ctx context.Context) (consistdomain.Settings, error) {
	s, err := t.consistency.Settings(ctx)
	if err != nil {
		return consistdomain.Settings{}, fmt.Errorf("consistency: %w", err)
	}
	return s, nil
}

// InvitationLimits are the invitation rate limit the harness set, nil for
// none, and the lifetime (seconds, 0 for never) in force at the clock's now (orgdomain.InvitationLimitsSet,
// card 076).
func (t *Twin) InvitationLimits(ctx context.Context) (rateLimit *int, lifetimeSeconds int, err error) {
	t.held.Lock()
	defer t.held.Unlock()
	if err := t.held.CatchUp(); err != nil {
		return nil, 0, err //nolint:wrapcheck // the twin says what is wrong with it
	}
	rateLimit, lifetimeSeconds, err = t.reader.InvitationLimits(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("invitation limits: %w", err)
	}
	return rateLimit, lifetimeSeconds, nil
}
