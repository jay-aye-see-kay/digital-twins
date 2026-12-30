// Package hookproj is the module of hookdomain's events. It keeps nothing: the deliveries, with
// what an App answered to each and asked for again, are the outbox's rows
// (internal/engine/outbox).
package hookproj

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// New returns the module of webhook deliveries' events.
func New() projection.Module {
	return projection.Module{
		Name: "hooks", Payloads: []eventlog.Payload{hookdomain.DeliveryAttempted{}, hookdomain.RedeliveryRequested{}},
		Check: func(_ projection.DB, ev eventlog.Event) error { return hookdomain.Check(ev) },
	}
}
