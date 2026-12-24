package server

import (
	"encoding/json"
	"fmt"
	"net/http"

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
	At                  *string `json:"at,omitempty"`
	InvitationRateLimit *int    `json:"invitation_rate_limit,omitempty"`
	InvitationLifetime  *int    `json:"invitation_lifetime,omitempty"`
}

func (c *control) setLimits(w http.ResponseWriter, r *http.Request) {
	var req setLimitsRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		fail(w, fmt.Errorf("%w: want limits, such as {\"invitation_rate_limit\": 3, \"invitation_lifetime\": 60}: %w", errBadRequest, err))
		return
	}
	c.appendLine(w, req.At, orgdomain.InvitationLimitsSet{RateLimit: req.InvitationRateLimit, Lifetime: req.InvitationLifetime})
}

func (c *control) limits(w http.ResponseWriter, r *http.Request) {
	rate, life, err := c.twin.InvitationLimits(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, limitsJSON{InvitationRateLimit: rate, InvitationLifetime: life})
}
