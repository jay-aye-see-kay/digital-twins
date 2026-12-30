package eventlog

import "time"

// What the domains of GitHub's twin and Buildkite's still are, until they are modules
// (tasks/ready/395 to 406): nothing calls any of it. It goes with the last of them (408).

// Domain was one domain's contribution to the log: checks over Go maps.
type Domain interface {
	Payloads() []Payload
	Check(ev Event) error
	Apply(ev Event)
}

// Factory built a fresh set of domains.
type Factory func() []Domain

// Completer listed what all of a log named and wasn't there.
type Completer interface {
	Domain
	Missing(p Payload) []string
}

// Skip said whether an offer had been refused, which the engine passes over by itself now.
type Skip func(at time.Time, d Draft) bool

// Follower is projection.Module's FollowUps now, and Waker its Deadlines.
type Follower interface {
	Domain
	Follow(last Event, skip Skip) (Draft, bool)
}

// Waker is Follower's.
type Waker interface {
	Domain
	Wake(skip Skip) (at time.Time, d Draft, ok bool)
}

// Taker had a step clock step until what a write did was done, which is for the twin's
// writer to do now.
type Taker interface {
	TakesUntil(ev Event) time.Time
}

// Omitter left out some of too many deadlines before a time. A projection.Deadline isn't told
// how far the clock is going: 406 decides whether it has to be.
type Omitter interface {
	Waker
	Omit(before time.Time, skip Skip) (d Draft, ok bool)
}

// Unscheduled was what couldn't be dated ahead, which nothing can now.
type Unscheduled interface {
	Payload
	Unscheduled()
}
