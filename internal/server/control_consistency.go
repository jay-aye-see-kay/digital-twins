package server

import (
	"time"
	"context"
	"encoding/json"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
)

// A consistency setting is an event (docs/server.md): control.Causes.

const wantConsistency = `consistency settings, such as {"updated_at_delay": 10, "mergeable_delay": 2}`

// setConsistencyRequest is the settings to change, and optionally when: a
// time after the clock's now schedules the change.
type setConsistencyRequest struct {
	At *time.Time `json:"at,omitempty"`
	consistdomain.ConsistencySet
}

func setConsistency(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
	var req setConsistencyRequest
	err := body.Decode(&req)
	return req.At, req.ConsistencySet, err //nolint:wrapcheck // control.Causes says what it is
}

func (c *ownControl) consistency(ctx context.Context) (any, error) {
	return c.twin.Consistency(ctx) //nolint:wrapcheck // the twin's error says what it was doing
}
