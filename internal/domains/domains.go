// Package domains is the one list of event-log domains the twin runs. The
// twin, the story builder and anything else that needs a log built like the
// twin's call All, so a new domain is added here (the pull request domain
// was, in card 017) and nowhere else. It imports only the domains, so it is
// cheap to depend on.
package domains

import (
	"github.com/jay-aye-see-kay/digital-twins/internal/blob"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/consistdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/faultdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/hookdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog/prdomain"
)

// All builds a fresh set of every domain, for a log with no blob store: an event
// that names a blob too large to be inline is refused. It is an
// eventlog.Factory: the log calls it once for itself and once for each dry run
// of its schedule.
func All() []eventlog.Domain { return With(blob.InlineOnly{})() }

// With is All for a log beside a blob store, which is the twin's. The package
// domain (card 201) asks it whether the blobs an event names are there, and
// reads manifests from it.
//
// The pull request domain asks the organisation domain who may do what, so it
// is built on the same instance the log feeds. The fault domain (card 021) is
// the harness's scripted faults, and the consistency domain (card 023) its
// consistency settings; both depend on nothing. The hook domain (card 183) is
// what Apps answered to their webhook deliveries.
func With(blobs blob.Source) eventlog.Factory {
	return func() []eventlog.Domain {
		org := orgdomain.New()
		return with(org, prdomain.New(org), blobs)
	}
}

func with(org *orgdomain.Domain, pulls *prdomain.Domain, blobs blob.Source) []eventlog.Domain {
	return []eventlog.Domain{org, pulls, faultdomain.New(), consistdomain.New(), hookdomain.New(), pkgdomain.New(org, blobs)}
}

// WithMergeQueue is All with rulesets that have the merge_queue rule let in, which
// the twin refuses until its queue lands what it built (card 256): for the tests of
// what is built.
func WithMergeQueue() []eventlog.Domain {
	org := orgdomain.New()
	pulls := prdomain.New(org)
	pulls.AllowMergeQueue()
	return with(org, pulls, blob.InlineOnly{})
}
