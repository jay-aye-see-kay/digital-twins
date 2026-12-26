package twin

import "github.com/jay-aye-see-kay/digital-twins/internal/feed"

// Feed is the events feed as API handlers read it. Only use it inside
// Exclusive.
type Feed struct{ t *Twin }

// Feed is the API's way to the events feed.
func (t *Twin) Feed() Feed { return Feed{t: t} }

// Seen are the items a feed may have now, whoever reads it, newest first. ok is
// false if the twin was made without a renderer (Config.Feed), and so derives
// none. The feed isn't in the projection, so a request that reads it can't be
// verified by its read trace.
func (f Feed) Seen() (items []feed.Item, ok bool) {
	if f.t.feed == nil {
		return nil, false
	}
	if tr := f.t.held.Trace(); tr != nil {
		tr.Incomplete("the request read the events feed")
	}
	return f.t.feed.Seen(f.t.clock.Now()), true
}
