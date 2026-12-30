package server

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// A fault rule is an event (docs/faults.md), so POST /_twin/events with a
// fault_scripted line is the same thing as these endpoints: control.Causes.

const wantFault = `a fault rule, such as {"method": "GET", "path": "/repos/{owner}/{repo}/pulls", "after": 1, "times": 1, "effect": "secondary_rate_limit"}`

// scriptFaultRequest is a rule, and optionally when it starts: a time after
// the clock's now schedules it.
type scriptFaultRequest struct {
	At *time.Time `json:"at,omitempty"`
	faultdomain.Rule
}

func scriptFault(body *json.Decoder) (*time.Time, eventlog.Payload, error) {
	var req scriptFaultRequest
	err := body.Decode(&req)
	return req.At, faultdomain.FaultScripted{Rule: req.Rule}, err //nolint:wrapcheck // control.Causes says what it is
}

type faultRuleJSON struct {
	ID int64  `json:"id"`
	At string `json:"at"`
	faultdomain.Rule
	Matched int64 `json:"matched"`
	Fired   int64 `json:"fired"`
}

func (c *ownControl) faults(ctx context.Context) (any, error) {
	rules, err := c.twin.Faults(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the twin's error says what it was doing
	}
	out := make([]faultRuleJSON, 0, len(rules))
	for _, fr := range rules {
		out = append(out, faultRuleJSON{
			ID: fr.ID, At: projection.FormatTime(fr.At), Rule: fr.Rule.Rule,
			Matched: fr.Matched, Fired: fr.Fired,
		})
	}
	return struct {
		Rules []faultRuleJSON `json:"rules"`
	}{out}, nil
}
