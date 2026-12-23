package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// status is the status event, not built yet: a commit status.
func status() Family {
	const event = "status"
	return Family{Event: event, Causes: unbuilt(event,
		prdomain.TypeStatusPosted,
	)}
}
