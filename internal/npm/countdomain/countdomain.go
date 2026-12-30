// Package countdomain is the domain of download counts: how often each version of a package
// was downloaded on each day of UTC. The harness tells a run of days in one event, and the
// twin itself says when it served a tarball. Its rules are in docs/npm.md, "Download
// counts".
package countdomain

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/orgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/pkgdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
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

// New returns the module, after orgdomain's and pkgdomain's.
func New() projection.Module {
	return projection.Module{
		Name:     "counts",
		Payloads: []eventlog.Payload{DownloadsCounted{}, TarballDownloaded{}, ConsistencySet{}},
		Schema:   schema(),
		Check: func(db projection.DB, ev eventlog.Event) error {
			switch p := ev.Payload.(type) {
			case DownloadsCounted:
				return p.check(db, ev)
			case TarballDownloaded:
				return p.check(db, ev)
			case ConsistencySet:
				return p.check(ev)
			}
			return nil
		},
		Apply: func(tx projection.Tx, ev eventlog.Event) error {
			switch p := ev.Payload.(type) {
			case DownloadsCounted:
				return p.apply(tx, ev)
			case TarballDownloaded:
				tx.Exec(`INSERT INTO tarball_downloads (package_id, day, version_id, downloads)
					SELECT p.id, ?, v.id, 1 FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?
					ON CONFLICT DO UPDATE SET downloads = downloads + 1`, int(DayOf(ev.At)), p.Package, p.Version)
			case ConsistencySet:
				tx.Exec(`UPDATE count_settings SET downloads_delay = ?`, *p.DownloadsDelay)
			}
			return nil
		},
	}
}

// schema has the tables. A day is a Day.
func schema() []string {
	return []string{
		`CREATE TABLE download_runs (
			id INTEGER PRIMARY KEY, -- the sequence of its event
			package_id INTEGER NOT NULL REFERENCES packages (id),
			first_day INTEGER NOT NULL,
			last_day INTEGER NOT NULL,
			days BLOB NOT NULL -- eight bytes for each
		) STRICT`,
		`CREATE INDEX download_runs_days ON download_runs (package_id, last_day)`,
		`CREATE TABLE download_shares (
			run_id INTEGER NOT NULL REFERENCES download_runs (id),
			version_id INTEGER NOT NULL REFERENCES versions (id),
			weight INTEGER NOT NULL,
			PRIMARY KEY (run_id, version_id)
		) STRICT, WITHOUT ROWID`,
		// What the twin served itself.
		`CREATE TABLE tarball_downloads (
			package_id INTEGER NOT NULL REFERENCES packages (id),
			day INTEGER NOT NULL,
			version_id INTEGER NOT NULL REFERENCES versions (id),
			downloads INTEGER NOT NULL,
			PRIMARY KEY (package_id, day, version_id)
		) STRICT, WITHOUT ROWID`,
		`CREATE TABLE count_settings (downloads_delay INTEGER NOT NULL) STRICT`,
		`INSERT INTO count_settings (downloads_delay) VALUES (0)`,
		// How many requests the downloads API has had, which its answers' Request-Ids go by. No write is.
		`CREATE TABLE downloads_asked (times INTEGER NOT NULL) STRICT`,
		`INSERT INTO downloads_asked (times) VALUES (0)`,
	}
}

func (p TarballDownloaded) check(db projection.DB, ev eventlog.Event) error {
	if ev.Actor != orgdomain.Anonymous && ev.Actor != eventlog.HarnessActor && !orgdomain.IsUser(db, ev.Actor) {
		return fmt.Errorf("%w: user %q", eventlog.ErrReference, ev.Actor)
	}
	_, err := published(db, p.Package, p.Version)
	return err
}

func (p ConsistencySet) check(ev eventlog.Event) error {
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

func harness(actor string) error {
	if actor != eventlog.HarnessActor {
		return fmt.Errorf("%w: only the harness, %q, says this, and not %q", eventlog.ErrNotAllowed, eventlog.HarnessActor, actor)
	}
	return nil
}

func published(db projection.DB, name, version string) (time.Time, error) {
	at, ok := pkgdomain.Published(db, name, version)
	if !ok {
		return at, fmt.Errorf("%w: version %q of package %q", eventlog.ErrReference, version, name)
	}
	return at, nil
}

func (p DownloadsCounted) check(db projection.DB, ev eventlog.Event) error {
	if err := harness(ev.Actor); err != nil {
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
		at, err := published(db, p.Package, version)
		if err != nil {
			return err
		}
		if some >= 0 && some < DayOf(at) {
			return fmt.Errorf("%w: downloads on %s of %s@%s, which was published on %s", eventlog.ErrInvalid, some, p.Package, version, DayOf(at))
		}
	}
	return nil
}

func (p DownloadsCounted) apply(tx projection.Tx, ev eventlog.Event) error {
	from, err := ParseDay(p.From)
	if err != nil {
		return err
	}
	days := make([]byte, 0, 8*len(p.Days))
	for _, n := range p.Days {
		days = binary.LittleEndian.AppendUint64(days, uint64(n)) //nolint:gosec // G115: none is below 0
	}
	tx.Exec(`INSERT INTO download_runs (id, package_id, first_day, last_day, days) SELECT ?, id, ?, ?, ? FROM packages WHERE name = ?`,
		ev.Seq, int(from), int(from)+len(p.Days)-1, days, p.Package)
	for _, version := range slices.Sorted(maps.Keys(p.Versions)) {
		tx.Exec(`INSERT INTO download_shares (run_id, version_id, weight)
			SELECT ?, v.id, ? FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?`,
			ev.Seq, p.Versions[version], p.Package, version)
	}
	return nil
}
