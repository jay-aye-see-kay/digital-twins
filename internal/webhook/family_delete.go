package webhook

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"
	"github.com/jay-aye-see-kay/digital-twins/internal/write"
)

// deletion is the delete event: every branch and tag that a write deletes,
// whatever the write. A repository deleted with its refs announces none.
func deletion(known []write.Payload) Family {
	return Family{Event: "delete", Causes: refCauses(known, func(c *Cause, _ string, was, now prdb.PushState) []Notice {
		return refsIn(c.Write.Payload, was, now)
	}, func(g groupMoves, _ prdb.PushState) []Notice { return groupRefs(len(g.destroyed)) })}
}
