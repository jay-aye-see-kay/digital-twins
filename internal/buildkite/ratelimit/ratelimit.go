// Package ratelimit counts requests against Buildkite's limits on its REST API: one for
// an organisation, one for each of its users, and one for the deep pages of its list of
// builds (docs/buildkite.md, "Rate limits").
//
// The counts depend on requests, not events, so they aren't in the log: they begin
// empty when the twin starts. A Limiter isn't safe for concurrent use; the server
// holds the twin around every request.
package ratelimit

import (
	"time"
)

// Window is how long a limit's requests are counted together.
const Window = time.Minute

// Limit is one limit as a request leaves it.
type Limit struct {
	// Limit is the requests a window has, and Current those made in this one,
	// refused ones too, so that it can be over Limit.
	Limit, Current int
	// Reset is the seconds until the next window, from 1 to 60.
	Reset int
}

// Remaining is the requests left in the window.
func (l Limit) Remaining() int { return max(0, l.Limit-l.Current) }

// Exceeded says whether the request is one too many.
func (l Limit) Exceeded() bool { return l.Current > l.Limit }

type key struct {
	organization, user int64
	deep               bool
}

// Limiter holds the counts of the window it last saw.
type Limiter struct {
	window time.Time
	counts map[key]int
}

// New returns a Limiter with nothing counted.
func New() *Limiter { return &Limiter{counts: map[key]int{}} }

// Request counts a request that a user makes at now with a token of an
// organisation, against both limits, or only says how they stand if it isn't one
// that counts. Whether either refuses it changes neither count.
//
// Windows are the clock's minutes, the same for everyone (believed; K23).
func (l *Limiter) Request(now time.Time, organization, user int64, restLimit, restUserLimit int, counts bool) (rest, restUser Limit) {
	reset := l.roll(now)
	count := func(k key, limit int) Limit {
		if counts {
			l.counts[k]++
		}
		return Limit{Limit: limit, Current: l.counts[k], Reset: reset}
	}
	return count(key{organization: organization}, restLimit), count(key{organization: organization, user: user}, restUserLimit)
}

// DeepLimit is the requests a minute an organisation has for the deep pages of its list
// of builds.
const DeepLimit = 2000

// Deep counts a request for one of those, which counts against the others too.
func (l *Limiter) Deep(now time.Time, organization int64) Limit {
	reset, k := l.roll(now), key{organization: organization, deep: true}
	l.counts[k]++
	return Limit{Limit: DeepLimit, Current: l.counts[k], Reset: reset}
}

// roll begins a new window if now is in one, and gives the seconds that are left.
func (l *Limiter) roll(now time.Time) int {
	if window := now.Truncate(Window); !window.Equal(l.window) {
		l.window = window
		clear(l.counts)
	}
	return int(l.window.Add(Window).Sub(now) / time.Second)
}
