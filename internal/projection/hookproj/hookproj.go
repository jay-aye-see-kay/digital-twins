// Package hookproj is the module of hookdomain's events. It keeps nothing: the webhook
// outbox (internal/webhook) holds the deliveries, with what an App answered to each and asked
// for again, until those are rows (tasks/ready/407-all-state-as-rows.md).
package hookproj

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// New returns the module of webhook deliveries' events.
func New() projection.Module {
	return projection.Module{Name: "hooks", Payloads: []eventlog.Payload{hookdomain.DeliveryAttempted{}, hookdomain.RedeliveryRequested{}}}
}
