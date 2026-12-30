package server

import "github.com/jay-aye-see-kay/digital-twins/internal/eventlog"

// The answers of /__control/webhooks (outbox.Outbox.Routes), as the tests read them,
// with GitHub's deliveries in them.

type webhooksJSON struct {
	Settled    bool           `json:"settled"`
	NextDue    *string        `json:"next_due"`
	Deliveries []deliveryJSON `json:"deliveries"`
}

type deliverJSON struct {
	Delivered []deliveryJSON `json:"delivered"`
	standingJSON
}

type standingJSON struct {
	Settled  bool           `json:"settled"`
	NextDue  *string        `json:"next_due"`
	Withheld []deliveryJSON `json:"withheld"`
	Blocked  []deliveryJSON `json:"blocked"`
	Seq      int64          `json:"seq"`
}

type waitJSON struct {
	Message string          `json:"message,omitempty"`
	Event   *eventlog.Event `json:"event"`
	standingJSON
}
