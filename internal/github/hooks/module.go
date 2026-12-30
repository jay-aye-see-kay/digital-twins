package hooks

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// Module returns the module of webhook deliveries' events.
func Module() statedb.Module {
	return statedb.Module{
		Name: "hooks", Payloads: []write.Payload{DeliveryAttempted{}, RedeliveryRequested{}},
		Check: func(_ statedb.DB, w write.Write) error { return Check(w) },
	}
}
