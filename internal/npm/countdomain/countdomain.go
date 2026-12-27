// Package countdomain is the domain of download counts: how often each version of a package
// was downloaded on each day of UTC. The harness tells a run of days in one event, and the
// twin itself says when it served a tarball. Its rules are in docs/npm.md, "Download
// counts".
package countdomain

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
)

// The event types.
const (
	TypeDownloadsCounted  eventlog.Type = "downloads_counted"
	TypeTarballDownloaded eventlog.Type = "tarball_downloaded"
	TypeConsistencySet    eventlog.Type = "consistency_set"
)

// The most that a run may have. All are the twin's own.
const (
	MaxDays      = 1100              // more than any answer shows, which is 18 months
	MaxDownloads = 1_000_000_000_000 // of a package on a day: all of npm has 44 thousand million (O064)
	MaxWeight    = 1_000_000
)

// MaxDelay is the longest that a day's counts may take to land, in seconds: a week.
const MaxDelay = 7 * secondsADay

// DownloadsCounted is a run of days of a package's downloads. Two for one day are both
// counted. Only the harness tells it.
type DownloadsCounted struct {
	Package string `json:"package"`
	// From is the first of the days, 2025-01-01, and the rest follow it. One may be ahead
	// of the clock: no answer has it until it is over.
	From string  `json:"from"`
	Days []int64 `json:"days"`
	// Versions are whose downloads they were.
	Versions Shares `json:"versions"`
}

// EventType implements eventlog.Payload.
func (DownloadsCounted) EventType() eventlog.Type { return TypeDownloadsCounted }

// Unstepped implements eventlog.Unstepped: it is no write on npm.
func (DownloadsCounted) Unstepped() {}

// Shares are versions with a weight each, by which every day of a run is shared out. In
// JSON one that has all may be a text, "1.0.0" for {"1.0.0": 1}, and is saved as one.
type Shares map[string]int64

// All is one version that has all.
func All(version string) Shares { return Shares{version: 1} }

// MarshalJSON implements json.Marshaler.
func (s Shares) MarshalJSON() ([]byte, error) {
	if len(s) == 1 {
		for version, weight := range s {
			if weight == 1 {
				return json.Marshal(version) //nolint:wrapcheck // a text
			}
		}
	}
	return json.Marshal(map[string]int64(s)) //nolint:wrapcheck // texts and numbers
}

// UnmarshalJSON implements json.Unmarshaler.
func (s *Shares) UnmarshalJSON(raw []byte) error {
	var version string
	if json.Unmarshal(raw, &version) == nil && string(raw) != "null" {
		*s = All(version)
		return nil
	}
	var by map[string]int64
	if err := json.Unmarshal(raw, &by); err != nil {
		return fmt.Errorf("versions is a version, or a weight for each of several: %w", err)
	}
	*s = by
	return nil
}

// TarballDownloaded is one download of one version: the twin served its tarball, whole. Its
// actor is whose token the request had, or orgdomain.Anonymous.
type TarballDownloaded struct {
	Package string `json:"package"`
	Version string `json:"version"`
}

// EventType implements eventlog.Payload.
func (TarballDownloaded) EventType() eventlog.Type { return TypeTarballDownloaded }

// Unstepped implements eventlog.Unstepped: a read moves no clock.
func (TarballDownloaded) Unstepped() {}

// ConsistencySet changes how far npm's twin lags. A setting that is left out stays.
type ConsistencySet struct {
	// DownloadsDelay is how many seconds after midnight UTC the counts of the day that
	// ended land. 0, which is what it is if nobody says, is at midnight.
	DownloadsDelay *int64 `json:"downloads_delay,omitempty"`
}

// EventType implements eventlog.Payload.
func (ConsistencySet) EventType() eventlog.Type { return TypeConsistencySet }

// Unstepped implements eventlog.Unstepped: it is no write on npm.
func (ConsistencySet) Unstepped() {}

// Landed is the last day whose counts are there, given how many seconds they take.
func Landed(now time.Time, delay int64) Day {
	return DayOf(now.Add(-time.Duration(delay)*time.Second)) - 1
}

// Domain checks the events of this package. It has no state of its own. Create one with
// New.
type Domain struct {
	who      *orgdomain.Domain
	packages *pkgdomain.Domain
}

var _ eventlog.Domain = (*Domain)(nil)

// New returns the Domain, of the users and the packages of two that the log has before it.
func New(who *orgdomain.Domain, packages *pkgdomain.Domain) *Domain { return &Domain{who, packages} }

// Payloads implements eventlog.Domain.
func (*Domain) Payloads() []eventlog.Payload {
	return []eventlog.Payload{DownloadsCounted{}, TarballDownloaded{}, ConsistencySet{}}
}

// Check implements eventlog.Domain.
func (d *Domain) Check(ev eventlog.Event) error {
	switch p := ev.Payload.(type) {
	case DownloadsCounted:
		return d.checkCounted(ev.Actor, p)
	case TarballDownloaded:
		if ev.Actor != orgdomain.Anonymous && ev.Actor != eventlog.HarnessActor && !d.who.IsUser(ev.Actor) {
			return fmt.Errorf("%w: user %q", eventlog.ErrReference, ev.Actor)
		}
		_, err := d.published(p.Package, p.Version)
		return err
	case ConsistencySet:
		if err := harness(ev.Actor); err != nil {
			return err
		}
		if p.DownloadsDelay == nil {
			return fmt.Errorf("%w: no setting: there is downloads_delay", eventlog.ErrInvalid)
		}
		if *p.DownloadsDelay < 0 || *p.DownloadsDelay > MaxDelay {
			return fmt.Errorf("%w: downloads_delay must be 0 to %d seconds, not %d", eventlog.ErrInvalid, MaxDelay, *p.DownloadsDelay)
		}
		return nil
	}
	return fmt.Errorf("%w: %s", eventlog.ErrUnknownType, ev.Type())
}

// Apply implements eventlog.Domain.
func (*Domain) Apply(eventlog.Event) {}

func harness(actor string) error {
	if actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: only the harness, %q, says this, and not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, actor)
	}
	return nil
}

func (d *Domain) published(name, version string) (time.Time, error) {
	at, ok := d.packages.Published(name, version)
	if !ok {
		return at, fmt.Errorf("%w: version %q of package %q", eventlog.ErrReference, version, name)
	}
	return at, nil
}

func (d *Domain) checkCounted(actor string, p DownloadsCounted) error {
	if err := harness(actor); err != nil {
		return err
	}
	from, err := ParseDay(p.From)
	switch {
	case err != nil:
		return fmt.Errorf("%w: from: %w", eventlog.ErrInvalid, err)
	case from < First:
		return fmt.Errorf("%w: from %s: npm has no counts from before %s", eventlog.ErrInvalid, p.From, First)
	case len(p.Days) == 0 || len(p.Days) > MaxDays:
		return fmt.Errorf("%w: %d days: a run has 1 to %d", eventlog.ErrInvalid, len(p.Days), MaxDays)
	case len(p.Versions) == 0:
		return fmt.Errorf("%w: no versions: say whose downloads they were", eventlog.ErrInvalid)
	}
	some := Day(-1) // the first day with any
	for i, n := range p.Days {
		if n < 0 || n > MaxDownloads {
			return fmt.Errorf("%w: %d downloads on %s: a day has 0 to %d", eventlog.ErrInvalid, n, from+Day(i), int64(MaxDownloads))
		}
		if n > 0 && some < 0 {
			some = from + Day(i)
		}
	}
	for _, version := range slices.Sorted(maps.Keys(p.Versions)) {
		if w := p.Versions[version]; w < 1 || w > MaxWeight {
			return fmt.Errorf("%w: the weight of %s is %d: it is 1 to %d", eventlog.ErrInvalid, version, w, MaxWeight)
		}
		at, err := d.published(p.Package, version)
		if err != nil {
			return err
		}
		if some >= 0 && some < DayOf(at) {
			return fmt.Errorf("%w: downloads on %s of %s@%s, which was published on %s", eventlog.ErrInvalid, some, p.Package, version, DayOf(at))
		}
	}
	return nil
}
