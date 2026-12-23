package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// checkRun is the check_run event, not built yet: a run's own events.
func checkRun() Family {
	const event = "check_run"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeCheckRunCreated,
		prdomain.TypeCheckRunUpdated,
		prdomain.TypeCheckRunRerequested,
	)}
}
