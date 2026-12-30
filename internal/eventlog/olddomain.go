package eventlog

// Unscheduled was what couldn't be dated ahead, which nothing can now. The catalogue of event types
// still says so of them, and it goes with that (tasks/ready/408-delete-the-log.md).
type Unscheduled interface {
	Payload
	Unscheduled()
}
