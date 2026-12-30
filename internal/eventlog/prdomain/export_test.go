package prdomain

// PayloadUnknown are the members of `github.event` that nobody here knows, for an event.
func PayloadUnknown(event string) []string { return payloadUnknown(event) }
