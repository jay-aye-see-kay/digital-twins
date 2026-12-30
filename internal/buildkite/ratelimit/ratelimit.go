// Package ratelimit counts requests against Buildkite's limits on its REST API: one for
// an organisation, one for each of its users, and one for the deep pages of its list of
// builds (docs/buildkite.md, "Rate limits").
//
// The counts depend on requests, not on writes: they are rows that requests use up (Module,
// engine.Held.UseUp).
package ratelimit

import (
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/engine/limits"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

// Table has the counts, of the window that was counted in last.
const Table = "request_counts"

// Module is where they are, and the switch of all limits.
func Module() projection.Module {
	return projection.Module{Name: "rate limits", Schema: []string{limits.Table, `CREATE TABLE ` + Table + ` (
		window TEXT NOT NULL,
		organization INTEGER NOT NULL,
		user INTEGER NOT NULL, -- 0 for all of the organisation's
		deep INTEGER NOT NULL,
		requests INTEGER NOT NULL,
		PRIMARY KEY (organization, user, deep)
	) STRICT, WITHOUT ROWID`}}
}

// Rows are a state's counts (engine.Held.UseUp).
type Rows interface {
	UseUp(fn func(tx projection.Tx) error) error
}

// Limiter counts requests, holding the twin.
type Limiter struct{ rows Rows }

// New returns a Limiter on a state's counts.
func New(rows Rows) Limiter { return Limiter{rows} }

// Request counts a request that a user makes at now with a token of an
// organisation, against both limits, or only says how they stand if it isn't one
// that counts. Whether either refuses it changes neither count.
//
// Windows are the clock's minutes, the same for everyone (believed; K23).
func (l Limiter) Request(now time.Time, organization, user int64, restLimit, restUserLimit int, counts bool) (rest, restUser Limit, err error) {
	err = l.rows.UseUp(func(tx projection.Tx) error {
		rest = count(tx, now, key{organization: organization}, restLimit, counts)
		restUser = count(tx, now, key{organization: organization, user: user}, restUserLimit, counts)
		return nil
	})
	return rest, restUser, err //nolint:wrapcheck // it says what it is
}

// DeepLimit is the requests a minute an organisation has for the deep pages of its list
// of builds.
const DeepLimit = 2000

// Deep counts a request for one of those, which counts against the others too.
func (l Limiter) Deep(now time.Time, organization int64) (deep Limit, err error) {
	err = l.rows.UseUp(func(tx projection.Tx) error {
		deep = count(tx, now, key{organization: organization, deep: true}, DeepLimit, true)
		return nil
	})
	return deep, err //nolint:wrapcheck // as above
}

// count is how a limit stands at now, with one request more if it counts, which none does
// while the limits are off (limits.Off). The first of a window drops the counts of the one
// before.
func count(tx projection.Tx, now time.Time, k key, limit int, counts bool) Limit {
	begins := now.Truncate(Window)
	window := projection.FormatTime(begins)
	out := Limit{Limit: limit, Reset: int(begins.Add(Window).Sub(now) / time.Second)}
	if counts && !limits.Off(tx.DB) {
		tx.ExecAll(`DELETE FROM request_counts WHERE window <> ?`, window)
		tx.Exec(`INSERT INTO request_counts (window, organization, user, deep, requests) VALUES (?, ?, ?, ?, 1) ON CONFLICT DO UPDATE SET requests = requests + 1`,
			window, k.organization, k.user, k.deep)
	}
	tx.Get(`SELECT requests FROM request_counts WHERE window = ? AND organization = ? AND user = ? AND deep = ?`, []any{window, k.organization, k.user, k.deep}, &out.Current)
	return out
}
