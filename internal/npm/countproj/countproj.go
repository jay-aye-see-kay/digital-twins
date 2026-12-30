// Package countproj is the reads of download counts. A run of days is kept as it was told,
// one row for a year, and is shared out among its versions as it is read.
package countproj

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/jay-aye-see-kay/digital-twins/internal/npm/countdomain"
	"github.com/jay-aye-see-kay/digital-twins/internal/projection"
)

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
