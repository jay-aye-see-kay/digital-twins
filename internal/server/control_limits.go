package server

import (
	"context"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
)

// GitHub's own limits the harness may set (card 076): the organisation
// invitation rate limit and lifetime, an invitation_limits_set event.

// limitsJSON is the limits in force.
type limitsJSON struct {
	// InvitationRateLimit is null until the harness sets one: GitHub's
	// differs by organisation (docs/rate-limits.md#invitations).
	InvitationRateLimit *int `json:"invitation_rate_limit"`
	// InvitationLifetime is in seconds; 0 never expires.
	InvitationLifetime int `json:"invitation_lifetime"`
}

const wantLimits = `limits, such as {"invitation_rate_limit": 3, "invitation_lifetime": 60}`

type setLimitsRequest struct {
	InvitationRateLimit *int `json:"invitation_rate_limit"`
	InvitationLifetime  *int `json:"invitation_lifetime"`
}

func setLimits(req setLimitsRequest) (eventlog.Payload, error) {
	return orgdomain.InvitationLimitsSet{RateLimit: req.InvitationRateLimit, Lifetime: req.InvitationLifetime}, nil
}

func (c *ownControl) limits(ctx context.Context) (any, error) {
	rate, life, err := c.twin.InvitationLimits(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's error says what it was doing
	}
	return limitsJSON{InvitationRateLimit: rate, InvitationLifetime: life}, nil
}
