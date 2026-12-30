package webhook

import "github.com/jay-aye-see-kay/digital-twins/internal/github/prdb"

// deletion is the delete event: every branch and tag that a write deletes,
// whatever the write. A repository deleted with its refs announces none.
func deletion() Family {
	return Family{Event: "delete", Causes: refCauses(refsIn, func(g groupMoves, _, _ prdb.PushState) []Notice { return groupRefs(len(g.destroyed)) })}
}
