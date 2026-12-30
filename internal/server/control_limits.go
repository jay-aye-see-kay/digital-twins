package server

import (
	"context"
	"encoding/json"
	"time"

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

// setLimitsRequest is the limits to change, and optionally when.
type setLimitsRequest struct {
	At                  *time.Time `json:"at,omitempty"`
	InvitationRateLimit *int       `json:"invitation_rate_limit,omitempty"`
	InvitationLifetime  *int       `json:"invitation_lifetime,omitempty"`
}

const wantLimits = `limits, such as {"invitation_rate_limit": 3, "invitation_lifetime": 60}`

func setLimits(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
	var req setLimitsRequest
	err := body.Decode(&req)
	return req.At, orgdomain.InvitationLimitsSet{RateLimit: req.InvitationRateLimit, Lifetime: req.InvitationLifetime}, err //nolint:wrapcheck // control.Causes says what it is
}

func (c *ownControl) limits(ctx context.Context) (any, error) {
	rate, life, err := c.twin.InvitationLimits(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's error says what it was doing
	}
	return limitsJSON{InvitationRateLimit: rate, InvitationLifetime: life}, nil
}
