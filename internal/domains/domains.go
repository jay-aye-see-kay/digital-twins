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
// domain (card 201) and the pull request domain, for the logs of GitHub Actions' jobs,
// ask it whether the blobs an event names are there, and the first reads manifests from
// it.
//
// The pull request domain asks the organisation domain who may do what, so it
// is built on the same instance the log feeds. The fault domain (card 021) is
// the harness's scripted faults, and depends on nothing. The consistency domain
// (card 023) is its consistency settings, and tells the organisation domain the
// one a refusal turns on. The hook domain (card 183) is
// what Apps answered to their webhook deliveries. The runner rules (card 343) are the pull
// request domain's, which tells them of GitHub Actions' jobs, and the package domain tells it
// of what is published for a repository.
func With(blobs blob.Source) eventlog.Factory {
	return func() []eventlog.Domain {
		org := orgdomain.New()
		pulls := prdomain.New(org).WithBlobs(blobs)
		return []eventlog.Domain{org, pulls, faultdomain.New(), consistdomain.New(org), hookdomain.New(), pkgdomain.New(org, blobs).OnPublished(pulls.Published), pulls.Runners()}
	}
}
