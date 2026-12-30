package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// deletion is the delete event: every branch and tag that an event deletes,
// whatever the event. A repository deleted with its refs announces none.
func deletion(known []write.Payload) Family {
	return Family{Event: "delete", Causes: refCauses(known, refsIn, func(g groupMoves, _, _ prdb.PushState) []Notice { return groupRefs(len(g.destroyed)) })}
}
