package webhook

import "github.com/jay-aye-see-kay/digital-twins/internal/projection/prproj"

// deletion is the delete event: every branch and tag that an event deletes,
// whatever the event. A repository deleted with its refs announces none.
func deletion() Family {
	return Family{Event: "delete", Causes: refCauses(refsIn, func(g groupMoves, _, _ prproj.PushState) []Notice { return groupRefs(len(g.destroyed)) })}
}
