// Package countproj is the projection of download counts: the tables that countdomain's
// events fill, and the reads of them. Its packages and versions are pkgproj's, so that
// module is listed before it.
//
// A run of days is kept as it was told, one row for a year, and is shared out among its
// versions as it is read. So a run costs a load no more than any event, and only what asks
// by version pays for the sharing.
package countproj

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/jay-aye-see-kay/digital-twins/internal/eventlog"
	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

// Module is the projection's module. Create one with New.
type Module struct{}

var _ projection.Module = Module{}

// New returns the module.
func New() Module { return Module{} }

// Name implements projection.Module.
func (Module) Name() string { return "counts" }

// Types implements projection.Module.
func (Module) Types() []eventlog.Type {
	return []eventlog.Type{countdomain.TypeDownloadsCounted, countdomain.TypeTarballDownloaded, countdomain.TypeConsistencySet}
}

// Schema implements projection.Module. A day is a countdomain.Day.
func (Module) Schema() []string {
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
	}
}

// Systems implements projection.Module: none, as an event says all that it changes.
func (Module) Systems() []projection.System { return nil }

// Apply implements projection.Module.
func (Module) Apply(ctx context.Context, tx *sql.Tx, ev eventlog.Event) error {
	switch ev.Type() {
	case countdomain.TypeDownloadsCounted:
		return projection.On(counted)(ctx, tx, ev)
	case countdomain.TypeTarballDownloaded:
		return projection.On(downloaded)(ctx, tx, ev)
	case countdomain.TypeConsistencySet:
		return projection.On(set)(ctx, tx, ev)
	}
	return fmt.Errorf("%w: %s", projection.ErrNoModule, ev.Type())
}

func exec(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	return projection.ExecOne(ctx, tx, query, args...) //nolint:wrapcheck // it says what it is
}

func counted(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p countdomain.DownloadsCounted) error {
	from, err := countdomain.ParseDay(p.From)
	if err != nil {
		return err //nolint:wrapcheck // the domain has refused it
	}
	days := make([]byte, 0, size*len(p.Days))
	for _, n := range p.Days {
		days = binary.LittleEndian.AppendUint64(days, uint64(n)) //nolint:gosec // G115: the domain takes none below 0
	}
	if err := exec(ctx, tx, `INSERT INTO download_runs (id, package_id, first_day, last_day, days) SELECT ?, id, ?, ?, ? FROM packages WHERE name = ?`,
		ev.Seq, int(from), int(from)+len(p.Days)-1, days, p.Package); err != nil {
		return err
	}
	for _, version := range slices.Sorted(maps.Keys(p.Versions)) {
		if err := exec(ctx, tx, `INSERT INTO download_shares (run_id, version_id, weight)
			SELECT ?, v.id, ? FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?`,
			ev.Seq, p.Versions[version], p.Package, version); err != nil {
			return err
		}
	}
	return nil
}

func downloaded(ctx context.Context, tx *sql.Tx, ev eventlog.Event, p countdomain.TarballDownloaded) error {
	return exec(ctx, tx, `INSERT INTO tarball_downloads (package_id, day, version_id, downloads)
		SELECT p.id, ?, v.id, 1 FROM versions v JOIN packages p ON p.id = v.package_id WHERE p.name = ? AND v.version = ?
		ON CONFLICT DO UPDATE SET downloads = downloads + 1`, int(countdomain.DayOf(ev.At)), p.Package, p.Version)
}

func set(ctx context.Context, tx *sql.Tx, _ eventlog.Event, p countdomain.ConsistencySet) error {
	if p.DownloadsDelay == nil {
		return nil
	}
	return exec(ctx, tx, `UPDATE count_settings SET downloads_delay = ?`, *p.DownloadsDelay)
}

// size is how many bytes a day of a run has.
const size = 8

// errRun means a row that this package didn't write.
var errRun = errors.New("a run of downloads is cut short")

// Reader reads the projection. Every read is of what was told, days that aren't over among
// it: which of them an answer may show is its reader's to say (Delay).
type Reader struct{ p *projection.Projection }

// NewReader reads p.
func NewReader(p *projection.Projection) *Reader { return &Reader{p: p} }

// Delay is how many seconds after midnight a day's counts land.
func (r *Reader) Delay(ctx context.Context) (int64, error) {
	db, err := r.p.Read(ctx)
	if err != nil {
		return 0, fmt.Errorf("download counts: %w", err)
	}
	var delay int64
	if err := db.QueryRowContext(ctx, `SELECT downloads_delay FROM count_settings`).Scan(&delay); err != nil {
		return 0, fmt.Errorf("%w: how long counts take: %w", projection.ErrDatabase, err)
	}
	return delay, nil
}

// run is a row of download_runs.
type run struct {
	first countdomain.Day
	days  []byte
}

// between calls each with the days of a run that are from one to another, and what they
// have.
func (r run) between(from, to countdomain.Day, each func(day countdomain.Day, downloads int64)) error {
	for day := max(from, r.first); day <= to && size*int(day-r.first) < len(r.days); day++ {
		at := size * int(day-r.first)
		if len(r.days) < at+size {
			return errRun
		}
		each(day, int64(binary.LittleEndian.Uint64(r.days[at:]))) //nolint:gosec // G115: as it was written
	}
	return nil
}

// every calls each with every row of a query.
func every(ctx context.Context, r *Reader, each func(*sql.Rows) error, query string, args ...any) error {
	db, err := r.p.Read(ctx)
	if err != nil {
		return fmt.Errorf("download counts: %w", err)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("%w: download counts: %w", projection.ErrDatabase, err)
	}
	defer rows.Close() //nolint:errcheck // Err has it
	for rows.Next() {
		if err := each(rows); err != nil {
			return fmt.Errorf("%w: download counts: %w", projection.ErrDatabase, err)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("%w: download counts: %w", projection.ErrDatabase, err)
	}
	return nil
}

// Days is how often a package was downloaded on each of the days from one to another, both
// included.
func (r *Reader) Days(ctx context.Context, packageID int64, from, to countdomain.Day) ([]int64, error) {
	return r.days(ctx, from, to, `package_id = ? AND `, packageID)
}

// AllDays is Days of every package together, whoever may see it.
func (r *Reader) AllDays(ctx context.Context, from, to countdomain.Day) ([]int64, error) {
	return r.days(ctx, from, to, ``)
}

func (r *Reader) days(ctx context.Context, from, to countdomain.Day, where string, args ...any) ([]int64, error) {
	out := make([]int64, max(0, to-from+1))
	args = append(args, int(from), int(to))
	err := every(ctx, r, func(rows *sql.Rows) error {
		var one run
		if err := rows.Scan(&one.first, &one.days); err != nil {
			return err //nolint:wrapcheck // every wraps it
		}
		return one.between(from, to, func(day countdomain.Day, n int64) { out[day-from] += n })
	}, `SELECT first_day, days FROM download_runs WHERE `+where+`last_day >= ? AND first_day <= ?`, args...)
	if err != nil {
		return nil, err
	}
	err = every(ctx, r, func(rows *sql.Rows) error {
		var day countdomain.Day
		var n int64
		if err := rows.Scan(&day, &n); err != nil {
			return err //nolint:wrapcheck // likewise
		}
		out[day-from] += n
		return nil
	}, `SELECT day, SUM(downloads) FROM tarball_downloads WHERE `+where+`day >= ? AND day <= ? GROUP BY day`, args...)
	return out, err
}

// Versions is how often each version of a package was downloaded over those days: of those
// that were at all. On every day they add up to what Days has.
func (r *Reader) Versions(ctx context.Context, packageID int64, from, to countdomain.Day) (map[string]int64, error) {
	out := map[string]int64{}
	add := func(version string, n int64) {
		if n > 0 {
			out[version] += n
		}
	}
	type shared struct {
		run

		versions []string
		weights  []int64
	}
	var runs []*shared
	last := int64(-1)
	err := every(ctx, r, func(rows *sql.Rows) error {
		var id, weight int64
		var version string
		var one run
		if err := rows.Scan(&id, &one.first, &one.days, &version, &weight); err != nil {
			return err //nolint:wrapcheck // every wraps it
		}
		if id != last {
			runs, last = append(runs, &shared{run: one}), id
		}
		of := runs[len(runs)-1]
		of.versions, of.weights = append(of.versions, version), append(of.weights, weight)
		return nil
	}, `SELECT r.id, r.first_day, r.days, v.version, s.weight FROM download_runs r JOIN download_shares s ON s.run_id = r.id JOIN versions v ON v.id = s.version_id
		WHERE r.package_id = ? AND r.last_day >= ? AND r.first_day <= ? ORDER BY r.id, v.id`, packageID, int(from), int(to))
	if err != nil {
		return nil, err
	}
	for _, one := range runs {
		if err := one.between(from, to, func(_ countdomain.Day, n int64) {
			for i, share := range countdomain.Split(n, one.weights) {
				add(one.versions[i], share)
			}
		}); err != nil {
			return nil, err
		}
	}
	err = every(ctx, r, func(rows *sql.Rows) error {
		var version string
		var n int64
		if err := rows.Scan(&version, &n); err != nil {
			return err //nolint:wrapcheck // every wraps it
		}
		add(version, n)
		return nil
	}, `SELECT v.version, SUM(t.downloads) FROM tarball_downloads t JOIN versions v ON v.id = t.version_id
		WHERE t.package_id = ? AND t.day >= ? AND t.day <= ? GROUP BY v.id`, packageID, int(from), int(to))
	return out, err
}
