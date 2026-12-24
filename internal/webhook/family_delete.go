package webhook

// deletion is the delete event: every branch and tag that an event deletes,
// whatever the event. A repository deleted with its refs announces none.
func deletion() Family {
	return Family{Event: "delete", Causes: refCauses(refsIn)}
}
