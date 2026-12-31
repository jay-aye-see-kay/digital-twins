package countdomain

import (
	"database/sql"
	"encoding/binary"

	"github.com/jay-aye-see-kay/digital-twins/internal/statedb"
)

// size is how many bytes a day of a run has.
const size = 8

// What the downloads API asks: of what was told, days that aren't over among it. Which of them an
// answer may show is its reader's to say (Delay).

// Delay is how many seconds after midnight a day's counts land.
func Delay(db statedb.DB) int64 {
	return statedb.One[int64](db, `SELECT downloads_delay FROM count_settings`)
}

// run is a row of download_runs.
type run struct {
	first Day
	days  []byte
}

// between calls each with the days of a run that are from one to another, and what they
// have.
func (r run) between(from, to Day, each func(day Day, downloads int64)) {
	for day := max(from, r.first); day <= to && size*int(day-r.first) < len(r.days); day++ {
		at := size * int(day-r.first)
		each(day, int64(binary.LittleEndian.Uint64(r.days[at:]))) //nolint:gosec // G115: as it was written
	}
}

// served is how often the twin served a tarball itself: of a day, or of a version.
type served[K any] struct {
	of        K
	downloads int64
}

func scanServed[K any](row *sql.Rows) (s served[K], err error) {
	return s, row.Scan(&s.of, &s.downloads)
}

// Days is how often a package was downloaded on each of the days from one to another, both
// included.
func Days(db statedb.DB, packageID int64, from, to Day) []int64 {
	return days(db, from, to, `package_id = ? AND `, packageID)
}

// AllDays is Days of every package together, whoever may see it.
func AllDays(db statedb.DB, from, to Day) []int64 { return days(db, from, to, ``) }

func days(db statedb.DB, from, to Day, where string, args ...any) []int64 {
	out := make([]int64, max(0, to-from+1))
	args = append(args, int(from), int(to))
	for _, one := range statedb.All(db, func(row *sql.Rows) (r run, err error) { return r, row.Scan(&r.first, &r.days) },
		`SELECT first_day, days FROM download_runs WHERE `+where+`last_day >= ? AND first_day <= ?`, args...) {
		one.between(from, to, func(day Day, n int64) { out[day-from] += n })
	}
	for _, served := range statedb.All(db, scanServed[Day], `SELECT day, SUM(downloads) FROM tarball_downloads WHERE `+where+`day >= ? AND day <= ? GROUP BY day`, args...) {
		out[served.of-from] += served.downloads
	}
	return out
}

// Versions is how often each version of a package was downloaded over those days: of those
// that were at all. On every day they add up to what Days has.
func Versions(db statedb.DB, packageID int64, from, to Day) map[string]int64 {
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
	for _, one := range statedb.All(db, func(row *sql.Rows) (s shared, err error) {
		return s, row.Scan(&s.first, &s.days, statedb.ScanJSON(&s.versions), statedb.ScanJSON(&s.weights))
	}, `SELECT r.first_day, r.days, json_group_array(v.version ORDER BY v.id), json_group_array(s.weight ORDER BY v.id)
		FROM download_runs r JOIN download_shares s ON s.run_id = r.id JOIN versions v ON v.id = s.version_id
		WHERE r.package_id = ? AND r.last_day >= ? AND r.first_day <= ? GROUP BY r.id ORDER BY r.id`, packageID, int(from), int(to)) {
		one.between(from, to, func(_ Day, n int64) {
			for i, share := range Split(n, one.weights) {
				add(one.versions[i], share)
			}
		})
	}
	for _, served := range statedb.All(db, scanServed[string], `SELECT v.version, SUM(t.downloads) FROM tarball_downloads t JOIN versions v ON v.id = t.version_id
		WHERE t.package_id = ? AND t.day >= ? AND t.day <= ? GROUP BY v.id`, packageID, int(from), int(to)) {
		add(served.of, served.downloads)
	}
	return out
}
