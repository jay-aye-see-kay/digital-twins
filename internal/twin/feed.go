package twin

import "github.com/jay-aye-see-kay/digital-twins/internal/feed"

// Feed is the events feed, or nil if the twin was made without a renderer (Config.Feed), and so
// derives none. Only use it inside Exclusive.
func (t *Twin) Feed() *feed.Feed { return t.feed }
